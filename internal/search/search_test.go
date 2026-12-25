package search

import (
	"context"
	"math/rand/v2"
	"testing"

	"github.com/N9601/afterspark/internal/trial"
)

// app is a pretend app: it recovers below tips, can go either way from tips up
// to surely, gets stuck above that, and is overloaded from max.
func app(tips, surely, max int) Try {
	return func(_ context.Context, load int) (trial.Report, error) {
		o := trial.Stuck
		switch {
		case load >= max:
			o = trial.Overloaded
		case load < tips, load < surely && rand.IntN(2) == 0:
			o = trial.Recovered
		}
		return trial.Report{Outcome: o}, nil
	}
}

func find(t *testing.T, cfg Config, try Try) Answer {
	t.Helper()
	a, err := Find(context.Background(), cfg, try)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

var cfg = Config{Min: 10, Max: 200, Step: 5, Repeat: 3}

func TestFindsEveryTippingPoint(t *testing.T) {
	for tips := 11; tips <= 200; tips++ {
		a := find(t, cfg, app(tips, tips, 1000))
		if !a.Tips || a.Safe >= tips || a.Unsafe < tips || a.Unsafe-a.Safe > cfg.Step {
			t.Errorf("tips at %d: got safe %d, unsafe %d", tips, a.Safe, a.Unsafe)
		}
	}
}

// Between 60 and 80 this app goes either way. Repeats can still agree by chance,
// so the answer is not always right, but more repeats must make that rare.
func TestRepeatsKeepTheGreyZoneInsideTheAnswer(t *testing.T) {
	missed := func(repeat int) int {
		cfg := cfg
		cfg.Repeat = repeat
		n := 0
		for range 1000 {
			a := find(t, cfg, app(60, 80, 1000))
			if !a.Tips || a.Safe == 0 || a.Unsafe == 0 || a.Safe >= a.Unsafe {
				t.Fatalf("got %+v", a)
			}
			if a.Safe >= 60 || a.Unsafe < 80 {
				n++
			}
		}
		return n
	}
	one, three, ten := missed(1), missed(3), missed(10)
	t.Logf("answers with a side inside the grey zone, of 1000: %d with 1 trial, %d with 3, %d with 10", one, three, ten)
	if three >= one || ten > 30 {
		t.Error("repeating trials did not help enough")
	}
}

func TestAlwaysRecovers(t *testing.T) {
	if a := find(t, cfg, app(1000, 1000, 1000)); a.Safe != 200 || a.Unsafe != 0 || a.Tips {
		t.Errorf("got %+v", a)
	}
}

func TestTipsOnlySomeOfTheTimeAtTheTop(t *testing.T) {
	stuckAtTop := false
	for range 100 {
		a := find(t, cfg, app(190, 1000, 1000))
		for _, tally := range a.Tried {
			stuckAtTop = stuckAtTop || tally.Stuck > 0
			if tally.Stuck > 0 && !a.Tips {
				t.Fatalf("got stuck at %d, but the answer says it never tips: %+v", tally.Load, a)
			}
		}
	}
	if !stuckAtTop {
		t.Error("the case being tested never came up")
	}
}

func TestDoesNotPushFarPastTheTippingPoint(t *testing.T) {
	a := find(t, Config{Min: 10, Max: 1000, Step: 5, Repeat: 3}, app(60, 60, 5000))
	if top := a.Tried[len(a.Tried)-1].Load; top > 120 {
		t.Errorf("tried %d a second on an app that tips at 60", top)
	}
}

func TestNeverRecovers(t *testing.T) {
	if a := find(t, cfg, app(1, 1, 1000)); a.Safe != 0 || a.Unsafe != 10 || !a.Tips {
		t.Errorf("got %+v", a)
	}
}

func TestOverloadIsNotATippingPoint(t *testing.T) {
	if a := find(t, cfg, app(1000, 1000, 120)); a.Tips || a.Safe < 115 || a.Unsafe > 125 {
		t.Errorf("got %+v", a)
	}
}

func TestCountsAppsStillImproving(t *testing.T) {
	a := find(t, Config{Min: 10, Max: 20, Step: 5, Repeat: 2}, func(context.Context, int) (trial.Report, error) {
		return trial.Report{Outcome: trial.Stuck, Improving: true}, nil
	})
	if got := a.Tried[0]; got.Stuck != 2 || got.Improving != 2 {
		t.Errorf("got %+v", got)
	}
}

func TestStopsIfTheAppBreaks(t *testing.T) {
	_, err := Find(context.Background(), cfg, func(context.Context, int) (trial.Report, error) {
		return trial.Report{Outcome: trial.Broken}, nil
	})
	if err == nil {
		t.Error("no error")
	}
}

func TestInconclusiveIsRetriedThenGivenUp(t *testing.T) {
	calls := 0
	_, err := Find(context.Background(), cfg, func(context.Context, int) (trial.Report, error) {
		calls++
		return trial.Report{Outcome: trial.Inconclusive}, nil
	})
	if err == nil || calls != 3 {
		t.Errorf("err %v after %d calls, want an error after 3", err, calls)
	}
}
