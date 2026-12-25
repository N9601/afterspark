package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/N9601/afterspark/internal/search"
	"github.com/N9601/afterspark/internal/trial"
)

// metric is one Prometheus gauge with no labels, or one per label value.
type metric struct {
	name, help string
	label      string // label name, if any
	values     []labelled
}

type labelled struct {
	label string
	value float64
}

func gauge(name, help string, value float64) metric {
	return metric{name: name, help: help, values: []labelled{{value: value}}}
}

func trialMetrics(r trial.Report) []metric {
	outcomes := metric{name: "afterspark_outcome", help: "1 for the outcome of the last trial, 0 for the others.", label: "outcome"}
	for _, o := range []trial.Outcome{trial.Recovered, trial.Unaffected, trial.Stuck, trial.Broken, trial.Overloaded, trial.Inconclusive} {
		v := labelled{label: string(o)}
		if o == r.Outcome {
			v.value = 1
		}
		outcomes.values = append(outcomes.values, v)
	}
	out := []metric{gauge("afterspark_load", "Requests a second sent in the last trial.", r.Load), outcomes}
	if r.Outcome == trial.Recovered {
		out = append(out, gauge("afterspark_recovery_seconds", "Time from the end of the shock until the app was healthy.", r.TookSec))
	}
	return out
}

func searchMetrics(a search.Answer) []metric {
	tips := 0.0
	if a.Tips {
		tips = 1
	}
	out := []metric{gauge("afterspark_has_tipping_point", "1 if the app got stuck at a load it can normally handle.", tips)}
	if a.Safe > 0 {
		out = append(out, gauge("afterspark_safe_load", "Highest load tried, in requests a second, where the app always recovered.", float64(a.Safe)))
	}
	if a.Unsafe > 0 {
		out = append(out, gauge("afterspark_unsafe_load", "Lowest load tried above that, in requests a second, where it never recovered.", float64(a.Unsafe)))
	}
	return out
}

// writeMetrics writes the metrics in Prometheus text format, for the node
// exporter's textfile collector or a Pushgateway. The file is replaced in one
// step, so a collector never reads half of it.
func writeMetrics(path string, metrics []metric) error {
	var b strings.Builder
	for _, m := range metrics {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n", m.name, m.help, m.name)
		for _, v := range m.values {
			if m.label == "" {
				fmt.Fprintf(&b, "%s %g\n", m.name, v.value)
			} else {
				fmt.Fprintf(&b, "%s{%s=%q} %g\n", m.name, m.label, v.label, v.value)
			}
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".afterspark-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(b.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Temporary files are private by default, but a collector runs as another user.
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
