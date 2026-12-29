// Package engine finds the words of a rule in prose and rewrites them.
package engine

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/doc"
	"github.com/kiki-ki/katanuki/internal/kata"
	"github.com/kiki-ki/katanuki/internal/morph"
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
	Rule        kata.Rule
}

type element struct {
	hole string // kind of the hole, or empty for a word
	name string
	word morph.Token
}

type target struct {
	text string // with holes
	last morph.Token
}

type pattern struct {
	rule kata.Rule
	from []element
	to   []target
}

type Engine struct {
	analyzer *morph.Analyzer
	patterns []pattern
}

var (
	hole = regexp.MustCompile(`\{\{([A-Z]+)(?::([^}]+))?\}\}`)
	// samples stand in for holes while the rule itself is analyzed.
	samples = map[string][]string{"サ変": {"調査", "検討"}, "名詞": {"部署", "都市"}, "数": {"20", "30"}}
)

func New(a *morph.Analyzer, rules []kata.Rule) (*Engine, error) {
	e := &Engine{analyzer: a}
	for _, r := range rules {
		p, err := e.compile(r)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", cmp.Or(r.Place, r.From), err)
		}
		e.patterns = append(e.patterns, p)
	}
	return e, nil
}

func (e *Engine) compile(r kata.Rule) (pattern, error) {
	p := pattern{rule: r}
	kinds := map[string]string{}
	used := map[string]int{}
	var filled strings.Builder
	at, holes := 0, map[int]element{}
	for _, m := range hole.FindAllStringSubmatchIndex(r.From, -1) {
		name := r.From[m[2]:m[3]]
		if m[4] < 0 {
			return p, fmt.Errorf("{{%s}} に種類がない。{{%s:サ変}} のように書く", name, name)
		}
		kind := r.From[m[4]:m[5]]
		if samples[kind] == nil {
			return p, fmt.Errorf("{{%s:%s}} の種類は使えない。使えるのは、サ変、名詞、数", name, kind)
		}
		if used[kind] == len(samples[kind]) || kinds[name] != "" {
			return p, fmt.Errorf("同じ名前か、同じ種類の穴が多すぎる: %s", r.From)
		}
		filled.WriteString(r.From[at:m[0]])
		holes[filled.Len()] = element{hole: kind, name: name}
		filled.WriteString(samples[kind][used[kind]])
		kinds[name] = kind
		used[kind]++
		at = m[1]
	}
	filled.WriteString(r.From[at:])
	if strings.Contains(filled.String(), "{{") {
		return p, fmt.Errorf("穴を読み取れない。{{X:サ変}} のように、名前を英大文字で書く: %s", r.From)
	}
	words, err := e.analyzer.Analyze(filled.String())
	if err != nil {
		return p, err
	}
	seen := 0
	for _, w := range words {
		el := element{word: w}
		if h, ok := holes[w.Start]; ok {
			if !slices.Contains(samples[h.hole], w.Surface) {
				return p, fmt.Errorf("穴の境目を読み取れない: %s", r.From)
			}
			el = h
			seen++
		}
		p.from = append(p.from, el)
	}
	if len(p.from) == 0 || seen != len(holes) {
		return p, fmt.Errorf("穴の境目を読み取れない: %s", r.From)
	}
	for _, to := range r.To {
		bad := ""
		sample := hole.ReplaceAllStringFunc(to, func(s string) string {
			kind := kinds[hole.FindStringSubmatch(s)[1]]
			if kind == "" {
				bad = s
				return s
			}
			return samples[kind][0]
		})
		if bad == "" && strings.Contains(sample, "{{") {
			bad = to
		}
		if bad != "" {
			return p, fmt.Errorf("左側にない穴を使っている: %s", bad)
		}
		words, err := e.analyzer.Analyze(sample)
		if err != nil {
			return p, err
		}
		p.to = append(p.to, target{to, words[len(words)-1]})
	}
	return p, nil
}

func same(pattern, text morph.Token) bool {
	if pattern.Surface == text.Surface {
		return true
	}
	// 事 and 出来る are other spellings of こと and できる.
	return pattern.POS == text.POS && pattern.Reading == text.Reading && pattern.Reading != "" &&
		(pattern.Sub == "非自立" || pattern.Base == "できる" || pattern.Base == "出来る")
}

