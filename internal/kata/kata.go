// Package kata reads files of writing rules.
package kata

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/katas"
)

// Dir is where a project keeps its own rules.
const Dir = ".katanuki"

const standard = "standard"

// Rule says how to rewrite From. It has either To or Ask.
type Rule struct {
	From     string
	To       []string
	Ask      string
	Topic    string
	Why      string
	Except   []string
	Examples [][2]string
	Place    string
}

var (
	heading = regexp.MustCompile(`^##+ +(.+)$`)
	bullet  = regexp.MustCompile(`^- +(.+)$`)
	nested  = regexp.MustCompile(`^\s+- +(除く|例): *(.+)$`)
	comment = regexp.MustCompile(`(?s)<!--.*?-->`)
)

func split(s, sep string) (parts []string) {
	for _, p := range strings.Split(s, sep) {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

// ParseRule reads "A → B", "A → B / C" or "A → ？question".
func ParseRule(s string) (Rule, error) {
	from, to, ok := strings.Cut(s, "→")
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if !ok || from == "" || to == "" {
		return Rule{}, fmt.Errorf("「A → B」の形になっていない: %s", s)
	}
	for _, mark := range []string{"？", "?"} {
		if ask, found := strings.CutPrefix(to, mark); found {
			if ask = strings.TrimSpace(ask); ask == "" {
				return Rule{}, fmt.Errorf("「？」のあとに、書き手への問いがない: %s", s)
			}
			return Rule{From: from, Ask: ask}, nil
		}
	}
	return Rule{From: from, To: split(to, " / ")}, nil
}

func parse(name, source string) (rules []Rule, extends []string, err error) {
	source = strings.ReplaceAll(strings.TrimPrefix(source, "\ufeff"), "\r\n", "\n")
	source = comment.ReplaceAllStringFunc(source, func(s string) string { return strings.Repeat("\n", strings.Count(s, "\n")) })
	var topic string
	var why []string
	front := false
	for i, line := range strings.Split(source, "\n") {
		place := fmt.Sprintf("%s:%d", name, i+1)
		if line == "---" && (i == 0 || front) {
			front = i == 0
			continue
		}
		if front {
			key, value, _ := strings.Cut(line, ":")
			if key != "extends" {
				return nil, nil, fmt.Errorf("%s: 読めない設定: %s", place, line)
			}
			extends = split(value, ",")
			continue
		}
		if m := heading.FindStringSubmatch(line); m != nil {
			topic, why = m[1], nil
			continue
		}
		if m := nested.FindStringSubmatch(line); m != nil {
			if len(rules) == 0 {
				return nil, nil, fmt.Errorf("%s: 「%s」の上に規則がない", place, m[1])
			}
			last := &rules[len(rules)-1]
			if m[1] == "除く" {
				last.Except = append(last.Except, split(m[2], " / ")...)
				continue
			}
			before, after, ok := strings.Cut(m[2], "→")
			if !ok {
				return nil, nil, fmt.Errorf("%s: 例が「A → B」の形になっていない", place)
			}
			last.Examples = append(last.Examples, [2]string{strings.TrimSpace(before), strings.TrimSpace(after)})
			continue
		}
		if m := bullet.FindStringSubmatch(line); m != nil {
			rule, err := ParseRule(m[1])
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", place, err)
			}
			rule.Topic, rule.Why, rule.Place = topic, strings.Join(why, ""), place
			rules = append(rules, rule)
			continue
		}
		if text := strings.TrimSpace(line); text != "" && topic != "" {
			if strings.HasPrefix(text, "-") {
				return nil, nil, fmt.Errorf("%s: 読めない項目: %s", place, text)
			}
			why = append(why, text)
		}
	}
	return rules, extends, nil
}

// merge puts later rules over earlier ones that rewrite the same words.
func merge(base, over []Rule) []Rule {
	base = slices.DeleteFunc(slices.Clone(base), func(b Rule) bool {
		return slices.ContainsFunc(over, func(o Rule) bool { return o.From == b.From })
	})
	return append(base, over...)
}

func builtin(name string) ([]Rule, error) {
	b, err := katas.Files.ReadFile(name + ".md")
	if err != nil {
		return nil, fmt.Errorf("組み込みの型にない名前: %s", name)
	}
	rules, _, err := parse(name, string(b))
	return rules, err
}

func find(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	for err == nil {
		path := filepath.Join(dir, Dir)
		if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
			return path, nil
		} else if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
			return "", statErr
		}
		if dir == filepath.Dir(dir) {
			break
		}
		dir = filepath.Dir(dir)
	}
	return "", err
}

// Load returns the rules for documents in dir: those in the nearest .katanuki
// directory, or the built-in ones when there is none.
func Load(dir string) ([]Rule, error) {
	path, err := find(dir)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return builtin(standard)
	}
	files, err := filepath.Glob(filepath.Join(path, "*.md"))
	if err != nil {
		return nil, err
	}
	var base, own []Rule
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		rules, extends, err := parse(file, string(b))
		if err != nil {
			return nil, err
		}
		for _, name := range extends {
			more, err := builtin(name)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			base = merge(base, more)
		}
		own = merge(own, rules)
	}
	rules := merge(base, own)
	if len(rules) == 0 {
		return nil, fmt.Errorf("%s に規則がない", path)
	}
	return rules, nil
}
