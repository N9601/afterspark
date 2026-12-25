package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/N9601/afterspark/internal/search"
	"github.com/N9601/afterspark/internal/trial"
)

func runFind(ctx context.Context, args []string) (int, error) {
	fs := flag.NewFlagSet("find", flag.ContinueOnError)
	var t target
	t.flags(fs)
	var cfg search.Config
	fs.IntVar(&cfg.Min, "min", 10, "lowest load to try, in requests a second")
	fs.IntVar(&cfg.Max, "max", 200, "highest load to try")
	fs.IntVar(&cfg.Step, "step", 5, "how closely to pin the tipping point down")
	fs.IntVar(&cfg.Repeat, "repeat", 3, "trials needed on each side of it")
	need := fs.Int("need", 0, "fail unless the app recovers at this load or higher (0: any answer passes)")
	asJSON := fs.Bool("json", false, "print the full result as JSON")
	metrics := fs.String("metrics", "", "also write the result to this file as Prometheus metrics")
	if err := fs.Parse(args); err != nil {
		return exitError, err
	}
	if err := cfg.Validate(); err != nil {
		return exitError, err
	}
	if *need > cfg.Max {
		return exitError, fmt.Errorf("--need %d can never pass, because the highest load tried is --max %d", *need, cfg.Max)
	}
	p, err := t.start()
	if err != nil {
		return exitError, err
	}
	defer p.Close()
	t.trial.Load = float64(cfg.Min)
	if err := t.trial.Validate(); err != nil {
		return exitError, err
	}

	answer, err := search.Find(ctx, cfg, func(ctx context.Context, load int) (trial.Report, error) {
		r, err := t.try(ctx, p, float64(load), nil)
		if err == nil {
			say(fmt.Sprintf("%4d a second: %s, %s", load, r.Outcome, r.Reason))
		}
		return r, err
	})
	if err != nil {
		return exitError, err
	}
	if *metrics != "" {
		if err := writeMetrics(*metrics, searchMetrics(answer)); err != nil {
			return exitError, err
		}
	}
	if *asJSON {
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		out.Encode(answer)
	} else {
		printAnswer(answer)
		printSlow(answer)
	}
	if answer.Safe < *need {
		return exitFailed, nil
	}
	return exitOK, nil
}

func printAnswer(a search.Answer) {
	fmt.Printf("\n%10s  %9s  %5s  %10s\n", "load", "recovered", "stuck", "overloaded")
	for _, t := range a.Tried {
		fmt.Printf("%10d  %9d  %5d  %10d\n", t.Load, t.Recovered, t.Stuck, t.Overloaded)
	}
	fmt.Println()
	switch {
	case a.Tips && a.Safe == 0:
		fmt.Printf("TIPPING POINT below %d requests a second: no load tried recovered every time.\n", a.Tried[0].Load)
	case a.Tips && a.Unsafe == 0:
		fmt.Printf("TIPPING POINT above %d requests a second: higher loads recovered only some of the time.\n", a.Safe)
	case a.Tips:
		fmt.Printf("TIPPING POINT between %d and %d requests a second.\nBelow it the app recovers from the shock. Above it, the outage outlives its cause.\n", a.Safe, a.Unsafe)
		if mixed(a) {
			fmt.Println("In between, the same traffic can go either way.")
		}
	case a.Safe == 0:
		fmt.Printf("OVERLOADED at every load tried, so there is nothing to test. Try a lower --min.\n")
	case a.Unsafe == 0:
		fmt.Printf("NO TIPPING POINT up to %d requests a second: the app always recovered.\n", a.Safe)
	default:
		fmt.Printf("NO TIPPING POINT: the app recovered at every load it can handle. From about %d requests a second it is overloaded without any shock.\n", a.Unsafe)
	}
}

// mixed reports whether, between Safe and Unsafe, the app recovered at a load at
// or above one where it got stuck. The change is then gradual, not sharp.
func mixed(a search.Answer) bool {
	stuck := false
	for _, t := range a.Tried {
		if t.Load <= a.Safe || t.Load >= a.Unsafe {
			continue
		}
		stuck = stuck || t.Stuck > 0
		if stuck && t.Recovered > 0 {
			return true
		}
	}
	return false
}

// printSlow warns if the stuck trials may only have been slow recoveries.
func printSlow(a search.Answer) {
	stuck, improving := 0, 0
	for _, t := range a.Tried {
		stuck += t.Stuck
		improving += t.Improving
	}
	if improving > 0 {
		fmt.Printf("But in %d of the %d stuck trials the app was still improving when its time ran out.\nIt may only be slow to recover: try again with a longer --wait.\n", improving, stuck)
	}
}
