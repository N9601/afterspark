package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/N9601/afterspark/internal/report"
	"github.com/N9601/afterspark/internal/search"
	"github.com/N9601/afterspark/internal/trial"
)

// screen prints results for people, in colour if out is a terminal.
type screen struct {
	out    io.Writer
	colour bool
}

func newScreen(f *os.File) screen {
	info, err := f.Stat()
	terminal := err == nil && info.Mode()&os.ModeCharDevice != 0
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		terminal = false
	}
	// The old Windows console prints colour codes as text.
	if runtime.GOOS == "windows" && os.Getenv("WT_SESSION") == "" && os.Getenv("TERM") == "" {
		terminal = false
	}
	return screen{f, terminal}
}

const (
	red    = "31"
	green  = "32"
	yellow = "33"
	dim    = "2"
	bold   = "1"
)

func (s screen) paint(code, text string) string {
	if !s.colour || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func toneColour(t report.Tone) string {
	return map[report.Tone]string{report.Good: green, report.Bad: red, report.Unsure: yellow}[t]
}

// words prints a verdict, what it means and what to do next.
func (s screen) words(w report.Words) {
	fmt.Fprintf(s.out, "\n  %s  %s\n\n", s.paint(bold+";7;"+toneColour(w.Tone), " "+strings.ToUpper(w.Verdict)+" "), s.paint(bold, w.Title))
	for _, line := range wrap(w.Meaning, 74) {
		fmt.Fprintf(s.out, "  %s\n", line)
	}
	if w.Next != "" {
		fmt.Fprintln(s.out)
		for i, line := range wrap(w.Next, 68) {
			label := "Next: "
			if i > 0 {
				label = "      "
			}
			fmt.Fprintf(s.out, "  %s%s\n", s.paint(dim, label), line)
		}
	}
	fmt.Fprintln(s.out)
}

func (s screen) trial(r trial.Report) {
	per := 1
	for _, p := range r.Phases {
		per = max(per, (len(p.Worked)+maxBars-1)/maxBars)
	}
	each := "one bar a second"
	if per > 1 {
		each = fmt.Sprintf("one bar for every %d seconds", per)
	}
	fmt.Fprintf(s.out, "\n  %s\n\n", s.paint(dim, "Share of requests that worked, "+each))
	for _, p := range r.Phases {
		fmt.Fprintf(s.out, "  %-12s %5.3g/s  %s\n", report.PhaseName(p.Name), p.Rate, s.bars(squeeze(p.Worked, per)))
	}
	if len(r.Kinds) > 0 {
		fmt.Fprintf(s.out, "\n  %s\n\n", s.paint(dim, "Each kind of request"))
		fmt.Fprintf(s.out, "  %-32s %7s %7s %7s\n", "", "normal", "shock", "at end")
		for _, k := range r.Kinds {
			fmt.Fprintf(s.out, "  %-32s %7s %7s %7s\n", k.Name, report.Percent(k.Before), report.Percent(k.Shock), report.Percent(k.After))
		}
	}
	s.words(report.ForTrial(r))
}

const maxBars = 50

// squeeze averages every n seconds into one, leaving out seconds with no requests.
func squeeze(shares []float64, n int) []float64 {
	var out []float64
	for len(shares) > 0 {
		k := min(n, len(shares))
		sum, count := 0.0, 0
		for _, v := range shares[:k] {
			if v >= 0 {
				sum += v
				count++
			}
		}
		if count == 0 {
			out = append(out, -1)
		} else {
			out = append(out, sum/float64(count))
		}
		shares = shares[k:]
	}
	return out
}

// bars draws each share as a block from low (nothing worked) to full height.
func (s screen) bars(shares []float64) string {
	levels := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for _, v := range shares {
		if v < 0 {
			b.WriteRune(' ')
			continue
		}
		colour := red
		if v >= trial.Healthy {
			colour = green
		} else if v >= 0.5 {
			colour = yellow
		}
		b.WriteString(s.paint(colour, string(levels[int(v*float64(len(levels)-1))])))
	}
	return b.String()
}

func (s screen) search(a search.Answer) {
	fmt.Fprintf(s.out, "\n  %s\n\n", s.paint(dim, "Requests a second, one mark a trial"))
	for _, t := range a.Tried {
		marks := s.paint(green, strings.Repeat("●", t.Recovered)) + s.paint(red, strings.Repeat("○", t.Stuck)) + s.paint(yellow, strings.Repeat("×", t.Overloaded))
		pad := strings.Repeat(" ", max(0, 6-t.Recovered-t.Stuck-t.Overloaded))
		note := ""
		switch t.Load {
		case a.Safe:
			note = "highest load where it always recovered"
		case a.Unsafe:
			note = "lowest load where it never recovered"
		}
		fmt.Fprintf(s.out, "  %6d  %s%s  %s\n", t.Load, marks, pad, s.paint(dim, note))
	}
	fmt.Fprintf(s.out, "\n  %s recovered  %s stuck  %s overloaded\n", s.paint(green, "●"), s.paint(red, "○"), s.paint(yellow, "×"))
	s.words(report.ForSearch(a))
}

// wrap breaks text into lines of at most width characters, between words.
func wrap(text string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && len(line)+1+len(word) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	return append(lines, line)
}
