// Package morph splits Japanese text into words with MeCab and the IPA dictionary.
package morph

import (
	"embed"
	"strings"
	"unicode"

	mecab "github.com/mattn/go-mecab-wasm2go"
)

//go:embed ipadic
var dictionary embed.FS

// Token is a word. Start and End are byte offsets in the analyzed text.
type Token struct {
	Surface, POS, Sub, Type, Form, Base, Reading string
	Start, End                                   int
}

// Inflects reports whether the word changes its form.
func (t Token) Inflects() bool { return t.POS == "動詞" || t.POS == "形容詞" }

// IsNoun reports whether the word is a noun. The dictionary also calls ASCII symbols nouns.
func (t Token) IsNoun() bool {
	return t.POS == "名詞" && strings.IndexFunc(t.Surface, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

type Analyzer struct{ tagger mecab.MeCab }

func New() (*Analyzer, error) {
	tagger, err := mecab.NewFS(dictionary, map[string]string{"dicdir": "ipadic"})
	if err != nil {
		return nil, err
	}
	return &Analyzer{tagger}, nil
}

func (a *Analyzer) Close() { a.tagger.Destroy() }

func (a *Analyzer) Analyze(text string) ([]Token, error) {
	out, err := a.tagger.Parse(text)
	if err != nil {
		return nil, err
	}
	var tokens []Token
	pos := 0
	for _, line := range strings.Split(out, "\n") {
		surface, feature, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		f := append(strings.Split(feature, ","), make([]string, 9)...)
		t := Token{Surface: surface, POS: f[0], Sub: f[1], Type: f[4], Form: f[5], Base: f[6], Reading: f[7]}
		if t.Base == "*" || t.Base == "" {
			t.Base = surface
		}
		// ある in である inflects as the verb does.
		if t.POS == "助動詞" && t.Base == "ある" {
			t.POS = "動詞"
		}
		t.Start = pos + strings.Index(text[pos:], surface)
		t.End = t.Start + len(surface)
		pos = t.End
		tokens = append(tokens, t)
	}
	return tokens, nil
}