type match struct {
	pattern  *pattern
	end      int // index of the token after the match
	captures map[string][2]int
	can      bool // the text has できる where the rule has する
}

func (p *pattern) match(ts []morph.Token, i int) (match, bool) {
	m := match{pattern: p, captures: map[string][2]int{}}
	var walk func(e, i int) bool
	walk = func(e, i int) bool {
		if e == len(p.from) {
			m.end = i
			return true
		}
		if i >= len(ts) {
			return false
		}
		el, t := p.from[e], ts[i]
		if el.hole != "" {
			end := i
			for end < len(ts) && fits(el.hole, ts[end], end == i) {
				end++
			}
			for ; end > i; end-- {
				last := ts[end-1]
				// する proves that the noun before it is a verbal one, even if the dictionary lacks it.
				proven := last.IsNoun() && e+1 < len(p.from) && p.from[e+1].word.Base == "する"
				if el.hole == "サ変" && last.Sub != "サ変接続" && !proven || el.hole == "名詞" && !last.IsNoun() {
					continue
				}
				if walk(e+1, end) {
					m.captures[el.name] = [2]int{i, end}
					return true
				}
			}
			return false
		}
		if e == len(p.from)-1 && el.word.Inflects() {
			if t.POS == el.word.POS && (t.Base == el.word.Base || same(el.word, morph.Token{POS: t.POS, Surface: t.Base, Reading: t.Reading})) ||
				el.word.Base == "できる" && t.Base == "出来る" {
				return walk(e+1, i+1)
			}
			if e > 0 && el.word.Base == "する" && t.POS == "動詞" && (t.Base == "できる" || t.Base == "出来る") {
				m.can = true
				return walk(e+1, i+1)
			}
			return false
		}
		if same(el.word, t) && walk(e+1, i+1) {
			return true
		}
		// The dictionary may split an unknown word such as サインイン differently in
		// each sentence, so compare the text up to a border that both sides share.
		want, got := "", ""
		for k := e; k < len(p.from) && p.from[k].hole == "" && (k < len(p.from)-1 || !p.from[k].word.Inflects()); k++ {
			want += p.from[k].word.Surface
			for len(got) < len(want) && i < len(ts) && (got == "" || ts[i-1].End == ts[i].Start) {
				got += ts[i].Surface
				i++
			}
			if got == want && walk(k+1, i) {
				return true
			}
		}
		return false
	}
	ok := walk(0, i)
	return m, ok
}

