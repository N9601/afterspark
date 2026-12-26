package load

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func env(name string) (string, bool) {
	v, ok := map[string]string{"TOKEN": "s3cret", "QUOTE": `a"b`}[name]
	return v, ok
}

func TestOrderIsEvenAndExact(t *testing.T) {
	got := order([]Request{{Weight: 4}, {Weight: 2}, {Weight: 1}})
	if want := []int{0, 1, 0, 2, 0, 1, 0}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestReadMix(t *testing.T) {
	mix, err := ReadMix(strings.NewReader(`[
		{"path": "/search?q=${TOKEN}", "weight": 3},
		{"method": "post", "path": "/login", "headers": {"Authorization": "Bearer ${TOKEN}"},
		 "body": {"note": "${QUOTE} <&> $5", "id": 12345678901234567}},
		{"name": "raw", "method": "PUT", "path": "/login", "body": "a=${TOKEN}"}
	]`), "http://app.test/", env)
	if err != nil {
		t.Fatal(err)
	}
	search, login, raw := mix[0], mix[1], mix[2]
	if search.Name != "GET /search" || search.URL != "http://app.test/search?q=s3cret" || search.Weight != 3 {
		t.Errorf("search: %+v", search)
	}
	if login.Name != "POST /login" || login.Weight != 1 || login.Header.Get("Authorization") != "Bearer s3cret" ||
		login.Header.Get("Content-Type") != "application/json" || login.Body != `{"id":12345678901234567,"note":"a\"b <&> $5"}` {
		t.Errorf("login: %+v", login)
	}
	if raw.Name != "raw" || raw.Body != "a=s3cret" || raw.Header.Get("Content-Type") != "" {
		t.Errorf("raw: %+v", raw)
	}
}

func TestBadMixesAreRefused(t *testing.T) {
	const app = "http://app.test"
	for _, tc := range []struct{ list, base, want string }{
		{`[]`, app, "no requests"},
		{`{"path": "/"}`, app, "JSON list"},
		{`[{"path": "/", "wieght": 2}]`, app, "wieght"},
		{`[{"path": "/"}] x`, app, "after the end"},
		{`[{"path": "/", "weight": 0}]`, app, "weight"},
		{`[{"path": "/a"}, {"path": "/a?x=1"}]`, app, "two called"},
		{`[{"path": "http://other.test/"}]`, app, "single /"},
		{`[{"path": "//other.test/"}]`, app, "single /"},
		{`[{"path": "/", "body": "${NOPE}"}]`, app, "NOPE"},
		{`[{"path": "/", "method": "A B"}]`, app, "not valid"},
		{`[{"path": "/"}]`, "", "address"},
		{`[{"path": "/"}]`, app + "/shop", "no path"},
	} {
		if _, err := ReadMix(strings.NewReader(tc.list), tc.base, env); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s at %q: got error %v, want one with %q", tc.list, tc.base, err, tc.want)
		}
	}
}

func TestMixIsSentAsWritten(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	got := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[r.Method+" "+r.URL.String()+" "+r.Host+" "+r.Header.Get("X-Key")+" "+string(body)]++
		mu.Unlock()
		if r.Method == "POST" {
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()
	mix, err := ReadMix(strings.NewReader(`[{"path": "/a?b=1", "weight": 3, "headers": {"Host": "shop.test"}},
		{"path": "/buy", "method": "POST", "headers": {"x-key": "${TOKEN}"}, "body": "hi"}]`), srv.URL, env)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	New(Config{Mix: mix, Rate: 80, Timeout: time.Second}).Run(ctx, func(r Result) {
		if r.OK != (r.Kind == 0) {
			t.Errorf("a request of kind %d: OK is %v", r.Kind, r.OK)
		}
	})
	host := strings.TrimPrefix(srv.URL, "http://")
	page, buy := got["GET /a?b=1 shop.test  "], got["POST /buy "+host+" s3cret hi"]
	if len(got) != 2 || !near(page, 60) || !near(buy, 20) {
		t.Errorf("got %v, want about 60 pages and 20 buys", got)
	}
}
