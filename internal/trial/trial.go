// Package trial shocks a running app once and decides whether it recovered.
package trial

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/N9601/afterspark/internal/load"
	"github.com/N9601/afterspark/internal/ports"
)

// Outcome is the answer a trial gives.
type Outcome string

const (
	// Recovered: the app came back by itself, at full traffic.
	Recovered Outcome = "recovered"
	// Stuck: the app stayed down after the shock was over, and came back only
	// when the traffic was cut. This is a metastable failure.
	Stuck Outcome = "stuck"
	// Broken: the app stayed down even long after the traffic was cut.
	Broken Outcome = "broken"
	// Unaffected: the shock did no harm, so there was nothing to recover from.
	Unaffected Outcome = "unaffected"
	// Overloaded: the app cannot handle this traffic even without a shock.
	Overloaded Outcome = "overloaded"
	// Inconclusive: this computer could not run the test properly.
	Inconclusive Outcome = "inconclusive"
)

// Healthy is the share of requests that must work for the app to count as up.
const Healthy = 0.95

// ErrNotReady means the app did not work even with light traffic and no shock.
var ErrNotReady = errors.New("the app is not answering, even with light traffic and no shock")

// Config describes one trial.
type Config struct {
	URL     string
	Load    float64       // requests a second
	Timeout time.Duration // a reply slower than this counts as failed
	Before  time.Duration // steady traffic before the shock
	Shock   time.Duration // how long the shock lasts
	Window  time.Duration // how long the app must be healthy to count as up
	Wait    time.Duration // how long it gets to come back
	Drain   time.Duration // how long it gets once the traffic is cut
}

// Validate reports settings that cannot give a sound answer.
func (c Config) Validate() error {
	switch {
	case c.URL == "":
		return errors.New("the app's URL is needed")
	case c.Load <= 0:
		return errors.New("the load must be more than 0")
	case c.Timeout <= 0 || c.Before <= 0 || c.Shock <= 0 || c.Window <= 0 || c.Wait <= 0 || c.Drain <= 0:
		return errors.New("every length of time must be more than 0")
	case c.Load*c.Window.Seconds() < 20:
		return fmt.Errorf("at %g requests a second, a window of %v is too short to judge the app: use %v or more",
			c.Load, c.Window, time.Duration(20/c.Load*float64(time.Second)).Round(100*time.Millisecond))
	}
	return nil
}

// light is the traffic used to see whether the app comes back once the load is
// cut: a tenth of the full load, but enough to judge by.
func (c Config) light() float64 {
	return min(max(c.Load/10, 10/c.Window.Seconds()), c.Load/2)
}

// Phase is a stretch of a trial. Worked holds the share of requests that worked
// in each second of it, or -1 for a second with no requests.
type Phase struct {
	Name   string    `json:"name"`
	Rate   float64   `json:"rate"`
	Worked []float64 `json:"worked"`
}

// Report is the result of one trial.
type Report struct {
	Load    float64       `json:"load"`
	Outcome Outcome       `json:"outcome"`
	Reason  string        `json:"reason"`
	Took    time.Duration `json:"-"` // from the end of the shock until healthy, if Recovered
	TookSec float64       `json:"recovery_seconds"`
	// Improving is true if the outcome is Stuck but the app was still getting
	// better when Config.Wait ran out, so it may only be slow.
	Improving bool    `json:"improving"`
	Phases    []Phase `json:"phases"`
}

