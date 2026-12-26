// Package search finds the load at which an app stops recovering from a shock.
package search

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/N9601/afterspark/internal/trial"
)

// Try runs one trial at a load.
type Try func(ctx context.Context, load int) (trial.Report, error)

// Config describes the search. Loads are in requests a second.
type Config struct {
	Min, Max int
	Step     int // stop when the answer is known to within this much
	Repeat   int // trials needed at each side of the answer
}

// Validate reports settings that make no sense.
func (c Config) Validate() error {
	switch {
	case c.Min < 1 || c.Max <= c.Min:
		return errors.New("the lowest load must be at least 1, and the highest must be more than the lowest")
	case c.Step < 1:
		return errors.New("the step must be at least 1")
	case c.Repeat < 1:
		return errors.New("the number of repeats must be at least 1")
	}
	return nil
}

// Tally is what happened at one load.
type Tally struct {
	Load       int `json:"load"`
	Recovered  int `json:"recovered"`
	Stuck      int `json:"stuck"`
	Overloaded int `json:"overloaded"`
	Improving  int `json:"improving"` // how many of Stuck were still getting better
}

func (t Tally) trials() int { return t.Recovered + t.Stuck + t.Overloaded }

// Answer is what the search found.
type Answer struct {
	// Safe is the highest load found where the app recovered every time, or 0
	// if there was none.
	Safe int `json:"safe"`
	// Unsafe is the lowest load found above Safe where it never recovered, or 0
	// if there was none. The tipping point is between the two.
	Unsafe int `json:"unsafe"`
	// Tips is true if the app got stuck at some load between Safe and Unsafe. If
	// it is false and Unsafe is set, Unsafe is just more traffic than the app can
	// handle at all.
	Tips  bool    `json:"tips"`
	Tried []Tally `json:"tried"`
}

// Find looks for the tipping point. It doubles the load until the app fails to
// recover, halves the gap until it is narrow enough, then repeats the trials on
// both sides. Near the tipping point the same load can go either way, so if the
// repeats disagree it moves that side outwards until they agree.
func Find(ctx context.Context, cfg Config, try Try) (Answer, error) {
	if err := cfg.Validate(); err != nil {
		return Answer{}, err
	}
	s := &searcher{ctx: ctx, cfg: cfg, try: try, tried: map[int]*Tally{}}
	answer, err := s.find()
	for _, t := range s.tried {
		answer.Tried = append(answer.Tried, *t)
	}
	sort.Slice(answer.Tried, func(i, j int) bool { return answer.Tried[i].Load < answer.Tried[j].Load })
	return answer, err
}

type searcher struct {
	ctx   context.Context
	cfg   Config
	try   Try
	tried map[int]*Tally
}

func (s *searcher) find() (Answer, error) {
	// Climb from the bottom, doubling the load, so the app is not pushed much
	// further past its tipping point than it has to be. Above lo nothing is
	// known to recover, and hi is the first load that did not.
	lo, hi := 0, 0
	for load := s.cfg.Min; hi == 0 && lo < s.cfg.Max; load = min(load*2, s.cfg.Max) {
		ok, err := s.once(load)
		if err != nil {
			return Answer{}, err
		}
		if ok {
			lo = load
		} else {
			hi = load
		}
	}
	for lo > 0 && hi-lo > s.cfg.Step {
		mid := (lo + hi) / 2
		ok, err := s.once(mid)
		if err != nil {
			return Answer{}, err
		}
		if ok {
			lo = mid
		} else {
			hi = mid
		}
	}

	var a Answer
	var err error
	if lo > 0 {
		if a.Safe, err = s.settle(lo, -s.cfg.Step, func(t *Tally) bool { return t.Recovered == t.trials() }); err != nil {
			return a, err
		}
	}
	if hi > 0 {
		if a.Unsafe, err = s.settle(hi, s.cfg.Step, func(t *Tally) bool { return t.Recovered == 0 }); err != nil {
			return a, err
		}
	}
	for load, t := range s.tried {
		if t.Stuck > 0 && load > a.Safe && (a.Unsafe == 0 || load <= a.Unsafe) {
			a.Tips = true
		}
	}
	return a, nil
}

// settle repeats the trials at load. If they do not all agree, it moves by step
// and tries again. It returns 0 if it leaves the range.
func (s *searcher) settle(load, step int, agree func(*Tally) bool) (int, error) {
	for ; load >= s.cfg.Min && load <= s.cfg.Max; load += step {
		for s.tried[load] == nil || s.tried[load].trials() < s.cfg.Repeat && agree(s.tried[load]) {
			if _, err := s.once(load); err != nil {
				return 0, err
			}
		}
		if agree(s.tried[load]) {
			return load, nil
		}
	}
	return 0, nil
}

// once runs a trial and reports whether the app recovered. A trial that gives no
// answer is run again, up to three times in all.
func (s *searcher) once(load int) (bool, error) {
	var last trial.Report
	for range 3 {
		r, err := s.try(s.ctx, load)
		if err != nil {
			return false, err
		}
		last = r
		t := s.tried[load]
		if t == nil {
			t = &Tally{Load: load}
		}
		switch r.Outcome {
		case trial.Recovered, trial.Unaffected:
			t.Recovered++
		case trial.Stuck:
			t.Stuck++
			if r.Improving {
				t.Improving++
			}
		case trial.Overloaded:
			t.Overloaded++
		case trial.Broken:
			return false, fmt.Errorf("the app broke at %d requests a second and has to be restarted: %s", load, r.Reason)
		default:
			continue
		}
		s.tried[load] = t
		return r.Outcome == trial.Recovered || r.Outcome == trial.Unaffected, nil
	}
	return false, fmt.Errorf("no clear answer at %d requests a second after 3 tries: %s", load, last.Reason)
}