func fits(kind string, t morph.Token, first bool) bool {
	switch kind {
	case "数":
		return t.POS == "名詞" && t.Sub == "数"
	default:
		return t.IsNoun() && t.Sub != "非自立" && t.Sub != "代名詞" || first && t.POS == "接頭詞"
	}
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
			f, err := e.report(source, b, ts, i, best)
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

func (e *Engine) report(source string, b doc.Block, ts []morph.Token, i int, m match) (Finding, error) {
	last := ts[m.end-1]
	var next morph.Token
	if m.end < len(ts) && ts[m.end].Start == last.End {
		next = ts[m.end]
	}
	start, end := ts[i].Start, last.End
	place := func(end int) (int, int) { return b.Pos[start], b.Pos[end-1] + 1 }

	f := Finding{Rule: m.pattern.rule}
	f.Start, f.End = place(end)
	f.Text = source[f.Start:f.End]
	switch {
	case f.Rule.Ask != "":
		f.Action = Ask
		return f, nil
	case len(m.pattern.to) == 0:
		f.Action = Found
		return f, nil
	}

	f.Action = Suggest
	inflects := m.pattern.from[len(m.pattern.from)-1].word.Inflects()
	stretched := end
	var unsure string
	type form struct{ body, tail string }
	var forms []form
	for _, to := range m.pattern.to {
		body := hole.ReplaceAllStringFunc(to.text, func(s string) string {
			c := m.captures[hole.FindStringSubmatch(s)[1]]
			return b.Text[ts[c[0]].Start:ts[c[1]-1].End]
		})
		if !inflects {
			forms = append(forms, form{body, next.Surface})
			continue
		}
		word, ok := to.last, to.last.Inflects()
		body = strings.TrimSuffix(body, word.Surface)
		if ok && m.can {
			word, ok = potential(word)
		}
		var head, tail string
		if ok {
			head, tail, ok = inflect(word, last, next)
		}
		if !ok {
			unsure = "この活用には自動で合わせられない"
			forms = append(forms, form{body + to.last.Base, next.Surface})
			continue
		}
		if tail != next.Surface {
			stretched = next.End
		}
		forms = append(forms, form{body + head, tail})
	}
	for _, x := range forms {
		if stretched > end {
			x.body += x.tail
		}
		f.Suggestions = append(f.Suggestions, x.body)
	}
	end = stretched
	f.Start, f.End = place(end)
	f.Text = source[f.Start:f.End]

	if len(f.Suggestions) > 1 {
		return f, nil
	}
	if unsure == "" && f.Text != b.Text[start:end] {
		unsure = "途中に改行や記号がある"
	}
	if unsure == "" && b.Linkable {
		unsure = "見出しなので、ここへのリンクが切れる可能性がある"
	}
	if unsure == "" {
		unsure = risk(ts, i, m, f.Suggestions[0])
	}
	if unsure == "" {
		ok, err := e.keeps(b.Text, ts, start, end, f.Suggestions[0])
		if err != nil {
			return f, err
		}
		if !ok {
			unsure = "直すと前後の語の区切りが変わる"
		}
	}
	if unsure == "" {
		f.Action = Fix
	}
	f.Note = unsure
	return f, nil
}

// risk explains why the words around a match may not accept the rewrite.
func risk(ts []morph.Token, i int, m match, output string) string {
	first, last := ts[i], ts[m.end-1]
	noun := func(k int) bool { return k >= 0 && k < len(ts) && ts[k].IsNoun() }
	// A noun with a particle, as in 調査を行う, takes modifiers that a verb does not.
	nominal := first.POS == "名詞" && slices.ContainsFunc(ts[i:m.end], func(t morph.Token) bool { return t.POS == "助詞" && t.Surface == "を" })
	if first.POS == "接頭詞" && (first.Surface == "ご" || first.Surface == "お") {
		return "敬語の形が崩れる"
	}
	if i > 0 {
		prev := ts[i-1]
		touching := prev.End == first.Start
		listed := prev.Surface == "・" || prev.Surface == "／" || prev.Surface == "/"
		joined := prev.Surface == "と" || prev.POS == "接続詞" && noun(i-2) || prev.Surface == "や" || prev.Sub == "並立助詞" ||
			(prev.Surface == "、" || prev.Surface == "，") && noun(i-2) && ts[i-2].Sub != "副詞可能"
		if first.POS == "名詞" {
			if (touching && (prev.IsNoun() || prev.POS == "接頭詞") || listed || joined) && !strings.HasPrefix(output, first.Surface) {
				return "前の語とひとまとまりの可能性がある"
			}
			if nominal && joined {
				return "前の語と並んでいる可能性がある"
			}
		}
		if nominal && (prev.Sub == "連体化" || prev.POS == "連体詞" || prev.POS == "助動詞" ||
			prev.Inflects() && prev.Form == "基本形" || prev.Surface == "を" || prev.Surface == "という") {
			return "前の語が名詞を修飾している可能性がある"
		}
	}
	// 削除処理を行う reads better than 削除処理する, unlike a single noun.
	if c, ok := m.captures[m.pattern.from[0].name]; ok && nominal && c[1]-c[0] > 1 {
		return "複合語なので、動詞にすると不自然な可能性がある"
	}
	if last.IsNoun() && noun(m.end) && ts[m.end].Start == last.End {
		return "後ろの語とひとまとまりの可能性がある"
	}
	return ""
}

// keeps analyzes the rewritten text and reports whether the words around it stay the same.
func (e *Engine) keeps(text string, ts []morph.Token, start, end int, output string) (bool, error) {
	after, err := e.analyzer.Analyze(text[:start] + output + text[end:])
	if err != nil {
		return false, err
	}
	shift := len(output) - (end - start)
	spans := func(ts []morph.Token, start, end, shift int) (r [][2]int) {
		for _, t := range ts {
			if t.End <= start {
				r = append(r, [2]int{t.Start, t.End})
			} else if t.Start >= end {
				r = append(r, [2]int{t.Start - shift, t.End - shift})
			}
		}
		return r
	}
	return slices.Equal(spans(ts, start, end, 0), spans(after, start, start+len(output), shift)), nil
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
