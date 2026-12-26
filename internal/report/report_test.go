package report

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/N9601/afterspark/internal/load"
	"github.com/N9601/afterspark/internal/search"
	"github.com/N9601/afterspark/internal/trial"
)

var settings = Settings{URL: "http://me:hunter2@app.test/a?token=s3cret#x", Dependency: "<b>db</b>:1", Shock: time.Second,
	Delay: time.Second, Timeout: time.Second, Wait: time.Second, When: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)}

func TestGradual(t *testing.T) {
	sharp := search.Answer{Tips: true, Safe: 52, Unsafe: 55, Tried: []search.Tally{
		{Load: 52, Recovered: 3}, {Load: 55, Stuck: 3}, {Load: 60, Stuck: 1}}}
	slow := search.Answer{Tips: true, Safe: 25, Unsafe: 60, Tried: []search.Tally{
		{Load: 25, Recovered: 3}, {Load: 30, Stuck: 1}, {Load: 45, Recovered: 1}, {Load: 60, Stuck: 3}}}
	const either = "either way"
	if strings.Contains(ForSearch(sharp).Meaning, either) || !strings.Contains(ForSearch(slow).Meaning, either) {
		t.Errorf("sharp: %q, slow: %q", ForSearch(sharp).Meaning, ForSearch(slow).Meaning)
	}
}

func TestEveryOutcomeHasWords(t *testing.T) {
	for o, tone := range map[trial.Outcome]Tone{
		trial.Recovered: Good, trial.Unaffected: Good, trial.Stuck: Bad, trial.Broken: Bad,
		trial.Overloaded: Unsure, trial.Inconclusive: Unsure,
	} {
		w := ForTrial(trial.Report{Load: 10, Outcome: o, Reason: "why"})
		if w.Tone != tone || w.Title == "" || w.Meaning == "" || w.Verdict == "" {
			t.Errorf("%s: %+v", o, w)
		}
	}
}

func TestSlowIsNotCalledStuckForGood(t *testing.T) {
	w := ForTrial(trial.Report{Load: 10, Outcome: trial.Stuck, Improving: true})
	s := ForSearch(search.Answer{Tips: true, Safe: 1, Unsafe: 2, Tried: []search.Tally{{Load: 2, Stuck: 3, Improving: 2}}})
	if !strings.Contains(w.Next, "--wait") || !strings.Contains(s.Next, "2 of the 3") {
		t.Errorf("trial: %q, search: %q", w.Next, s.Next)
	}
}

func TestQuickRecoveryIsNotZeroSeconds(t *testing.T) {
	var b strings.Builder
	if err := Trial(&b, settings, trial.Report{Load: 60, Outcome: trial.Recovered, TookSec: 0.04}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "0.0 seconds") || !strings.Contains(b.String(), "under half a second") {
		t.Error("a recovery at once should not be shown as 0.0 seconds")
	}
}

func TestPagesAreSafeToShare(t *testing.T) {
	r := trial.Report{Load: 60, Outcome: trial.Stuck, Phases: []trial.Phase{
		{Name: "before", Rate: 60, Worked: []float64{1, 1}}, {Name: "shock", Rate: 60, Worked: []float64{0, -1}}}}
	settings := settings
	settings.Mix = []load.Request{{Name: "POST /buy", URL: "http://app.test/buy?k=s3cret", Body: "hunter2", Weight: 1,
		Header: http.Header{"Authorization": {"hunter2"}}}, {Name: "GET /", Weight: 3}}
	r.Kinds = []trial.Kind{{Name: "POST /buy", Before: 1, Shock: 0, After: -1}, {Name: "GET /", Before: 1, Shock: 1, After: 1}}
	var one, many strings.Builder
	if err := Trial(&one, settings, r); err != nil {
		t.Fatal(err)
	}
	a := search.Answer{Safe: 50, Unsafe: 60, Tips: true, Tried: []search.Tally{{Load: 50, Recovered: 1}, {Load: 60, Stuck: 1}}}
	if err := Search(&many, settings, a, []trial.Report{r, {Load: 50, Outcome: trial.Recovered}}); err != nil {
		t.Fatal(err)
	}
	for name, html := range map[string]string{"trial": one.String(), "search": many.String()} {
		for _, bad := range []string{"hunter2", "s3cret", "<b>db", "ZgotmplZ", "<script", "https://"} {
			if strings.Contains(html, bad) {
				t.Errorf("the %s page contains %q", name, bad)
			}
		}
		if !strings.Contains(html, "http://app.test/a") || !strings.Contains(html, "height:100%") {
			t.Errorf("the %s page is missing the app or its bars", name)
		}
	}
	if !strings.Contains(one.String(), "<td>POST /buy</td><td>100%</td><td>0%</td><td>-</td>") || !strings.Contains(many.String(), "25% of requests") {
		t.Error("the pages should say how each kind of request did and how often it was sent")
	}
	if strings.Count(many.String(), `class="tip"`) != 1 {
		t.Error("the search page should mark the tipping point once")
	}
}

func TestShockWords(t *testing.T) {
	if got := Shock(Slow, time.Second, 5*time.Second); got != "replies 1 second late for 5 seconds" {
		t.Error(got)
	}
	if got := Shock(Down, time.Second, 5*time.Second); got != "gone for 5 seconds" {
		t.Error(got)
	}
}
