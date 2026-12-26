// Package report puts results into words and into a page to open in a browser.
package report

import (
	"fmt"
	"time"

	"github.com/N9601/afterspark/internal/load"
	"github.com/N9601/afterspark/internal/search"
	"github.com/N9601/afterspark/internal/trial"
)

// Tone is how good the news is.
type Tone string

const (
	Good   Tone = "good"
	Bad    Tone = "bad"
	Unsure Tone = "unsure"
)

// Words is a result in plain language, for the terminal and the page alike.
type Words struct {
	Tone    Tone
	Verdict string // one word or two
	Title   string // the finding, as a sentence
	Meaning string
	Next    string // what to do about it, if anything
}

const lookFor = "Look for what keeps the load up: retries with no limit, work for callers who have already given up, or queues with no limit."

// ForTrial describes one trial.
func ForTrial(r trial.Report) Words {
	at := fmt.Sprintf("%g requests a second", r.Load)
	switch r.Outcome {
	case trial.Recovered:
		title := "The app recovered by itself"
		if r.TookSec >= 0.5 {
			title = fmt.Sprintf("The app recovered by itself in %s", seconds(r.TookSec))
		}
		return Words{Good, "Recovered", title,
			"At " + at + ", the trouble ended soon after its cause did.",
			"To see how much more traffic it could take and still recover, run afterspark find."}
	case trial.Unaffected:
		return Words{Good, "Unaffected", "The shock did no harm",
			"At " + at + ", requests kept working all the way through, so there was nothing to recover from.",
			"Try a longer --shock or a longer --delay for a real test."}
	case trial.Stuck:
		w := Words{Bad, "Stuck", "The outage outlived its cause",
			"At " + at + ", the app stayed down after the shock was over. It came back only when the traffic was cut, so its own load was holding it down.",
			lookFor}
		if r.Improving {
			w.Title = "The app was still down when its time ran out"
			w.Meaning = "At " + at + ", the app was getting better, but too slowly to finish in time. It may be slow and not stuck."
			w.Next = "Run it again with a longer --wait to find out."
		}
		return w
	case trial.Broken:
		return Words{Bad, "Broken", "The app never came back",
			"At " + at + ", it stayed down even after the traffic was cut. It has probably crashed, or has a very long backlog.",
			"Check the app's own logs, and restart it before the next test."}
	case trial.Overloaded:
		return Words{Unsure, "Overloaded", "Too much traffic to test",
			"The app cannot handle " + at + " even without a shock, so this says nothing about recovery.",
			"Try again with a lower --load. In detail: " + r.Reason + "."}
	default:
		return Words{Unsure, "No verdict", "This computer could not run the test properly", r.Reason, ""}
	}
}

// ForSearch describes what a search found.
func ForSearch(a search.Answer) Words {
	w := Words{Tone: Bad, Verdict: "Tipping point", Next: lookFor}
	switch {
	case a.Tips && a.Safe == 0:
		w.Title = fmt.Sprintf("The tipping point is below %d requests a second", a.Tried[0].Load)
		w.Meaning = "At no load tried did the app recover every time."
	case a.Tips && a.Unsafe == 0:
		w.Title = fmt.Sprintf("The tipping point is above %d requests a second", a.Safe)
		w.Meaning = "At higher loads the app recovered only some of the time."
	case a.Tips:
		w.Title = fmt.Sprintf("The tipping point is between %d and %d requests a second", a.Safe, a.Unsafe)
		w.Meaning = "Below it the app recovers from the shock. Above it, the outage outlives its cause."
		if gradual(a) {
			w.Meaning += " In between, the same traffic can go either way."
		}
	case a.Safe == 0:
		return Words{Unsure, "Overloaded", "Too much traffic to test",
			"The app was overloaded at every load tried, even without a shock.", "Try again with a lower --min."}
	case a.Unsafe == 0:
		return Words{Good, "No tipping point", fmt.Sprintf("The app always recovered, up to %d requests a second", a.Safe),
			"No load tried left it stuck.", "To look further, raise --max."}
	default:
		return Words{Good, "No tipping point", "The app recovered at every load it can handle",
			fmt.Sprintf("From about %d requests a second it is overloaded even without a shock.", a.Unsafe), ""}
	}
	stuck, improving := 0, 0
	for _, t := range a.Tried {
		stuck += t.Stuck
		improving += t.Improving
	}
	if improving > 0 {
		w.Next = fmt.Sprintf("In %d of the %d stuck trials the app was still improving when its time ran out, so it may only be slow. Run this again with a longer --wait.", improving, stuck)
	}
	return w
}

// gradual reports whether, between Safe and Unsafe, the app recovered at a load
// at or above one where it got stuck. The change is then gradual, not sharp.
func gradual(a search.Answer) bool {
	stuck := false
	for _, t := range a.Tried {
		if t.Load <= a.Safe || t.Load >= a.Unsafe {
			continue
		}
		stuck = stuck || t.Stuck > 0
		if stuck && t.Recovered > 0 {
			return true
		}
	}
	return false
}

// PhaseName is what a phase is called on screen.
func PhaseName(name string) string {
	switch name {
	case "ready":
		return "warm-up"
	case "before":
		return "normal"
	case "cut":
		return "traffic cut"
	case "restored":
		return "traffic back"
	}
	return name
}

// Percent writes a share, or a dash if there is none.
func Percent(share float64) string {
	if share < 0 {
		return "-"
	}
	return fmt.Sprintf("%d%%", int(100*share))
}

func seconds(s float64) string {
	if s < 0.5 {
		return "under half a second"
	}
	if s < 10 {
		return fmt.Sprintf("%.1f seconds", s)
	}
	return fmt.Sprintf("%.0f seconds", s)
}

// length writes out a whole number of seconds, and leaves other lengths as Go does.
func length(d time.Duration) string {
	switch {
	case d == time.Second:
		return "1 second"
	case d%time.Second == 0 && d < 2*time.Minute:
		return fmt.Sprintf("%d seconds", d/time.Second)
	}
	return d.String()
}

// The kinds of shock.
const (
	Slow = "slow"
	Down = "down"
)

// Shock describes a shock in a few words.
func Shock(fault string, delay, shock time.Duration) string {
	if fault == Down {
		return "gone for " + length(shock)
	}
	return fmt.Sprintf("replies %s late for %s", length(delay), length(shock))
}

// Settings is what a test was run with.
type Settings struct {
	URL, Dependency string
	Mix             []load.Request // empty for a GET to URL
	Fault           string         // Slow or Down
	Shock, Delay    time.Duration
	Timeout, Wait   time.Duration
	When            time.Time
}
