package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/N9601/afterspark/internal/report"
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
	page := fs.String("report", "", "also write the result to this file as a page to open in a browser")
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

	began := time.Now()
	var trials []trial.Report
	answer, err := search.Find(ctx, cfg, func(ctx context.Context, load int) (trial.Report, error) {
		r, err := t.try(ctx, p, float64(load), nil)
		if err == nil {
			trials = append(trials, r)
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
	if *page != "" {
		if err := report.Save(*page, func(w io.Writer) error { return report.Search(w, t.settings(began), answer, trials) }); err != nil {
			return exitError, err
		}
	}
	if *asJSON {
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		out.Encode(answer)
	} else {
		newScreen(os.Stdout).search(answer)
	}
	if *page != "" {
		fmt.Fprintln(os.Stderr, "report written to", *page)
	}
	if answer.Safe < *need {
		return exitFailed, nil
	}
	return exitOK, nil
}
