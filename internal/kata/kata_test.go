package kata

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadExtendsStandard(t *testing.T) {
	dir := t.TempDir()
	docs := filepath.Join(dir, "docs", "deep")
	for _, d := range []string{docs, filepath.Join(dir, Dir)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	own := "---\nextends: standard\n---\n\n## 用語\n\n画面と同じ語を使う。\n\n- アジェンダ → 会議の議題\n- サインインする → ログインする\n  - 除く: シングルサインインする\n  - 例: サインインした → ログインした\n"
	if err := os.WriteFile(filepath.Join(dir, Dir, "words.md"), []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	rules, err := Load(docs)
	if err != nil {
		t.Fatal(err)
	}
	var agenda []string
	for _, r := range rules {
		if r.From == "アジェンダ" {
			agenda = append(agenda, r.To...)
		}
	}
	if !slices.Equal(agenda, []string{"会議の議題"}) {
		t.Errorf("own rule does not replace the standard one: %v", agenda)
	}
	last := rules[len(rules)-1]
	if last.Topic != "用語" || last.Why != "画面と同じ語を使う。" || len(last.Except) != 1 || len(last.Examples) != 1 {
		t.Errorf("got %+v", last)
	}
	if !slices.ContainsFunc(rules, func(r Rule) bool { return r.From == "早めに" }) {
		t.Error("standard rules are missing")
	}
}

func TestParseErrors(t *testing.T) {
	for _, source := range []string{
		"- 矢印がない", "- A →", "- → B", "- A → ？", "---\nunknown: 1\n---\n", "  - 例: A → B", "- A → B\n  - 例: 矢印がない",
		"## 話題\n\n- A → B\n  - 知らない項目",
	} {
		if rules, _, err := parse("x.md", source); err == nil {
			t.Errorf("%q: got %+v, want an error", source, rules)
		}
	}
}
