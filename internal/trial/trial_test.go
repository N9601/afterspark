package trial

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/N9601/afterspark/internal/load"
	"github.com/N9601/afterspark/internal/practice"
	"github.com/N9601/afterspark/internal/proxy"
)

func settings(url string, load float64) Config {
	return Config{
		URL: url, Load: load, Timeout: time.Second,
		Before: time.Second, Shock: 3 * time.Second, Window: time.Second, Wait: 4 * time.Second, Drain: 20 * time.Second,
	}
}

func check(t *testing.T, cfg Config, shock func(context.Context) error, want Outcome) {
	t.Helper()
	r, err := Run(context.Background(), cfg, shock, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %s", r.Outcome, r.Reason)
	if r.Outcome != want {
		t.Errorf("got %q, want %q; phases: %v", r.Outcome, want, r.Phases)
	}
}

// The practice apps have known answers, so the verdict must match them.
func TestPracticeApps(t *testing.T) {
	for _, tc := range []struct {
		name    string
		newShop func(string) *practice.Shop
		load    float64
		want    Outcome
	}{
		{"stuck app above its tipping point", practice.NewStuckShop, 60, Stuck},
		{"stuck app below its tipping point", practice.NewStuckShop, 40, Recovered},
		{"stuck app with a long backlog", practice.NewStuckShop, 150, Stuck},
		{"stuck app with too much traffic", practice.NewStuckShop, 300, Overloaded},
		{"fixed app", practice.NewFixedShop, 60, Recovered},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, err := practice.StartDatabase("127.0.0.1:0")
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
			srv := httptest.NewServer(shop)
			defer srv.Close()

			cfg := settings(srv.URL, tc.load)
			check(t, cfg, func(ctx context.Context) error { return p.Shock(ctx, time.Second, cfg.Shock) }, tc.want)
		})
	}
}

// fakeApp answers 200 or 503 depending on up.
func fakeApp(t *testing.T, up *atomic.Bool) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// This app comes back a little at a time, over about 12 seconds.
func TestSlowRecoveryIsPointedOut(t *testing.T) {
	t.Parallel()
	var over atomic.Int64 // when the shock ended, in Unix ms, or 0
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if at := over.Load(); at != 0 && n.Add(1)%10 >= (time.Now().UnixMilli()-at)/1200 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	shock := func(context.Context) error { over.Store(time.Now().UnixMilli()); return nil }
	cfg := settings(srv.URL, 40)
	cfg.Wait = 6 * time.Second
	r, err := Run(context.Background(), cfg, shock, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != Stuck || !r.Improving || !strings.Contains(r.Reason, "still improving") {
		t.Errorf("got %s: %s", r.Outcome, r.Reason)
	}
}

func TestCrashIsBrokenNotStuck(t *testing.T) {
	t.Parallel()
	var up atomic.Bool
	up.Store(true)
	crash := func(context.Context) error { up.Store(false); return nil }
	cfg := settings(fakeApp(t, &up), 40)
	cfg.Drain = 4 * time.Second
	check(t, cfg, crash, Broken)
}

func TestHarmlessShock(t *testing.T) {
	t.Parallel()
	var up atomic.Bool
	up.Store(true)
	nothing := func(context.Context) error { time.Sleep(time.Second); return nil }
	check(t, settings(fakeApp(t, &up), 40), nothing, Unaffected)
}

func TestAppThatIsDownFromTheStart(t *testing.T) {
	t.Parallel()
	var up atomic.Bool
	_, err := Run(context.Background(), settings(fakeApp(t, &up), 40), nil, nil)
	if !errors.Is(err, ErrNotReady) || !strings.Contains(err.Error(), "status 503") {
		t.Errorf("got %v, want ErrNotReady", err)
	}
}

func TestTooFewRequestsToJudge(t *testing.T) {
	if err := settings("http://localhost", 5).Validate(); err == nil {
		t.Error("5 requests a second with a 1s window was accepted")
	}
}

// Half of this traffic needs no query, so the tipping point is at twice the
// load: 50 queries a second is now 100 requests a second.
func TestMixMovesTheTippingPoint(t *testing.T) {
	for rate, want := range map[float64]Outcome{80: Recovered, 130: Stuck} {
		t.Run(string(want), func(t *testing.T) {
			t.Parallel()
			db, err := practice.StartDatabase("127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			p, err := proxy.Start("127.0.0.1:0", db.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			shop := practice.NewStuckShop(p.Addr())
			defer shop.Close()
			srv := httptest.NewServer(shop)
			defer srv.Close()

			cfg := settings("", rate)
			cfg.Mix = mixOf(srv.URL, 1, 1)
			r, err := Run(context.Background(), cfg, func(ctx context.Context) error { return p.Shock(ctx, time.Second, cfg.Shock) }, nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.Outcome != want || len(r.Kinds) != 2 {
				t.Fatalf("got %s: %s %v", r.Outcome, r.Reason, r.Kinds)
			}
			buy, about := r.Kinds[0], r.Kinds[1]
			if about.Shock < Healthy || about.After < Healthy || buy.Before < Healthy || buy.Shock > 0.5 || (buy.After < 0.5) != (want == Stuck) {
				t.Errorf("wrong shares: %+v", r.Kinds)
			}
		})
	}
}

func mixOf(url string, buy, about int) []load.Request {
	a, b := load.Get(url+"/buy"), load.Get(url+"/about")
	a.Name, a.Weight, b.Name, b.Weight = "buy", buy, "about", about
	return []load.Request{a, b}
}

// 96% of requests work all the way through, but buying never comes back. That
// must not count as healthy.
func TestRarePageThatStaysDownIsNoticed(t *testing.T) {
	t.Parallel()
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() && r.URL.Path == "/buy" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	cfg := settings("", 200)
	cfg.Mix, cfg.Drain = mixOf(srv.URL, 1, 24), 4*time.Second
	check(t, cfg, func(context.Context) error { down.Store(true); return nil }, Broken)

	_, err := Run(context.Background(), cfg, nil, nil)
	if !errors.Is(err, ErrNotReady) || !strings.Contains(err.Error(), "buy fails, mostly with: status 503") {
		t.Errorf("got %v, want it to name the request that fails", err)
	}
}

func TestTooRareToJudge(t *testing.T) {
	cfg := settings("", 100)
	cfg.Mix = mixOf("http://localhost", 1, 99)
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "buy") {
		t.Errorf("one buy a second with a 1s window: got %v", err)
	}
}
