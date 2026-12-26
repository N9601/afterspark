package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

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
}

func (t *target) flags(fs *flag.FlagSet) {
	fs.StringVar(&t.trial.URL, "url", "", "address of the app to send traffic to")
	fs.StringVar(&t.dependency, "dependency", "", "host:port of the thing to slow down, such as the app's database")
	fs.StringVar(&t.listen, "listen", "localhost:7001", "host:port the app must use to reach that dependency during the test")
	fs.DurationVar(&t.trial.Shock, "shock", 10*time.Second, "how long the shock lasts")
	fs.DurationVar(&t.delay, "delay", time.Second, "how late the dependency's replies are during the shock")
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
		return nil, errors.New("--dependency is needed: the host:port of the thing to slow down")
	}
	if t.delay <= 0 {
		return nil, errors.New("--delay must be more than 0")
	}
	p, err := proxy.Start(t.listen, t.dependency)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "the app must reach %s through %s\n", t.dependency, p.Addr())
	return p, nil
}

// try runs one trial through the proxy.
func (t *target) try(ctx context.Context, p *proxy.Proxy, load float64, say func(string)) (trial.Report, error) {
	cfg := t.trial
	cfg.Load = load
	p.RanOutOfPorts() // forget anything from an earlier trial
	r, err := trial.Run(ctx, cfg, func(ctx context.Context) error {
		if !p.Used() {
			return fmt.Errorf("the app is working but not using %s, so slowing it down would change nothing: point the app at that address and try again", p.Addr())
		}
		return p.Shock(ctx, t.delay, cfg.Shock)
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
	return report.Settings{URL: t.trial.URL, Dependency: t.dependency, Shock: t.trial.Shock, Delay: t.delay,
		Timeout: t.trial.Timeout, Wait: t.trial.Wait, When: when}
}
