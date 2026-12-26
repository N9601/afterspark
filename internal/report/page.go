package report

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"

	"github.com/N9601/afterspark/internal/search"
	"github.com/N9601/afterspark/internal/trial"
)

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Parse(pageHTML))

type view struct {
	Words
	Facts    []fact
	Strip    *strip // one trial
	Table    []phaseRow
	Kinds    []kindRow // one trial, if it sent more than one kind of request
	Loads    []loadRow // a search
	Settings []fact
	When     string
}

type fact struct{ Name, Value string }

type phaseRow struct{ Name, Traffic, Length, Worked string }

type kindRow struct{ Name, Before, Shock, After string }

type loadRow struct {
	Load   int
	Note   string
	Border string // a line drawn above this row, if any
	Strips []strip
}

// strip is a trial drawn second by second.
type strip struct {
	Label  string
	Tone   Tone
	Phases []stripPhase
	Rest   int // empty seconds at the end, so strips on one page share a scale
}

type stripPhase struct {
	Name string
	Kind string // the name in trial.Phase
	Bars []bar
}

type bar struct {
	Percent int
	Empty   bool // no requests in this second
	Title   string
}

// Trial writes the page for one trial.
func Trial(w io.Writer, s Settings, r trial.Report) error {
	v := view{Words: ForTrial(r), Settings: s.facts(), When: s.When.Format("2 January 2006, 15:04")}
	v.Facts = []fact{{"Traffic", fmt.Sprintf("%g requests a second", r.Load)}, {"Shock", Shock(s.Fault, s.Delay, s.Shock)}}
	switch r.Outcome {
	case trial.Recovered:
		v.Facts = append(v.Facts, fact{"Time to recover", seconds(r.TookSec)})
	case trial.Stuck:
		v.Facts = append(v.Facts, fact{"Still down after", length(s.Wait)})
	}
	st := draw(r)
	v.Strip = &st
	for _, p := range r.Phases {
		sum, n := 0.0, 0
		for _, share := range p.Worked {
			if share >= 0 {
				sum += share
				n++
			}
		}
		worked := "no requests"
		if n > 0 {
			worked = fmt.Sprintf("%d%%", int(100*sum/float64(n)))
		}
		v.Table = append(v.Table, phaseRow{PhaseName(p.Name), fmt.Sprintf("%.3g a second", p.Rate), fmt.Sprintf("%d s", len(p.Worked)), worked})
	}
	for _, k := range r.Kinds {
		v.Kinds = append(v.Kinds, kindRow{k.Name, Percent(k.Before), Percent(k.Shock), Percent(k.After)})
	}
	return page.Execute(w, v)
}

// Search writes the page for a search. trials are all its trials, in any order.
func Search(w io.Writer, s Settings, a search.Answer, trials []trial.Report) error {
	v := view{Words: ForSearch(a), Settings: s.facts(), When: s.When.Format("2 January 2006, 15:04")}
	if a.Safe > 0 {
		v.Facts = append(v.Facts, fact{"Always recovered up to", fmt.Sprintf("%d a second", a.Safe)})
	}
	if a.Unsafe > 0 {
		name := "Never recovered from"
		if !a.Tips {
			name = "Overloaded from"
		}
		v.Facts = append(v.Facts, fact{name, fmt.Sprintf("%d a second", a.Unsafe)})
	}
	v.Facts = append(v.Facts, fact{"Trials run", fmt.Sprint(len(trials))})

	longest := 0
	byLoad := map[int][]strip{}
	for _, r := range trials {
		st := draw(r)
		longest = max(longest, st.length())
		byLoad[int(r.Load)] = append(byLoad[int(r.Load)], st)
	}
	for load, strips := range byLoad {
		for i := range strips {
			strips[i].Rest = longest - strips[i].length()
		}
		row := loadRow{Load: load, Strips: strips}
		if a.Tips && load == a.Safe {
			row.Note = "always recovered"
		}
		if a.Tips && load == a.Unsafe {
			row.Note = "never recovered"
		}
		v.Loads = append(v.Loads, row)
	}
	sort.Slice(v.Loads, func(i, j int) bool { return v.Loads[i].Load < v.Loads[j].Load })
	if a.Tips {
		for i := range v.Loads {
			if v.Loads[i].Load > a.Safe {
				v.Loads[i].Border = "Tipping point"
				break
			}
		}
	}
	return page.Execute(w, v)
}

func (s strip) length() int {
	n := 0
	for _, p := range s.Phases {
		n += len(p.Bars)
	}
	return n
}

func draw(r trial.Report) strip {
	w := ForTrial(r)
	st := strip{Label: w.Verdict, Tone: w.Tone}
	if r.Outcome == trial.Recovered {
		st.Label = "Recovered in " + seconds(r.TookSec)
		if r.TookSec < 0.5 {
			st.Label = "Recovered at once"
		}
	}
	at := 0
	for _, p := range r.Phases {
		sp := stripPhase{Name: PhaseName(p.Name), Kind: p.Name}
		for _, share := range p.Worked {
			at++
			b := bar{Percent: int(100 * share), Title: fmt.Sprintf("Second %d, %s: %d%% worked", at, sp.Name, int(100*share))}
			if share < 0 {
				b = bar{Empty: true, Title: fmt.Sprintf("Second %d, %s: no requests", at, sp.Name)}
			}
			sp.Bars = append(sp.Bars, b)
		}
		if len(sp.Bars) > 0 {
			st.Phases = append(st.Phases, sp)
		}
	}
	return st
}

func (s Settings) facts() []fact {
	facts := []fact{
		{"App", cleanURL(s.URL)},
		{"Dependency", s.Dependency},
		{"Shock", Shock(s.Fault, s.Delay, s.Shock)},
		{"Counts as failed", "no good reply within " + length(s.Timeout)},
		{"Time allowed to recover", length(s.Wait)},
	}
	total := 0
	for _, r := range s.Mix {
		total += r.Weight
	}
	for _, r := range s.Mix {
		facts = append(facts, fact{r.Name, fmt.Sprintf("%.3g%% of requests", 100*float64(r.Weight)/float64(total))})
	}
	return facts
}

// cleanURL leaves out anything that could be secret, because pages get shared.
func cleanURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(not shown)"
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

// Save writes a page to a file with write, replacing it only once it is complete.
func Save(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".afterspark-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := write(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
