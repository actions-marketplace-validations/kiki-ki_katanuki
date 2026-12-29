package engine

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/kata"
	"github.com/kiki-ki/katanuki/internal/morph"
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
	rule kata.Rule
	from []element
	to   []target
}

var (
	hole = regexp.MustCompile(`\{\{([A-Z]+)(?::([^}]+))?\}\}`)
	// samples stand in for holes while the rule itself is analyzed.
	samples = map[string][]string{"サ変": {"調査", "検討"}, "名詞": {"部署", "都市"}, "数": {"20", "30"}}
)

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
