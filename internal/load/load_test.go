package load

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// run sends traffic to handler for the given time and returns the results, plus
// how many requests had reached the server when the time was up.
func run(t *testing.T, handler http.HandlerFunc, rate float64, timeout, length time.Duration) ([]Result, int) {
	t.Helper()
	var arrived atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived.Add(1)
		handler(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	atEnd := make(chan int, 1)
	time.AfterFunc(length, func() {
		atEnd <- int(arrived.Load())
		cancel()
	})

	var results []Result
	New(Config{Mix: []Request{Get(srv.URL)}, Rate: rate, Timeout: timeout}).Run(ctx, func(r Result) {
		results = append(results, r)
	})
	return results, <-atEnd
}

func near(got, want int) bool { return got >= want*9/10 && got <= want*11/10 }

func countOK(results []Result) int {
	n := 0
	for _, r := range results {
		if r.OK {
			n++
		}
	}
	return n
}

func TestSendsAtTheRateAsked(t *testing.T) {
	t.Parallel()
	results, _ := run(t, func(http.ResponseWriter, *http.Request) {}, 50, time.Second, 2*time.Second)
	if !near(len(results), 100) {
		t.Errorf("got %d results in 2s at 50 a second, want about 100", len(results))
	}
	if ok := countOK(results); ok != len(results) {
		t.Errorf("only %d of %d were OK", ok, len(results))
	}
}

// The important one: a slow app must not slow the traffic down.
func TestKeepsSendingWhenTheAppIsSlow(t *testing.T) {
	t.Parallel()
	slow := func(http.ResponseWriter, *http.Request) { time.Sleep(1500 * time.Millisecond) }
	results, arrived := run(t, slow, 50, 5*time.Second, time.Second)
	if !near(arrived, 50) {
		t.Errorf("%d requests arrived in the first second, want about 50", arrived)
	}
	if !near(len(results), 50) {
		t.Errorf("got %d results, want one for each of about 50 requests, including those in flight at the end", len(results))
	}
	if ok := countOK(results); ok != len(results) {
		t.Errorf("only %d of %d were OK: requests in flight at the end should be allowed to finish", ok, len(results))
	}
	for _, r := range results {
		if r.Took < 1500*time.Millisecond {
			t.Fatalf("a request took %v, but the app needs 1.5s", r.Took)
		}
	}
}

func TestErrorReplyIsNotOK(t *testing.T) {
	t.Parallel()
	broken := func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusServiceUnavailable) }
	results, _ := run(t, broken, 50, time.Second, time.Second)
	if len(results) == 0 || countOK(results) != 0 {
		t.Errorf("%d of %d were OK, want 0", countOK(results), len(results))
	}
}

func TestLateReplyIsNotOK(t *testing.T) {
	t.Parallel()
	slow := func(http.ResponseWriter, *http.Request) { time.Sleep(600 * time.Millisecond) }
	results, _ := run(t, slow, 50, 200*time.Millisecond, time.Second)
	if len(results) == 0 || countOK(results) != 0 {
		t.Errorf("%d of %d were OK, want 0", countOK(results), len(results))
	}
	for _, r := range results {
		if r.Took > 500*time.Millisecond {
			t.Fatalf("waited %v for a reply, but the timeout is 200ms", r.Took)
		}
	}
}

func TestRateChangesWithoutAPause(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	traffic := New(Config{Mix: []Request{Get(srv.URL)}, Rate: 50, Timeout: time.Second})
	start := time.Now()
	time.AfterFunc(time.Second, func() { traffic.SetRate(10) })
	time.AfterFunc(2*time.Second, func() { traffic.SetRate(100) })
	var perSecond [4]int
	traffic.Run(ctx, func(r Result) { perSecond[min(3, int(r.Due.Sub(start)/time.Second))]++ })
	for i, want := range []int{50, 10, 100} {
		if got := perSecond[i]; got < want*8/10 || got > want*12/10+1 {
			t.Errorf("second %d: sent %d, want about %d", i+1, got, want)
		}
	}
}

func TestSaysWhyWithoutSecrets(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/denied":
			w.WriteHeader(http.StatusUnauthorized)
		case "/slow":
			time.Sleep(500 * time.Millisecond)
		case "/broken":
			panic(http.ErrAbortHandler)
		}
	}))
	defer srv.Close()
	for address, want := range map[string]string{
		srv.URL + "/fine?key=s3cret":         "",
		srv.URL + "/denied?key=s3cret":       "status 401",
		srv.URL + "/slow?key=s3cret":         "no reply in time",
		srv.URL + "/broken?key=s3cret":       "the connection broke or the reply made no sense",
		"http://127.0.0.1:1/?key=s3cret":     "could not connect",
		"http://nowhere.invalid/?key=s3cret": "its host name was not found",
	} {
		timeout := 5 * time.Second
		if want == "no reply in time" {
			timeout = 100 * time.Millisecond
		}
		r := New(Config{Mix: []Request{Get(address)}, Rate: 1, Timeout: timeout}).send(0, time.Now())
		if r.Why != want || r.OK != (want == "") {
			t.Errorf("%s: OK %v, why %q, want %q", address, r.OK, r.Why, want)
		}
	}
}
