// Package cli is the command line of katanuki.
package cli

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kiki-ki/katanuki/internal/engine"
	"github.com/kiki-ki/katanuki/internal/kata"
	"github.com/kiki-ki/katanuki/internal/morph"
)

//go:embed skill.md
var skill string

const usage = `katanuki は、日本語の言い回しを決めた型にそろえる。

使い方:
  katanuki check [-e 規則] [--json] ファイル...   型から外れた箇所を示す
  katanuki fix   [-e 規則] [--json] ファイル...   安全な箇所を直し、残りを示す
  katanuki find  [--json] 語 ファイル...          活用も含めて探す
  katanuki rules [語]                             有効な規則を示す
  katanuki test                                   規則に付けた例を確かめる
  katanuki --skill                                エージェント向けの手引きを示す
  katanuki --version

ファイルには、ディレクトリと、標準入力を表す - も使える。
ディレクトリでは .md と .txt を読む。
-e '確認する → 確かめる' は、有効な規則の代わりに、この 1 つを使う。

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
	fmt.Fprint(a.out, skill)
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

// parseFlags lets flags follow file names, which the flag package does not.
func parseFlags(flags *flag.FlagSet, args []string) (rest []string, err error) {
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		args = flags.Args()
		if len(args) == 0 {
			return rest, nil
		}
		rest, args = append(rest, args[0]), args[1:]
	}
}

type result struct {
	File        string        `json:"file"`
	Line        int           `json:"line"`
	Column      int           `json:"column"`
	Action      engine.Action `json:"action"`
	Text        string        `json:"text"`
	Suggestions []string      `json:"suggestions,omitempty"`
	Ask         string        `json:"ask,omitempty"`
	Note        string        `json:"note,omitempty"`
	Topic       string        `json:"topic,omitempty"`
	Why         string        `json:"why,omitempty"`
}

func (a *app) scan(command string, args []string) (bool, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	expr := flags.String("e", "", "")
	asJSON := flags.Bool("json", false, "")
	paths, err := parseFlags(flags, args)
	if err != nil {
		return false, fmt.Errorf("オプションを読み取れない: %w", err)
	}
	var rule kata.Rule
	switch {
	case command == "find":
		if len(paths) == 0 {
			return false, errors.New("探す語がない")
		}
		rule, paths = kata.Rule{From: paths[0]}, paths[1:]
	case *expr != "":
		if rule, err = kata.ParseRule(*expr); err != nil {
			return false, err
		}
	}
	if rule.From != "" {
		if a.one, err = a.compile([]kata.Rule{rule}); err != nil {
			return false, err
		}
	}
	if len(paths) == 0 {
		return false, errors.New("ファイルがない。標準入力なら - を渡す")
	}
	files, err := expand(paths)
	if err != nil {
		return false, err
	}

	report := a.out
	results := []result{}
	fixed := 0
	for _, file := range files {
		source, err := a.read(file)
		if err != nil {
			return false, err
		}
		dir, markdown := ".", true
		if file != "-" {
			dir, markdown = filepath.Dir(file), filepath.Ext(file) != ".txt"
		}
		e, err := a.engineFor(dir)
		if err != nil {
			return false, err
		}
		found, err := e.Check(source, markdown)
		if err != nil {
			return false, fmt.Errorf("%s: %w", file, err)
		}
		if command == "fix" {
			before := source
			// A rewrite can match another rule. The limit stops rules that undo each other.
			for range 10 {
				after, n := engine.Apply(source, found)
				if n == 0 {
					break
				}
				source = after
				fixed += n
				if found, err = e.Check(source, markdown); err != nil {
					return false, fmt.Errorf("%s: %w", file, err)
				}
			}
			if file == "-" {
				report = a.err
				if _, err := io.WriteString(a.out, source); err != nil {
					return false, err
				}
			} else if source != before {
				if err := write(file, source); err != nil {
					return false, err
				}
			}
		}
		for _, f := range found {
			line, column := engine.Position(source, f.Start)
			results = append(results, result{file, line, column, f.Action, f.Text, f.Suggestions, f.Rule.Ask, f.Note, f.Rule.Topic, f.Rule.Why})
		}
	}
	if *asJSON {
		enc := json.NewEncoder(report)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(results); err != nil {
			return false, err
		}
	} else {
		for _, r := range results {
			fmt.Fprintln(report, r)
		}
		if command == "fix" {
			fmt.Fprintf(a.err, "%d か所を直した。残りは %d か所\n", fixed, len(results))
		}
	}
	return (len(results) > 0) != (command == "find"), nil
}

func (r result) String() string {
	s := fmt.Sprintf("%s:%d:%d: %s: ", r.File, r.Line, r.Column, r.Action)
	text := strings.ReplaceAll(r.Text, "\n", "")
	switch {
	case r.Ask != "":
		s += fmt.Sprintf("「%s」: %s", text, r.Ask)
	case len(r.Suggestions) > 0:
		s += fmt.Sprintf("「%s」→「%s」", text, strings.Join(r.Suggestions, "」か「"))
	default:
		s += text
	}
	if r.Note != "" {
		s += "。" + r.Note
	}
	if r.Topic != "" {
		s += " [" + r.Topic + "]"
	}
	return s
}

func (a *app) read(file string) (string, error) {
	var b []byte
	var err error
	if file == "-" {
		b, err = io.ReadAll(a.in)
	} else {
		b, err = os.ReadFile(file)
	}
	if err == nil && !utf8.Valid(b) {
		err = fmt.Errorf("%s: 文字コードが UTF-8 ではない", file)
	}
	return string(b), err
}

func write(file, text string) error {
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	return os.WriteFile(file, []byte(text), info.Mode().Perm())
}

func expand(paths []string) (files []string, err error) {
	for _, path := range paths {
		if path == "-" {
			files = append(files, path)
			continue
		}
		err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p != path && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if ext := filepath.Ext(p); p == path || ext == ".md" || ext == ".txt" {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}
