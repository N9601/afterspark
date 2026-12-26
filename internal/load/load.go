// Package load sends steady traffic to an app and reports how each request went.
package load

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/N9601/afterspark/internal/ports"
)

// Config describes the traffic.
type Config struct {
	Mix     []Request     // the kinds of request to send
	Rate    float64       // requests a second
	Timeout time.Duration // how long to wait for each reply
}

// Result is how one request went.
type Result struct {
	Kind int           // which of Config.Mix it was
	Due  time.Time     // when it was meant to be sent
	Late time.Duration // how long after Due it was really sent
	Took time.Duration // from Due until the reply, or until it failed
	OK   bool          // true for a 2xx reply in time

	Why string // if not OK, what went wrong, with nothing secret in it

	NoPort bool // true if it was never sent, because this computer had no port free
}

// Traffic sends requests on a fixed schedule, even if earlier ones have not
// finished, because real users do not wait for each other. This is called
// open-loop traffic. If it waited, a slow app would slow the traffic down, and
// that alone can be enough to let the app recover.
type Traffic struct {
	cfg    Config
	client *http.Client
	order  []int // indexes into cfg.Mix

	mu      sync.Mutex
	rate    float64
	changed chan struct{} // closed when rate changes
}

// New prepares traffic. Nothing is sent until Run.
func New(cfg Config) *Traffic {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 0 // no limit
	transport.MaxIdleConnsPerHost = 1000
	return &Traffic{
		cfg:     cfg,
		order:   order(cfg.Mix),
		client:  &http.Client{Transport: transport, Timeout: cfg.Timeout},
		rate:    cfg.Rate,
		changed: make(chan struct{}),
	}
}

// SetRate changes the rate from the next request on, without a pause.
func (t *Traffic) SetRate(rate float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rate = rate
	close(t.changed)
	t.changed = make(chan struct{})
}

func (t *Traffic) gap() (time.Duration, <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Duration(float64(time.Second) / t.rate), t.changed
}

// Run sends requests until ctx is cancelled, then waits for those still in
// flight. It calls report once for each request, never twice at the same time.
func (t *Traffic) Run(ctx context.Context, report func(Result)) {
	defer t.client.CloseIdleConnections()
	var wg sync.WaitGroup
	defer wg.Wait()
	var reporting sync.Mutex

	n := 0
	for due := time.Now(); ctx.Err() == nil; due = t.waitForNext(ctx, due) {
		kind := t.order[n%len(t.order)]
		n++
		wg.Go(func() {
			r := t.send(kind, due)
			reporting.Lock()
			defer reporting.Unlock()
			report(r)
		})
	}
}

// waitForNext waits until the request after the one due at last should go, and
// returns that time. If the rate changes meanwhile, the new rate applies at once.
func (t *Traffic) waitForNext(ctx context.Context, last time.Time) time.Time {
	for {
		gap, changed := t.gap()
		due := last.Add(gap)
		timer := time.NewTimer(time.Until(due))
		select {
		case <-timer.C:
			return due
		case <-ctx.Done():
			timer.Stop()
			return due
		case <-changed:
			timer.Stop()
			// Do not send a burst to catch up on the new schedule.
			if gap, _ := t.gap(); last.Add(gap).Before(time.Now()) {
				last = time.Now().Add(-gap)
			}
		}
	}
}

func (t *Traffic) send(kind int, due time.Time) Result {
	r := Result{Kind: kind, Due: due, Late: time.Since(due)}
	req, err := t.cfg.Mix[kind].new()
	var resp *http.Response
	if err == nil {
		resp, err = t.client.Do(req)
	}
	if err == nil {
		_, err = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		r.OK = err == nil && resp.StatusCode/100 == 2
	}
	switch {
	case err != nil:
		r.Why = why(err)
	case !r.OK:
		r.Why = fmt.Sprintf("status %d", resp.StatusCode)
	}
	r.NoPort = ports.RanOut(err)
	r.Took = time.Since(due)
	return r
}

// why puts an error into a few words. It never repeats the address, which can
// hold a token.
func why(err error) string {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		if wrapped.Timeout() {
			return "no reply in time"
		}
		err = wrapped.Err
	}
	var timeout net.Error
	var dns *net.DNSError
	var op *net.OpError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		return "no reply in time"
	case errors.As(err, &dns):
		return "its host name was not found"
	case errors.As(err, &op) && op.Op == "dial":
		return "could not connect"
	}
	return "the connection broke or the reply made no sense"
}
