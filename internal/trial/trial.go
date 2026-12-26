// Package trial shocks a running app once and decides whether it recovered.
package trial

import (
	"context"
	"errors"
	"fmt"
	"math"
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

// kindHealthy is the share that must work of each kind of request. Without it, a
// page that is one request in fifty could stay down and nobody would be told. It
// is lower than Healthy because a rare kind has only a few requests to judge by.
const kindHealthy = 0.5

// ErrNotReady means the app did not work even with light traffic and no shock.
var ErrNotReady = errors.New("the app is not answering, even with light traffic and no shock")

// Config describes one trial.
type Config struct {
	URL     string
	Mix     []load.Request // what to send, instead of a GET to URL, if not empty
	Load    float64        // requests a second
	Timeout time.Duration  // a reply slower than this counts as failed
	Before  time.Duration  // steady traffic before the shock
	Shock   time.Duration  // how long the shock lasts
	Window  time.Duration  // how long the app must be healthy to count as up
	Wait    time.Duration  // how long it gets to come back
	Drain   time.Duration  // how long it gets once the traffic is cut
}

// Validate reports settings that cannot give a sound answer.
func (c Config) Validate() error {
	switch {
	case c.Load <= 0:
		return errors.New("the load must be more than 0")
	case c.Timeout <= 0 || c.Before <= 0 || c.Shock <= 0 || c.Window <= 0 || c.Wait <= 0 || c.Drain <= 0:
		return errors.New("every length of time must be more than 0")
	case c.URL == "" && len(c.Mix) == 0:
		return errors.New("the app's URL is needed")
	case c.Load*c.Window.Seconds() < 20:
		return fmt.Errorf("at %g requests a second, a window of %v is too short to judge the app: use %v or more",
			c.Load, c.Window, time.Duration(20/c.Load*float64(time.Second)).Round(100*time.Millisecond))
	}
	total := 0
	for _, r := range c.Mix {
		total += r.Weight
	}
	for _, r := range c.Mix {
		if each := c.Load * float64(r.Weight) / float64(total); each*c.Window.Seconds() < 5 {
			return fmt.Errorf("%s would be sent only %.2g times a second, too rarely to judge: raise its weight, the load or the window (to %v or more)",
				r.Name, each, time.Duration(math.Ceil(5/each))*time.Second)
		}
	}
	return nil
}

func (c Config) mix() []load.Request {
	if len(c.Mix) == 0 {
		return []load.Request{load.Get(c.URL)}
	}
	return c.Mix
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

// Kind is how one kind of request did: the share that worked in normal traffic,
// during the shock, and in the last stretch of the time to recover. A share is -1
// if the trial did not get that far.
type Kind struct {
	Name   string  `json:"name"`
	Before float64 `json:"before"`
	Shock  float64 `json:"shock"`
	After  float64 `json:"after"`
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
	// Kinds is empty if all the requests were the same.
	Kinds []Kind `json:"requests,omitempty"`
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
	traffic := load.New(load.Config{Mix: cfg.mix(), Rate: light, Timeout: cfg.Timeout})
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
		return Report{Load: cfg.Load, Outcome: o, Reason: reason, Phases: t.finished(), Kinds: t.kinds()}, nil
	}

	say(fmt.Sprintf("checking the app with light traffic (%.3g a second)", light))
	t.phase("ready", light)
	if _, ok := t.waitHealthy(cfg.Wait); !ok {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		from, to := t.phases[0].start, time.Now()
		if i := t.worst(from, to); i >= 0 {
			return Report{}, fmt.Errorf("%w: %s fails, mostly with: %s", ErrNotReady, cfg.Mix[i].Name, seen.why(i, from, to))
		}
		if why := seen.why(-1, from, to); why != "" {
			return Report{}, fmt.Errorf("%w: requests fail, mostly with: %s", ErrNotReady, why)
		}
		return Report{}, ErrNotReady
	}

	say(fmt.Sprintf("steady traffic at %g a second for %v", cfg.Load, cfg.Before))
	t.phase("before", cfg.Load)
	start := time.Now()
	t.sleep(cfg.Before + t.settle())
	if !t.healthy(start, start.Add(cfg.Before)) {
		return report(Overloaded, fmt.Sprintf("only %s worked before any shock; the rest failed, mostly with: %s", t.worked(start, start.Add(cfg.Before)), seen.why(-1, start, start.Add(cfg.Before))))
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
	switch {
	case ok && t.healthy(start, over):
		return report(Unaffected, fmt.Sprintf("%s still worked during the shock", t.worked(start, over)))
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
	if !t.healthy(start, start.Add(cfg.Before)) {
		return report(Overloaded, fmt.Sprintf("only %s worked at full traffic, even after a rest and with no shock", t.worked(start, start.Add(cfg.Before))))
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

// healthy reports whether the app was up between two times: enough requests
// worked, and no kind of request was down by itself.
func (t *trial) healthy(from, to time.Time) bool {
	worked, _ := t.seen.share(from, to)
	return worked >= Healthy && t.worst(from, to) < 0
}

// worst returns the kind of request that is down by itself, as an index into
// the mix, or -1 if none is. A kind that was not sent in that time is not
// counted against the app.
func (t *trial) worst(from, to time.Time) int {
	found, lowest := -1, kindHealthy
	for i := range t.cfg.Mix {
		if worked, n := t.seen.kind(i, from, to); n > 0 && worked < lowest {
			found, lowest = i, worked
		}
	}
	return found
}

// worked says how many requests worked and names the kind that is down.
func (t *trial) worked(from, to time.Time) string {
	worked, _ := t.seen.share(from, to)
	text := fmt.Sprintf("%.0f%% of requests", worked*100)
	i := t.worst(from, to)
	if i >= 0 && len(t.cfg.Mix) > 1 {
		worked, _ := t.seen.kind(i, from, to)
		text += fmt.Sprintf(" (%.0f%% of %s)", worked*100, t.cfg.Mix[i].Name)
	}
	return text
}

// kinds sums up each kind of request, if there is more than one.
func (t *trial) kinds() []Kind {
	if len(t.cfg.Mix) < 2 {
		return nil
	}
	settled := time.Now().Add(-t.settle())
	var out []Kind
	for i, r := range t.cfg.Mix {
		k := Kind{r.Name, -1, -1, -1}
		for j, s := range t.phases {
			from, to := s.start, settled
			if j+1 < len(t.phases) {
				to = t.phases[j+1].start
			}
			var into *float64
			switch s.name {
			case "before":
				into = &k.Before
			case "shock":
				into = &k.Shock
			case "after":
				into = &k.After
				if last := to.Add(-t.cfg.Window); last.After(from) {
					from = last
				}
			default:
				continue
			}
			if worked, n := t.seen.kind(i, from, to); n > 0 {
				*into = worked
			}
		}
		out = append(out, k)
	}
	return out
}

// window is how long the app must be healthy at a rate. In light traffic a rare
// kind of request may not come up in cfg.Window, and one that was never sent
// says nothing about whether it works. So each kind must fit in three times.
func (c Config) window(rate float64) time.Duration {
	total, rarest := 0, math.MaxInt
	for _, r := range c.Mix {
		total += r.Weight
		rarest = min(rarest, r.Weight)
	}
	if total == 0 {
		return c.Window
	}
	each := rate * float64(rarest) / float64(total)
	return max(c.Window, time.Duration(3/each*float64(time.Second)))
}

// waitHealthy waits for the app to be healthy for a whole window, starting
// within limit from now. It returns when that window began.
func (t *trial) waitHealthy(limit time.Duration) (time.Time, bool) {
	start := time.Now()
	window := t.cfg.window(t.phases[len(t.phases)-1].rate)
	for t.ctx.Err() == nil {
		// Only judge requests old enough to have a result. Otherwise the slow
		// ones would be missing and the app would look better than it is.
		to := time.Now().Add(-t.settle())
		from := to.Add(-window)
		if from.After(start.Add(limit)) {
			return time.Time{}, false
		}
		if !from.Before(start) {
			if _, n := t.seen.share(from, to); n >= 5 && t.healthy(from, to) {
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