// Run does one trial. shock must cause the fault, block for its whole length and
// return once it is gone. say, if not nil, is told what is happening.
//
// The traffic never stops between phases, because a short pause can be enough
// to free an app that would otherwise stay stuck.
func Run(ctx context.Context, cfg Config, shock func(context.Context) error, say func(string)) (Report, error) {
	if err := cfg.Validate(); err != nil {
		return Report{}, err
	}
	if say == nil {
		say = func(string) {}
	}
	light := cfg.light()
	traffic := load.New(load.Config{URL: cfg.URL, Rate: light, Timeout: cfg.Timeout})
	seen := &record{}
	ctx, stop := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		traffic.Run(ctx, seen.add)
	}()
	defer func() {
		stop()
		<-finished
	}()

	t := &trial{ctx: ctx, cfg: cfg, traffic: traffic, seen: seen}
	report := func(o Outcome, reason string) (Report, error) {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		// Bad timing here can make a healthy app look broken, or let a stuck
		// one go free, so it overrides any other answer.
		if share := seen.lateShare(t.phases[0].start); share > 0.02 {
			o, reason = Inconclusive, fmt.Sprintf("%.0f%% of requests were sent late, so this computer is too busy to test at this load", share*100)
		}
		if seen.ranOutOfPorts(t.phases[0].start) {
			o, reason = Inconclusive, ports.Advice
		}
		return Report{Load: cfg.Load, Outcome: o, Reason: reason, Phases: t.finished()}, nil
	}

	say(fmt.Sprintf("checking the app with light traffic (%.3g a second)", light))
	t.phase("ready", light)
	if _, ok := t.waitHealthy(cfg.Wait); !ok {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		return Report{}, ErrNotReady
	}

	say(fmt.Sprintf("steady traffic at %g a second for %v", cfg.Load, cfg.Before))
	t.phase("before", cfg.Load)
	start := time.Now()
	t.sleep(cfg.Before + t.settle())
	if worked, _ := seen.share(start, start.Add(cfg.Before)); worked < Healthy {
		return report(Overloaded, fmt.Sprintf("only %.0f%% of requests worked before any shock", worked*100))
	}

	say(fmt.Sprintf("shock for %v", cfg.Shock))
	t.phase("shock", cfg.Load)
	start = time.Now()
	if err := shock(ctx); err != nil {
		return Report{}, err
	}
	over := time.Now()

	say(fmt.Sprintf("shock over, waiting up to %v for a recovery", cfg.Wait))
	t.phase("after", cfg.Load)
	back, ok := t.waitHealthy(cfg.Wait)
	during, _ := seen.share(start, over)
	switch {
	case ok && during >= Healthy:
		return report(Unaffected, fmt.Sprintf("%.0f%% of requests still worked during the shock", during*100))
	case ok:
		took := back.Sub(over)
		r, err := report(Recovered, fmt.Sprintf("healthy again %.1fs after the shock ended", took.Seconds()))
		if r.Outcome == Recovered {
			r.Took, r.TookSec = took, took.Seconds()
		}
		return r, err
	}

	hint, improving := "", t.improving(over)
	if improving {
		hint = "; it was still improving, so give it a longer wait to see whether it recovers slowly"
	}

	say(fmt.Sprintf("still down after %v, cutting the traffic to %.3g a second", cfg.Wait, light))
	t.phase("cut", light)
	// Work piled up while the app was down, and it has to clear that first. So it
	// gets longer here, or a stuck app with a long backlog would look broken.
	if _, ok := t.waitHealthy(cfg.Drain); !ok {
		return report(Broken, fmt.Sprintf("still down %v after the traffic was cut too, so it has crashed or needs even longer to clear its backlog", cfg.Drain))
	}

	say("it came back, restoring the traffic")
	t.phase("restored", cfg.Load)
	start = time.Now()
	t.sleep(cfg.Before + t.settle())
	if worked, _ := seen.share(start, start.Add(cfg.Before)); worked < Healthy {
		return report(Overloaded, fmt.Sprintf("only %.0f%% of requests worked at full traffic, even after a rest and with no shock", worked*100))
	}
	r, err := report(Stuck, fmt.Sprintf("still down %v after the shock ended, and only came back when the traffic was cut%s", cfg.Wait, hint))
	r.Improving = improving && r.Outcome == Stuck
	return r, err
}

type trial struct {
	ctx     context.Context
	cfg     Config
	traffic *load.Traffic
	seen    *record
	phases  []span
}

type span struct {
	name  string
	rate  float64
	start time.Time
}

func (t *trial) phase(name string, rate float64) {
	t.traffic.SetRate(rate)
	t.phases = append(t.phases, span{name, rate, time.Now()})
}

// settle is how long to wait before every request sent so far has a result.
func (t *trial) settle() time.Duration { return t.cfg.Timeout + 100*time.Millisecond }

func (t *trial) sleep(d time.Duration) {
	select {
	case <-time.After(d):
	case <-t.ctx.Done():
	}
}

// waitHealthy waits for the app to be healthy for a whole window, starting
// within limit from now. It returns when that window began.
func (t *trial) waitHealthy(limit time.Duration) (time.Time, bool) {
	start := time.Now()
	for t.ctx.Err() == nil {
		// Only judge requests old enough to have a result. Otherwise the slow
		// ones would be missing and the app would look better than it is.
		to := time.Now().Add(-t.settle())
		from := to.Add(-t.cfg.Window)
		if from.After(start.Add(limit)) {
			return time.Time{}, false
		}
		if !from.Before(start) {
			if worked, n := t.seen.share(from, to); n >= 5 && worked >= Healthy {
				return from, true
			}
		}
		t.sleep(100 * time.Millisecond)
	}
	return time.Time{}, false
}

// improving reports whether clearly more requests worked in the last quarter of
// the time since the shock than in the first quarter.
func (t *trial) improving(since time.Time) bool {
	settled := time.Now().Add(-t.settle())
	quarter := settled.Sub(since) / 4
	first, _ := t.seen.share(since, since.Add(quarter))
	last, _ := t.seen.share(settled.Add(-quarter), settled)
	return last >= first+0.2
}

// finished turns the phases into per-second shares for the report.
func (t *trial) finished() []Phase {
	var out []Phase
	settled := time.Now().Add(-t.settle())
	for i, s := range t.phases {
		end := settled
		if i+1 < len(t.phases) {
			end = t.phases[i+1].start
		}
		p := Phase{Name: s.name, Rate: s.rate, Worked: []float64{}}
		for at := s.start; end.Sub(at) >= time.Second/2; at = at.Add(time.Second) {
			to := at.Add(time.Second)
			if to.After(end) {
				to = end
			}
			worked, n := t.seen.share(at, to)
			if n == 0 {
				worked = -1
			}
			p.Worked = append(p.Worked, worked)
		}
		out = append(out, p)
	}
	return out
}
