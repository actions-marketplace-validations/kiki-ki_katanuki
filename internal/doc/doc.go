// Package doc takes the prose out of a document and keeps the place of every byte.
package doc

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Block is a run of prose such as a paragraph. Pos maps each byte of Text to the source.
// Linkable means that links elsewhere may contain the text, as they do for a heading.
type Block struct {
	Text     string
	Pos      []int
	Linkable bool
}

var (
	marker  = regexp.MustCompile(`^\s*(?:>\s*)*(?:#{1,6}\s+|[-*+]\s+(?:\[[ xX]\]\s+)?|\d+[.)]\s+)?`)
	starts  = regexp.MustCompile(`^\s*(?:>|#{1,6}\s|[-*+]\s|\d+[.)]\s|\|)`)
	fence   = regexp.MustCompile("^\\s*(?:>\\s*|[-*+]\\s+|\\d+[.)]\\s+)*(?:(`{3,})[^`]*|(~{3,}).*)$")
	opaque  = regexp.MustCompile("^(?:`+[^`]+`+|https?://[^\\s)>」）]+)")
	dropped = regexp.MustCompile(`^(?:<!--.*?-->|\]\([^)\n]*\)|\]\[[^\]\n]*\]|!?\[|\]|\*{1,3}|__|~~|</?[A-Za-z][^>\n]*>|\{#[^}\n]*\})`)
	setext  = regexp.MustCompile(`^\s*(?:=+|-{2,}|[-*_](?:\s*[-*_]){2,})\s*$`)
)

// placeholder stands for code, URLs and quotations, which are not the writer's own prose.
const placeholder = 'X'

type builder struct {
	blocks []Block
	text   strings.Builder
	pos    []int
	quotes int
}

func (b *builder) add(s string, at int) {
	for i := range len(s) {
		b.pos = append(b.pos, at+i)
	}
	b.text.WriteString(s)
}

func (b *builder) flush() {
	if strings.TrimSpace(b.text.String()) != "" {
		b.blocks = append(b.blocks, Block{Text: b.text.String(), Pos: b.pos})
	}
	b.text.Reset()
	b.pos, b.quotes = nil, 0
}

func (b *builder) line(s string, at int, markdown bool) {
	table := markdown && strings.HasPrefix(strings.TrimSpace(s), "|")
	for i := 0; i < len(s); {
		rest := s[i:]
		_, size := utf8.DecodeRuneInString(rest)
		char := rest[:size]
		switch {
		case char == "「" || char == "『":
			if b.quotes == 0 {
				b.add(char+string(placeholder), at+i)
			}
			b.quotes++
		case (char == "」" || char == "』") && b.quotes > 0:
			b.quotes--
			if b.quotes == 0 {
				b.add(char, at+i)
			}
		case b.quotes > 0:
		case opaque.MatchString(rest):
			b.add(string(placeholder), at+i)
			size = len(opaque.FindString(rest))
		case markdown && dropped.MatchString(rest):
			size = len(dropped.FindString(rest))
		case table && char == "|":
			b.flush()
		default:
			b.add(char, at+i)
		}
		i += size
	}
}

// Blocks splits source into prose. Code, front matter and comments are left out.
func Blocks(source string, markdown bool) []Block {
	var b builder
	at, fenced, comment := 0, "", false
	front := false
	for n, raw := range strings.SplitAfter(source, "\n") {
		line, start := strings.TrimRight(raw, "\r\n"), at
		at += len(raw)
		if !markdown {
			if strings.TrimSpace(line) == "" {
				b.flush()
			} else {
				b.line(line, start, false)
			}
			continue
		}
		if n == 0 && strings.TrimPrefix(line, "\ufeff") == "---" {
			front = true
			continue
		}
		if front {
			front = line != "---"
			continue
		}
		if m := fence.FindStringSubmatch(line); m != nil && (fenced == "" || strings.HasPrefix(m[1]+m[2], fenced)) {
			if fenced == "" {
				fenced = m[1] + m[2]
			} else {
				fenced = ""
			}
			b.flush()
			continue
		}
		if fenced != "" {
			continue
		}
		if !comment && strings.HasPrefix(strings.TrimSpace(line), "<!--") {
			comment = true
		}
		if comment {
			comment = !strings.Contains(line, "-->")
			continue
		}
		if strings.TrimSpace(line) == "" || setext.MatchString(line) {
			b.flush()
			continue
		}
		if starts.MatchString(line) {
			b.flush()
		}
		skip := len(marker.FindString(line))
		b.line(line[skip:], start+skip, true)
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			before := len(b.blocks)
			b.flush()
			if len(b.blocks) > before {
				b.blocks[before].Linkable = !strings.Contains(line, "{#")
			}
		}
	}
	b.flush()
	return b.blocks
}
