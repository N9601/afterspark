package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/N9601/afterspark/internal/search"
	"github.com/N9601/afterspark/internal/trial"
)

func TestExitCodes(t *testing.T) {
	for o, want := range map[trial.Outcome]int{
		trial.Recovered: 0, trial.Unaffected: 0,
		trial.Stuck: 1, trial.Broken: 1,
		trial.Overloaded: 3, trial.Inconclusive: 3,
	} {
		if got := exitCode(o); got != want {
			t.Errorf("%s: exit code %d, want %d", o, got, want)
		}
	}
}

func TestBadCommandsAreErrors(t *testing.T) {
	for _, args := range [][]string{
		{"nonsense"},
		{"test"},
		{"test", "--url", "http://localhost", "--dependency", "localhost:1"},
		{"find", "--url", "http://localhost", "--dependency", "localhost:1", "--max", "50", "--need", "60"},
		{"find", "--min", "9", "--max", "3"},
		{"proxy"},
		{"proxy", "--to", "localhost:1", "--fault", "odd"},
		{"test", "--url", "http://localhost", "--dependency", "localhost:1", "--load", "9", "--fault", "odd"},
	} {
		if code, err := run(context.Background(), args); code != exitError || err == nil {
			t.Errorf("%v: got code %d and error %v", args, code, err)
		}
	}
}

func TestBars(t *testing.T) {
	if got := (screen{}).bars([]float64{0, 0.5, 1, -1}); got != "▁▄█ " {
		t.Errorf("got %q", got)
	}
}

func TestColourOnlyWhenAsked(t *testing.T) {
	r := trial.Report{Load: 60, Outcome: trial.Stuck, Phases: []trial.Phase{{Name: "after", Rate: 60, Worked: []float64{0, 1}}}}
	for _, colour := range []bool{false, true} {
		var b strings.Builder
		screen{&b, colour}.trial(r)
		if !strings.Contains(b.String(), "STUCK") || strings.Contains(b.String(), "\x1b[") != colour {
			t.Errorf("colour %v: got %q", colour, b.String())
		}
	}
}

func TestSqueeze(t *testing.T) {
	got := squeeze([]float64{0, 1, -1, 1, -1, -1, 0.5}, 2)
	if want := []float64{0.5, 1, -1, 0.5}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMetrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "afterspark.prom")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeMetrics(path, searchMetrics(search.Answer{Safe: 48, Unsafe: 51, Tips: true})); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `# HELP afterspark_has_tipping_point 1 if the app got stuck at a load it can normally handle.
# TYPE afterspark_has_tipping_point gauge
afterspark_has_tipping_point 1
# HELP afterspark_safe_load Highest load tried, in requests a second, where the app always recovered.
# TYPE afterspark_safe_load gauge
afterspark_safe_load 48
# HELP afterspark_unsafe_load Lowest load tried above that, in requests a second, where it never recovered.
# TYPE afterspark_unsafe_load gauge
afterspark_unsafe_load 51
`
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// With no keyboard, as in the background, the proxy must keep forwarding.
func TestProxyStaysUpWithoutAKeyboard(t *testing.T) {
	none, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer none.Close()
	old := os.Stdin
	os.Stdin = none
	defer func() { os.Stdin = old }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runProxy(ctx, []string{"--listen", "127.0.0.1:0", "--to", "127.0.0.1:1"})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("it quit by itself: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it did not stop when asked")
	}
}
