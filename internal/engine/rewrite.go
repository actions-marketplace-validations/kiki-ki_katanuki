package engine

import (
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/doc"
	"github.com/kiki-ki/katanuki/internal/morph"
)

// rewrite returns the text for each candidate of the rule and the byte offset that it
// reaches, which passes the match when the next word has to change too. exact is false
// when a candidate cannot take the form of the matched word.
func (m match) rewrite(text string, ts []morph.Token) (outputs []string, end int, exact bool) {
	last := ts[m.end-1]
	var next morph.Token
	if m.end < len(ts) && ts[m.end].Start == last.End {
		next = ts[m.end]
	}
	inflects := m.pattern.from[len(m.pattern.from)-1].word.Inflects()
	end, exact = last.End, true
	var tails []string
	for _, to := range m.pattern.to {
		output := hole.ReplaceAllStringFunc(to.text, func(s string) string {
			c := m.captures[hole.FindStringSubmatch(s)[1]]
			return text[ts[c[0]].Start:ts[c[1]-1].End]
		})
		tail := next.Surface
		if inflects {
			output = strings.TrimSuffix(output, to.last.Surface)
			word, ok := to.last, to.last.Inflects()
			if ok && m.can {
				word, ok = potential(word)
			}
			head := to.last.Base
			if ok {
				var h, t string
				if h, t, ok = inflect(word, last, next); ok {
					head, tail = h, t
				}
			}
			exact = exact && ok
			output += head
		}
		if tail != next.Surface {
			end = next.End
		}
		outputs, tails = append(outputs, output), append(tails, tail)
	}
	if end > last.End {
		for i := range outputs {
			outputs[i] += tails[i]
		}
	}
	return outputs, end, exact
}

// doubt explains why the only candidate needs a reader. It is empty when the rewrite is safe.
func (e *Engine) doubt(b doc.Block, ts []morph.Token, m match, f Finding, end int, exact bool) (string, error) {
	start, output := ts[m.start].Start, f.Suggestions[0]
	switch {
	case !exact:
		return "この活用には自動で合わせられない", nil
	case f.Text != b.Text[start:end]:
		return "途中に改行や記号がある", nil
	case b.Linkable:
		return "見出しなので、ここへのリンクが切れる可能性がある", nil
	}
	if reason := risk(ts, m, output); reason != "" {
		return reason, nil
	}
	if ok, err := e.keeps(b.Text, ts, start, end, output); err != nil || ok {
		return "", err
	}
	return "直すと前後の語の区切りが変わる", nil
}

// risk explains why the words around a match may not accept the rewrite.
func risk(ts []morph.Token, m match, output string) string {
	i := m.start
	first, last := ts[i], ts[m.end-1]
	noun := func(k int) bool { return k >= 0 && k < len(ts) && ts[k].IsNoun() }
	// A noun with a particle, as in 調査を行う and 調査が可能だ, takes modifiers that a verb does not.
	nominal := false
	if k := slices.IndexFunc(ts[i:m.end], func(t morph.Token) bool { return !t.IsNoun() }); k > 0 {
		after := ts[i+k]
		nominal = after.POS == "助詞" && (after.Surface == "を" || after.Surface == "が")
	}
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
