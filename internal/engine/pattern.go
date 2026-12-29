package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/morph"
	"github.com/kiki-ki/katanuki/internal/rule"
)

// Kinds of holes.
const (
	action = "action" // a noun that する turns into a verb
	noun   = "noun"
	number = "number"
)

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
	rule rule.Rule
	from []element
	to   []target
}

var (
	hole = regexp.MustCompile(`<(([^<>]*?)\d*)>`)
	// samples stand in for holes while the rule itself is analyzed.
	samples = map[string][]string{action: {"調査", "検討"}, noun: {"部署", "都市"}, number: {"20", "30"}}
)

func (e *Engine) compile(r rule.Rule, wording string) (pattern, error) {
	p := pattern{rule: r}
	used := map[string]string{} // the sample for each hole
	count := map[string]int{}
	var filled strings.Builder
	at, holes := 0, map[int]element{}
	for _, m := range hole.FindAllStringSubmatchIndex(wording, -1) {
		name, kind := wording[m[2]:m[3]], wording[m[4]:m[5]]
		if samples[kind] == nil {
			return p, fmt.Errorf("<%s> は使えない。使えるのは <action>、<noun>、<number>。同じ種類の 2 つ目は <action2> と書く", name)
		}
		if count[kind] == len(samples[kind]) || used[name] != "" {
			return p, fmt.Errorf("同じ穴か、同じ種類の穴が多すぎる: %s", wording)
		}
		used[name] = samples[kind][count[kind]]
		count[kind]++
		filled.WriteString(wording[at:m[0]])
		holes[filled.Len()] = element{hole: kind, name: name}
		filled.WriteString(used[name])
		at = m[1]
	}
	filled.WriteString(wording[at:])
	words, err := e.analyzer.Analyze(filled.String())
	if err != nil {
		return p, err
	}
	seen := 0
	for _, w := range words {
		el := element{word: w}
		if h, ok := holes[w.Start]; ok && slices.Contains(samples[h.hole], w.Surface) {
			el = h
			seen++
		}
		p.from = append(p.from, el)
	}
	if len(p.from) == 0 || seen != len(holes) {
		return p, fmt.Errorf("穴の境目を読み取れない: %s", wording)
	}
	for _, to := range r.Replace {
		t, err := e.target(to, used)
		if err != nil {
			return p, err
		}
		p.to = append(p.to, t)
	}
	return p, nil
}

func (e *Engine) target(text string, used map[string]string) (target, error) {
	unknown := ""
	sample := hole.ReplaceAllStringFunc(text, func(s string) string {
		name := hole.FindStringSubmatch(s)[1]
		if used[name] == "" {
			unknown = s
		}
		return used[name]
	})
	if unknown != "" {
		return target{}, fmt.Errorf("match にない穴を使っている: %s", unknown)
	}
	words, err := e.analyzer.Analyze(sample)
	if err != nil {
		return target{}, err
	}
	return target{text, words[len(words)-1]}, nil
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
	start    int
	end      int // index of the token after the match
	captures map[string][2]int
	can      bool // the text has できる where the rule has する
}

func (p *pattern) match(ts []morph.Token, i int) (match, bool) {
	m := match{pattern: p, start: i, captures: map[string][2]int{}}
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
				if el.hole == action && last.Sub != "サ変接続" && !proven || el.hole == noun && !last.IsNoun() {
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
	case number:
		return t.POS == "名詞" && t.Sub == "数"
	default:
		return t.IsNoun() && t.Sub != "非自立" && t.Sub != "代名詞" || first && t.POS == "接頭詞"
	}
}
