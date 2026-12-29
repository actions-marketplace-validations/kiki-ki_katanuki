package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/kiki-ki/katanuki/internal/rule"
)

func run(t *testing.T, in string, args ...string) (code int, out, errOut string) {
	t.Helper()
	var o, e bytes.Buffer
	code = Run(args, "test", strings.NewReader(in), &o, &e)
	return code, o.String(), e.String()
}

func TestStandardExamples(t *testing.T) {
	if code, out, errOut := run(t, "", "test"); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	rules, err := rule.Load(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if len(r.Examples) < len(r.Match) {
			t.Errorf("%s: a wording has no example", r.Place)
		}
	}
}

// The example in the guide has to be one that agents can copy.
func TestSkillExample(t *testing.T) {
	_, example, _ := strings.Cut(guide, "```yaml\n")
	example, _, _ = strings.Cut(example, "```")
	useRules(t, example)
	if code, out, errOut := run(t, "", "test"); code != 0 {
		t.Errorf("exit %d: %s%s", code, out, errOut)
	}
}

func useRules(t *testing.T, rules string) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.WriteFile(rule.File, []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFix(t *testing.T) {
	useRules(t, "version: 1\nextends: standard\nrules:\n  soon: {match: 早めに, ask: いつまでか}\n")
	file := "a.md"
	source := "# 題\r\n\r\n調査を行った。  \r\n`調査を行う`\t早めに出す。\r\n"
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "", "fix", file)
	if code != 1 || !strings.Contains(out, "ask") || !strings.Contains(errOut, "1 か所を直した。残りは 1 か所\nask: ") {
		t.Errorf("exit %d: %s%s", code, out, errOut)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(source, "調査を行った", "調査した", 1); string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
		t.Errorf("mode changed to %v", info.Mode())
	}
}

func TestStdin(t *testing.T) {
	if code, out, _ := run(t, "調査を行った。\n", "fix", "-"); code != 0 || out != "調査した。\n" {
		t.Errorf("fix: exit %d: %q", code, out)
	}
	if code, out, _ := run(t, "確認できた。", "find", "確認する", "-"); code != 0 || out != "-:1:1: found: 確認でき\n" {
		t.Errorf("find: exit %d: %q", code, out)
	}
	if code, _, _ := run(t, "確認が要る。", "find", "確認する", "-"); code != 1 {
		t.Errorf("find without a match: exit %d", code)
	}
	code, out, _ := run(t, "確認した。", "check", "-", "--json", "-e", "確認する: 確かめる")
	var results []result
	if err := json.Unmarshal([]byte(out), &results); err != nil || code != 1 || len(results) != 1 || results[0].Suggestions[0] != "確かめ" {
		t.Errorf("json: exit %d: %s", code, out)
	}
	if code, out, _ := run(t, "本文。", "check", "--json", "-"); code != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("clean: exit %d: %q", code, out)
	}
}

func TestFixChain(t *testing.T) {
	useRules(t, "version: 1\n")
	if code, _, _ := run(t, "本文。", "check", "-"); code != 2 {
		t.Errorf("no rules: exit %d", code)
	}
	useRules(t, `
version: 1
rules:
  a: {match: アジェンダ, replace: 議題}
  b: {match: 議題, replace: 話題}
  c: {match: 右, replace: 左}
  d: {match: 左, replace: 右}
`)
	if code, out, errOut := run(t, "アジェンダを見る。", "fix", "-"); code != 0 || out != "話題を見る。" {
		t.Errorf("exit %d: %s%s", code, out, errOut)
	}
	if code, _, _ := run(t, "右を見る。", "fix", "-"); code != 1 {
		t.Errorf("rules that undo each other: exit %d", code)
	}
}

func TestChanged(t *testing.T) {
	useRules(t, "version: 1\nrules:\n  a: {match: 右, replace: 左}\n")
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "右の一。\n\n右の二。\n\n右の三。\n")
	if code, _, _ := run(t, "", "check", "--changed", "."); code != 2 {
		t.Errorf("outside git: exit %d", code)
	}
	git("init", "-q")
	git("add", "a.md")
	git("commit", "-qm", "a")
	if code, out, _ := run(t, "", "check", "--changed", "a.md"); code != 0 || out != "" {
		t.Errorf("unchanged: exit %d: %s", code, out)
	}
	write("a.md", "右の一。\n\n右の新しい二。\n\n右の三。\n")
	write("new.md", "右。\n")
	if code, _, errOut := run(t, "", "fix", "--changed", "a.md", "new.md"); code != 0 {
		t.Errorf("exit %d: %s", code, errOut)
	}
	got, _ := os.ReadFile("a.md")
	fresh, _ := os.ReadFile("new.md")
	if want := "右の一。\n\n左の新しい二。\n\n右の三。\n"; string(got) != want || string(fresh) != "左。\n" {
		t.Errorf("got %q and %q", got, fresh)
	}
}

func TestHelp(t *testing.T) {
	if code, out, _ := run(t, "", "check", "--help"); code != 0 || out != usage {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestErrors(t *testing.T) {
	for _, args := range [][]string{
		{}, {"unknown"}, {"check"}, {"check", "no-such-file.md"}, {"check", "-e", "矢印なし", "-"},
		{"check", "-e", "確認する → 確かめる", "-"}, {"check", "-e", "<verb>こと: <verb>", "-"}, {"check", "-e", "確認する: <action>する", "-"}, {"rules", "存在しない語"},
		{"check", "-e", "<action>と<action>: <action>", "-"}, {"check", "-e", "確認する: []", "-"}, {"check", "--unknown", "-"}, {"check", "--changed", "-"}, {"find", "-e", "右: 左", "右", "-"},
	} {
		if code, out, errOut := run(t, "", args...); code != 2 || errOut == "" {
			t.Errorf("%v: exit %d: %s%s", args, code, out, errOut)
		}
	}
	if code, _, errOut := run(t, "\x92\xb2", "check", "-"); code != 2 || !strings.Contains(errOut, "UTF-8") {
		t.Errorf("Shift_JIS: exit %d: %s", code, errOut)
	}
}
