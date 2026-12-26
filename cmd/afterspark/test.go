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
	"github.com/N9601/afterspark/internal/trial"
)

func runTest(ctx context.Context, args []string) (int, error) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	var t target
	t.flags(fs)
	load := fs.Float64("load", 0, "requests a second to send")
	asJSON := fs.Bool("json", false, "print the full result as JSON")
	metrics := fs.String("metrics", "", "also write the result to this file as Prometheus metrics")
	page := fs.String("report", "", "also write the result to this file as a page to open in a browser")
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

	began := time.Now()
	r, err := t.try(ctx, p, *load, say)
	if err != nil {
		return exitError, err
	}
	if *metrics != "" {
		if err := writeMetrics(*metrics, trialMetrics(r)); err != nil {
			return exitError, err
		}
	}
	if *page != "" {
		if err := report.Save(*page, func(w io.Writer) error { return report.Trial(w, t.settings(began), r) }); err != nil {
			return exitError, err
		}
	}
	if *asJSON {
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		out.Encode(r)
	} else {
		newScreen(os.Stdout).trial(r)
	}
	if *page != "" {
		fmt.Fprintln(os.Stderr, "report written to", *page)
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
