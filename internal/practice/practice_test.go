package practice

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/N9601/afterspark/internal/proxy"
)

// phase is a stretch of traffic at one rate.
type phase struct {
	name   string
	rate   int // requests a second
	length time.Duration
	start  func() // called as the phase begins, may be nil
}

// drive sends the phases back to back and returns the share of requests that
// worked in each. It never waits for earlier requests, not even between phases:
// a pause of under a second is enough to let the stuck app recover.
func drive(s *Shop, phases []phase) map[string]float64 {
	ok := make([]atomic.Int64, len(phases))
	var wg sync.WaitGroup
	begin := time.Now()
	for i, ph := range phases {
		if ph.start != nil {
			go ph.start()
		}
		gap := time.Second / time.Duration(ph.rate)
		for at := time.Duration(0); at < ph.length; at += gap {
			time.Sleep(time.Until(begin.Add(at)))
			wg.Go(func() {
				if s.Buy() == nil {
					ok[i].Add(1)
				}
			})
		}
		begin = begin.Add(ph.length)
		time.Sleep(time.Until(begin))
	}
	wg.Wait()
	share := map[string]float64{}
	for i, ph := range phases {
		gap := time.Second / time.Duration(ph.rate)
		sent := (ph.length + gap - 1) / gap
		share[ph.name] = float64(ok[i].Load()) / float64(sent)
	}
	return share
}

// TestKnownAnswers is the answer key: it checks that each practice app really
// does what its name says before Afterspark is judged against it.
func TestKnownAnswers(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 14 seconds")
	}
	for _, tc := range []struct {
		name     string
		newShop  func(string) *Shop
		load     int
		down     bool // the database is gone, not slow
		recovers bool
	}{
		{"stuck app above the tipping point", NewStuckShop, 60, false, false},
		{"stuck app below the tipping point", NewStuckShop, 40, false, true},
		{"fixed app above the tipping point", NewFixedShop, 60, false, true},
		// Queries never reach a database that is gone, so no backlog builds up.
		{"stuck app when the database is gone", NewStuckShop, 60, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, err := StartDatabase("127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			p, err := proxy.Start("127.0.0.1:0", db.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			shop := tc.newShop(p.Addr())
			defer shop.Close()

			const shock = 3 * time.Second
			got := drive(shop, []phase{
				{name: "before", rate: tc.load, length: time.Second},
				{name: "shock", rate: tc.load, length: shock, start: func() {
					if tc.down {
						if err := p.Outage(context.Background(), shock); err != nil {
							t.Error(err)
						}
						return
					}
					p.Shock(context.Background(), time.Second, shock)
				}},
				{name: "settle", rate: tc.load, length: 3 * time.Second},
				{name: "after", rate: tc.load, length: 2 * time.Second},
				{name: "cut", rate: 5, length: 3 * time.Second},
				{name: "restored", rate: tc.load, length: 2 * time.Second},
			})
			t.Logf("share that worked: %v", got)

			atLeast := func(name string, want float64) {
				if got[name] < want {
					t.Errorf("%s: %.0f%% worked, want at least %.0f%%", name, got[name]*100, want*100)
				}
			}
			atMost := func(name string, want float64) {
				if got[name] > want {
					t.Errorf("%s: %.0f%% worked, want at most %.0f%%", name, got[name]*100, want*100)
				}
			}
			atLeast("before", 0.95)
			atMost("shock", 0.4)
			if tc.recovers {
				atLeast("after", 0.95)
			} else {
				atMost("after", 0.05)
			}
			// A crash would stay broken. This frees itself once the load drops,
			// and then copes with the full load again.
			atLeast("restored", 0.95)
		})
	}
}

// The known answers rest on the database's capacity, so measure it.
func TestDatabaseCapacity(t *testing.T) {
	t.Parallel()
	db, err := StartDatabase("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := newClient(db.Addr())
	defer c.close()

	const queries = 400
	start := time.Now()
	var wg sync.WaitGroup
	for range queries {
		wg.Go(func() {
			if err := c.query(time.Minute); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got := queries / time.Since(start).Seconds()
	want := 1 / QueryTime.Seconds()
	t.Logf("%.1f queries a second", got)
	if got < want*0.97 || got > want*1.03 {
		t.Errorf("answered %.1f queries a second, want about %.0f", got, want)
	}
}
