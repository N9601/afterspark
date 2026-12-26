package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/N9601/afterspark/internal/load"
	"github.com/N9601/afterspark/internal/ports"
	"github.com/N9601/afterspark/internal/proxy"
	"github.com/N9601/afterspark/internal/report"
	"github.com/N9601/afterspark/internal/trial"
)

// target holds the flags shared by every command that shocks an app.
type target struct {
	trial      trial.Config
	dependency string
	listen     string
	delay      time.Duration
	fault      string
	requests   string
}

func (t *target) flags(fs *flag.FlagSet) {
	fs.StringVar(&t.trial.URL, "url", "", "address of the app to send traffic to")
	fs.StringVar(&t.requests, "requests", "", "JSON file listing the requests to send, instead of a GET to --url")
	fs.StringVar(&t.dependency, "dependency", "", "host:port of the thing to disturb, such as the app's database")
	fs.StringVar(&t.listen, "listen", "localhost:7001", "host:port the app must use to reach that dependency during the test")
	fs.StringVar(&t.fault, "fault", report.Slow, faultHelp)
	fs.DurationVar(&t.trial.Shock, "shock", 10*time.Second, "how long the shock lasts")
	fs.DurationVar(&t.delay, "delay", time.Second, "how late the dependency's replies are during a slow shock")
	fs.DurationVar(&t.trial.Timeout, "timeout", 2*time.Second, "a reply slower than this counts as failed")
	fs.DurationVar(&t.trial.Before, "before", 5*time.Second, "steady traffic before the shock")
	fs.DurationVar(&t.trial.Window, "window", 5*time.Second, "how long the app must be healthy to count as recovered")
	fs.DurationVar(&t.trial.Wait, "wait", 30*time.Second, "how long the app gets to recover")
	fs.DurationVar(&t.trial.Drain, "drain", 3*time.Minute, "how long a stuck app gets to clear its backlog once the traffic is cut")
}

// start checks the flags and starts the proxy. The caller must close it.
func (t *target) start() (*proxy.Proxy, error) {
	if t.trial.URL == "" {
		return nil, errors.New("--url is needed: the app to send traffic to")
	}
	if t.dependency == "" {
		return nil, errors.New("--dependency is needed: the host:port of the thing to disturb")
	}
	if err := checkFault(t.fault, t.delay); err != nil {
		return nil, err
	}
	if err := t.readRequests(); err != nil {
		return nil, err
	}
	p, err := t.listenQuietly()
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "the app must reach %s through %s\n", t.dependency, p.Addr())
	return p, nil
}

func (t *target) readRequests() error {
	if t.requests == "" {
		return nil
	}
	f, err := os.Open(t.requests)
	if err != nil {
		return err
	}
	defer f.Close()
	if t.trial.Mix, err = load.ReadMix(f, t.trial.URL, os.LookupEnv); err != nil {
		return fmt.Errorf("%s: %w", t.requests, err)
	}
	return nil
}

func (t *target) listenQuietly() (*proxy.Proxy, error) { return proxy.Start(t.listen, t.dependency) }

// try runs one trial through the proxy.
func (t *target) try(ctx context.Context, p *proxy.Proxy, load float64, say func(string)) (trial.Report, error) {
	cfg := t.trial
	cfg.Load = load
	p.RanOutOfPorts() // forget anything from an earlier trial
	r, err := trial.Run(ctx, cfg, func(ctx context.Context) error {
		if !p.Used() {
			return fmt.Errorf("the app is working but not using %s, so a shock would change nothing: point the app at that address and try again", p.Addr())
		}
		return shock(ctx, p, t.fault, t.delay, cfg.Shock)
	}, say)
	if errors.Is(err, trial.ErrNotReady) && !p.Used() {
		err = fmt.Errorf("%w (nothing has come through %s yet)", err, p.Addr())
	}
	if err == nil && p.RanOutOfPorts() {
		r.Outcome, r.Reason = trial.Inconclusive, ports.Advice
	}
	return r, err
}

func say(msg string) { fmt.Fprintf(os.Stderr, "%s  %s\n", time.Now().Format("15:04:05"), msg) }

func (t *target) settings(when time.Time) report.Settings {
	return report.Settings{URL: t.trial.URL, Mix: t.trial.Mix, Dependency: t.dependency, Fault: t.fault, Shock: t.trial.Shock, Delay: t.delay,
		Timeout: t.trial.Timeout, Wait: t.trial.Wait, When: when}
}

const faultHelp = `the kind of shock: "slow" makes the dependency's replies late, "down" makes it refuse connections as if it were gone`

func checkFault(fault string, delay time.Duration) error {
	switch {
	case fault != report.Slow && fault != report.Down:
		return fmt.Errorf("--fault must be %q or %q, not %q", report.Slow, report.Down, fault)
	case fault == report.Slow && delay <= 0:
		return errors.New("--delay must be more than 0")
	}
	return nil
}

func shock(ctx context.Context, p *proxy.Proxy, fault string, delay, length time.Duration) error {
	if fault == report.Down {
		return p.Outage(ctx, length)
	}
	return p.Shock(ctx, delay, length)
}
