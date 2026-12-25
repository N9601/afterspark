package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/N9601/afterspark/internal/trial"
)

func runTest(ctx context.Context, args []string) (int, error) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	var t target
	t.flags(fs)
	load := fs.Float64("load", 0, "requests a second to send")
	asJSON := fs.Bool("json", false, "print the full result as JSON")
	metrics := fs.String("metrics", "", "also write the result to this file as Prometheus metrics")
	if err := fs.Parse(args); err != nil {
		return exitError, err
	}
	t.trial.Load = *load
	if *load <= 0 {
		return exitError, fmt.Errorf("--load is needed: how many requests a second to send")
	}
	p, err := t.start()
	if err != nil {
		return exitError, err
	}
	defer p.Close()
	if err := t.trial.Validate(); err != nil {
		return exitError, err
	}

	r, err := t.try(ctx, p, *load, say)
	if err != nil {
		return exitError, err
	}
	if *metrics != "" {
		if err := writeMetrics(*metrics, trialMetrics(r)); err != nil {
			return exitError, err
		}
	}
	if *asJSON {
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		out.Encode(r)
	} else {
		printReport(r)
	}
	return exitCode(r.Outcome), nil
}

func exitCode(o trial.Outcome) int {
	switch o {
	case trial.Recovered, trial.Unaffected:
		return exitOK
	case trial.Stuck, trial.Broken:
		return exitFailed
	default:
		return exitUnsure
	}
}

func printReport(r trial.Report) {
	fmt.Printf("\nshare of requests that worked, one bar a second\n\n")
	for _, p := range r.Phases {
		fmt.Printf("  %-9s %5.3g/s  %s\n", p.Name, p.Rate, bars(p.Worked))
	}
	fmt.Printf("\n%s at %g requests a second: %s\n", strings.ToUpper(string(r.Outcome)), r.Load, r.Reason)
}

// bars draws each share as a block from low (nothing worked) to full height.
func bars(shares []float64) string {
	levels := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for _, s := range shares {
		if s < 0 {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(levels[int(s*float64(len(levels)-1))])
	}
	return b.String()
}
