package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDemo(t *testing.T) {
	t.Parallel()
	page := filepath.Join(t.TempDir(), "demo.html")
	code, err := run(context.Background(), []string{"demo", "--report", page})
	if code != exitOK || err != nil {
		t.Fatalf("got code %d and error %v", code, err)
	}
	if got, err := os.ReadFile(page); err != nil || !strings.Contains(string(got), "outlived its cause") {
		t.Errorf("the page does not show the stuck app (%v)", err)
	}
}

func TestDemoStopsWhenAsked(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	began := time.Now()
	if code, err := run(ctx, []string{"demo"}); code != exitError || err == nil {
		t.Errorf("got code %d and error %v", code, err)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("took %v to stop", took)
	}
}

func TestFirstReal(t *testing.T) {
	real := errors.New("real")
	for _, tc := range [][2]error{{real, context.Canceled}, {context.Canceled, real}, {real, nil}, {nil, real}} {
		if got := firstReal(tc[0], tc[1]); got != real {
			t.Errorf("%v: got %v", tc, got)
		}
	}
	if got := firstReal(nil, nil); got != nil {
		t.Errorf("got %v", got)
	}
}
