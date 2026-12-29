// Package engine finds the words of a rule in prose and rewrites them.
package engine

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/doc"
	"github.com/kiki-ki/katanuki/internal/morph"
	"github.com/kiki-ki/katanuki/internal/rule"
)

type Action string

const (
	Fix     Action = "fix"     // safe to rewrite without reading
	Suggest Action = "suggest" // someone has to choose or check
	Ask     Action = "ask"     // only the writer knows the answer
	Found   Action = "found"   // searched for, not a violation
)

// Finding is a place where a rule matches. Start and End are byte offsets in the source.
type Finding struct {
	Start, End  int
	Text        string
	Action      Action
	Suggestions []string
	Note        string
	Rule        rule.Rule
}

type Engine struct {
	analyzer *morph.Analyzer
	patterns []pattern
}

func New(a *morph.Analyzer, rules []rule.Rule) (*Engine, error) {
	e := &Engine{analyzer: a}
	for _, r := range rules {
		for _, wording := range r.Match {
			p, err := e.compile(r, wording)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", cmp.Or(r.Place, wording), err)
			}
			e.patterns = append(e.patterns, p)
		}
	}
	return e, nil
}

// Check returns the findings in source, in order.
func (e *Engine) Check(source string, markdown bool) ([]Finding, error) {
	var found []Finding
	for _, b := range doc.Blocks(source, markdown) {
		ts, err := e.analyzer.Analyze(b.Text)
		if err != nil {
			return nil, err
		}
		for i := 0; i < len(ts); {
			var best match
			for k := range e.patterns {
				if m, ok := e.patterns[k].match(ts, i); ok && m.end >= best.end {
					best = m
				}
			}
			if best.pattern == nil {
				i++
				continue
			}
			f, err := e.report(source, b, ts, best)
			if err != nil {
				return nil, err
			}
			if !excepted(best.pattern.rule.Except, b.Text, ts[i].Start, ts[best.end-1].End) {
				found = append(found, f)
			}
			i = best.end
		}
	}
	return found, nil
}

func excepted(except []string, text string, start, end int) bool {
	for _, x := range except {
		for from := max(0, start-len(x)); from < end; from++ {
			if strings.HasPrefix(text[from:], x) && from+len(x) > start {
				return true
			}
		}
	}
	return false
}

func (e *Engine) report(source string, b doc.Block, ts []morph.Token, m match) (f Finding, err error) {
	place := func(end int) {
		f.Start, f.End = b.Pos[ts[m.start].Start], b.Pos[end-1]+1
		f.Text = source[f.Start:f.End]
	}
	f.Rule = m.pattern.rule
	place(ts[m.end-1].End)
	switch {
	case f.Rule.Ask != "":
		f.Action = Ask
		return f, nil
	case len(f.Rule.Replace) == 0:
		f.Action = Found
		return f, nil
	}

	f.Action = Suggest
	outputs, end, exact := m.rewrite(b.Text, ts)
	f.Suggestions = outputs
	place(end)
	if len(outputs) > 1 {
		return f, nil
	}
	f.Note, err = e.doubt(b, ts, m, f, end, exact)
	if err == nil && f.Note == "" {
		f.Action = Fix
	}
	return f, err
}

// Apply rewrites the findings that are safe.
func Apply(source string, found []Finding) (string, int) {
	n := 0
	for _, f := range slices.Backward(found) {
		if f.Action == Fix {
			source = source[:f.Start] + f.Suggestions[0] + source[f.End:]
			n++
		}
	}
	return source, n
}

// Position converts a byte offset to a line and a column in characters, both from 1.
func Position(source string, at int) (line, column int) {
	before := source[:at]
	return strings.Count(before, "\n") + 1, len([]rune(before[strings.LastIndex(before, "\n")+1:])) + 1
}
