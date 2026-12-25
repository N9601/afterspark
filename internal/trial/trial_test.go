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
	if !errors.Is(err, ErrNotReady) {
		t.Errorf("got %v, want ErrNotReady", err)
	}
}

func TestTooFewRequestsToJudge(t *testing.T) {
	if err := settings("http://localhost", 5).Validate(); err == nil {
		t.Error("5 requests a second with a 1s window was accepted")
	}
}
