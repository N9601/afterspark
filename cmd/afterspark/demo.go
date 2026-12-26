package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/N9601/afterspark/internal/practice"
	"github.com/N9601/afterspark/internal/report"
	"github.com/N9601/afterspark/internal/trial"
)

// runDemo shocks both practice apps at the same time, each with its own
// database, and shows how differently they end up.
func runDemo(ctx context.Context, args []string) (int, error) {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	page := fs.String("report", "", "also write the first app's result to this file as a page to open in a browser")
	if err := fs.Parse(args); err != nil {
		return exitError, err
	}
	fmt.Fprintln(os.Stderr, "Two small shops get 60 orders a second. Each one's database is slow for 5 seconds.\nThis takes about 40 seconds.")

	began := time.Now()
	t := target{fault: report.Slow, delay: time.Second, trial: trial.Config{
		Shock: 5 * time.Second, Timeout: 2 * time.Second, Before: 4 * time.Second,
		Window: 4 * time.Second, Wait: 12 * time.Second, Drain: time.Minute,
	}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		t   target
		r   trial.Report
		err error
	}
	start := func(newShop func(string) *practice.Shop) chan result {
		done := make(chan result, 1)
		go func() {
			mine, r, err := demoApp(ctx, t, newShop)
			if err != nil {
				cancel() // the other result is no use without this one
			}
			done <- result{mine, r, err}
		}()
		return done
	}
	stuckDone, fixedDone := start(practice.NewStuckShop), start(practice.NewFixedShop)
	stuck, fixed := <-stuckDone, <-fixedDone
	if err := firstReal(stuck.err, fixed.err); err != nil {
		return exitError, err
	}

	s := newScreen(os.Stdout)
	for _, app := range []struct {
		title string
		r     trial.Report
	}{
		{"Shop 1 tries every failed query up to 3 more times", stuck.r},
		{"Shop 2 is the same, but limits how often it retries", fixed.r},
	} {
		fmt.Fprintf(s.out, "\n%s\n", s.paint(bold, app.title))
		s.trial(app.r)
	}
	if *page != "" {
		if err := report.Save(*page, func(w io.Writer) error { return report.Trial(w, stuck.t.settings(began), stuck.r) }); err != nil {
			return exitError, err
		}
		fmt.Fprintln(os.Stderr, "report written to", *page)
	}
	if stuck.r.Outcome != trial.Stuck || fixed.r.Outcome != trial.Recovered {
		return exitUnsure, errors.New("this is not the usual result, which is stuck and then recovered: the computer may be too busy")
	}
	return exitOK, nil
}

// demoApp runs one practice app on free ports and shocks its database once.
func demoApp(ctx context.Context, t target, newShop func(string) *practice.Shop) (target, trial.Report, error) {
	fail := func(err error) (target, trial.Report, error) { return t, trial.Report{}, err }
	db, err := practice.StartDatabase("127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	defer db.Close()
	t.dependency, t.listen = db.Addr(), "127.0.0.1:0"
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	t.trial.URL = "http://" + ln.Addr().String()
	p, err := t.listenQuietly()
	if err != nil {
		ln.Close()
		return fail(err)
	}
	defer p.Close()
	shop := newShop(p.Addr())
	defer shop.Close()
	server := &http.Server{Handler: shop}
	go server.Serve(ln)
	defer server.Close()

	r, err := t.try(ctx, p, 60, func(string) {})
	return t, r, err
}

// firstReal returns the error that caused the other, not the cancellation that
// followed from it.
func firstReal(a, b error) error {
	if a == nil || (errors.Is(a, context.Canceled) && b != nil) {
		return b
	}
	return a
}
