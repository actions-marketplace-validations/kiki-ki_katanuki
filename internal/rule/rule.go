package rule

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Rule says how to rewrite the wording in Match. It has either Replace or Ask.
type Rule struct {
	ID       string    `yaml:"-"`
	Match    texts     `yaml:"match"`
	Replace  texts     `yaml:"replace"`
	Ask      string    `yaml:"ask"`
	Except   texts     `yaml:"except"`
	Examples []Example `yaml:"examples"`
	Place    string    `yaml:"-"`
	line     int
	disabled bool
}

type Example struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

func (r Rule) String() string {
	to := strings.Join(r.Replace, " / ")
	if r.Ask != "" {
		to = "？" + r.Ask
	}
	return strings.Join(r.Match, " / ") + " → " + to
}

func (r Rule) validate() error {
	switch {
	case len(r.Match) == 0:
		return errors.New("match がない")
	case (len(r.Replace) == 0) == (r.Ask == ""):
		return errors.New("replace か ask のどちらか 1 つを書く")
	case strings.Contains(strings.Join(r.Replace, ""), "\n"):
		return errors.New("replace に改行は書けない")
	case slices.ContainsFunc(r.Examples, func(x Example) bool { return x.From == "" || x.To == "" }):
		return errors.New("examples は {from: 直す前, to: 直した後} の形で書く")
	}
	return nil
}

// texts is one text or a list of them.
type texts []string

func (t *texts) UnmarshalYAML(n *yaml.Node) error {
	items := []*yaml.Node{n}
	if n.Kind == yaml.SequenceNode {
		items = n.Content
	}
	for _, item := range items {
		if item.Kind != yaml.ScalarNode || strings.TrimSpace(item.Value) == "" {
			return fmt.Errorf("line %d: 語か、語のリストを書く", item.Line)
		}
		*t = append(*t, item.Value)
	}
	return nil
}

type file struct {
	Version int     `yaml:"version"`
	Extends texts   `yaml:"extends"`
	Rules   ruleset `yaml:"rules"`
}

type ruleset []Rule

// keys are checked by hand because Node.Decode ignores the unknown ones.
var keys = []string{"match", "replace", "ask", "except", "examples"}

var id = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (s *ruleset) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: rules は「ID: 規則」の形で書く", n.Line)
	}
	for i := 0; i < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		r, err := parseRule(value)
		r.ID, r.line = key.Value, key.Line
		switch {
		case err != nil:
		case !id.MatchString(r.ID):
			err = errors.New("ID は、英小文字と数字を - でつなぐ")
		case slices.ContainsFunc(*s, func(o Rule) bool { return o.ID == r.ID }):
			err = errors.New("同じ ID の規則がある")
		}
		if err != nil {
			return fmt.Errorf("line %d: %s: %w", key.Line, key.Value, err)
		}
		*s = append(*s, r)
	}
	return nil
}

func parseRule(n *yaml.Node) (r Rule, err error) {
	if n.Tag == "!!bool" && n.Value == "false" {
		return Rule{disabled: true}, nil
	}
	if n.Kind != yaml.MappingNode {
		return r, errors.New("match と replace を書く。規則を外すときは false を書く")
	}
	for i := 0; i < len(n.Content); i += 2 {
		if key := n.Content[i].Value; !slices.Contains(keys, key) {
			return r, fmt.Errorf("知らない項目: %s。使えるのは %s", key, strings.Join(keys, "、"))
		}
	}
	if err := n.Decode(&r); err != nil {
		return r, err
	}
	return r, r.validate()
}

// ParseInline reads a rule without an ID, such as "確認する: 確かめる".
func ParseInline(s string) (Rule, error) {
	var pairs map[string]texts
	if err := yaml.Unmarshal([]byte(s), &pairs); err != nil || len(pairs) != 1 {
		return Rule{}, fmt.Errorf("「確認する: 確かめる」の形で書く: %s", s)
	}
	var r Rule
	for match, replace := range pairs {
		r = Rule{Match: texts{match}, Replace: replace}
	}
	return r, r.validate()
}
