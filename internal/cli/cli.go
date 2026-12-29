// Package cli is the command line of katanuki.
package cli

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/engine"
	"github.com/kiki-ki/katanuki/internal/kata"
	"github.com/kiki-ki/katanuki/internal/morph"
)

//go:embed skill.md
var skill string

const usage = `katanuki は、日本語の言い回しを決めた型にそろえる。

使い方:
  katanuki check ファイル...      型から外れた箇所を示す
  katanuki fix ファイル...        安全な箇所を直し、残りを示す
  katanuki find 語 ファイル...    活用も含めて探す
  katanuki rules [語]             有効な規則を示す
  katanuki test                   規則に付けた例を確かめる
  katanuki --skill                エージェント向けの手引きを示す
  katanuki --version

ファイルには、ディレクトリと、標準入力を表す - も使える。
ディレクトリでは .md と .txt を読む。

check、fix、find のオプション:
  -e '確認する → 確かめる'   有効な規則の代わりに、この 1 つを使う。find では使えない
  --changed                  git で前のコミットから変えた行だけを対象にする
  --json                     結果を JSON で示す

終了コード: 0 は指摘なし、1 は指摘あり、2 は失敗。find は、見つかれば 0。

エージェント向け: 手引きが未読なら、katanuki --skill を実行する。
`

type app struct {
	in       io.Reader
	out, err io.Writer
	analyzer *morph.Analyzer
	engines  map[string]*engine.Engine
	one      *engine.Engine // from -e or find
}

// Run returns the exit code.
func Run(args []string, version string, in io.Reader, out, errOut io.Writer) int {
	a := &app{in: in, out: out, err: errOut, engines: map[string]*engine.Engine{}}
	found, err := a.run(args, version)
	if a.analyzer != nil {
		a.analyzer.Close()
	}
	switch {
	case err != nil:
		fmt.Fprintln(errOut, "katanuki:", err)
		return 2
	case found:
		return 1
	}
	return 0
}

func (a *app) run(args []string, version string) (bool, error) {
	if len(args) == 0 {
		return false, errors.New("コマンドがない。使い方は katanuki --help で見られる")
	}
	command, args := args[0], args[1:]
	switch command {
	case "--help", "-h", "help":
		fmt.Fprint(a.out, usage)
		return false, nil
	case "--version":
		fmt.Fprintln(a.out, "katanuki", version)
		return false, nil
	case "--skill":
		return false, a.skill()
	case "rules":
		return false, a.rules(strings.Join(args, " "))
	case "test":
		return a.test()
	case "check", "fix", "find":
		found, err := a.scan(command, args)
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(a.out, usage)
			return false, nil
		}
		return found, err
	}
	return false, fmt.Errorf("知らないコマンド: %s", command)
}

func (a *app) skill() error {
	rules, err := kata.Load(".")
	if err != nil {
		return err
	}
	commands, _, _ := strings.Cut(usage, "\nエージェント向け")
	fmt.Fprintf(a.out, "%s\n## コマンド\n\n```\n%s```\n\n## 有効な規則\n", skill, commands)
	topic := ""
	for _, r := range rules {
		if r.Topic != topic {
			topic = r.Topic
			fmt.Fprintf(a.out, "\n### %s\n\n", topic)
		}
		fmt.Fprintf(a.out, "- %s\n", describe(r))
	}
	return nil
}

func describe(r kata.Rule) string {
	if r.Ask != "" {
		return r.From + " → ？" + r.Ask
	}
	return r.From + " → " + strings.Join(r.To, " / ")
}

func (a *app) rules(word string) error {
	rules, err := kata.Load(".")
	if err != nil {
		return err
	}
	shown := 0
	for _, r := range rules {
		if !strings.Contains(r.Topic+" "+describe(r), word) {
			continue
		}
		shown++
		fmt.Fprintf(a.out, "%s\n", describe(r))
		if word == "" {
			continue
		}
		fmt.Fprintf(a.out, "  %s: %s\n  場所: %s\n", r.Topic, r.Why, r.Place)
		for _, x := range r.Examples {
			fmt.Fprintf(a.out, "  例: %s → %s\n", x[0], x[1])
		}
	}
	if shown == 0 {
		return fmt.Errorf("「%s」を含む規則はない", word)
	}
	return nil
}

func (a *app) test() (bool, error) {
	rules, err := kata.Load(".")
	if err != nil {
		return false, err
	}
	failed, count := false, 0
	for _, r := range rules {
		e, err := a.compile([]kata.Rule{r})
		if err != nil {
			return false, err
		}
		for _, x := range r.Examples {
			count++
			found, err := e.Check(x[0], false)
			if err != nil {
				return false, err
			}
			var got []string
			for _, f := range found {
				for _, s := range f.Suggestions {
					got = append(got, x[0][:f.Start]+s+x[0][f.End:])
				}
			}
			if !slices.Contains(got, x[1]) {
				failed = true
				fmt.Fprintf(a.out, "%s: 「%s」が「%s」にならない。結果: %s\n", r.Place, x[0], x[1], strings.Join(got, " / "))
			}
		}
	}
	fmt.Fprintf(a.out, "規則 %d 件、例 %d 件を確かめた\n", len(rules), count)
	return failed, nil
}

func (a *app) compile(rules []kata.Rule) (*engine.Engine, error) {
	if a.analyzer == nil {
		analyzer, err := morph.New()
		if err != nil {
			return nil, err
		}
		a.analyzer = analyzer
	}
	return engine.New(a.analyzer, rules)
}

func (a *app) engineFor(dir string) (*engine.Engine, error) {
	if a.one != nil {
		return a.one, nil
	}
	if e := a.engines[dir]; e != nil {
		return e, nil
	}
	rules, err := kata.Load(dir)
	if err != nil {
		return nil, err
	}
	e, err := a.compile(rules)
	a.engines[dir] = e
	return e, err
}
