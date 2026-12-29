package cli

import (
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
)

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

	results, fixed := []result{}, 0
	for _, file := range files {
		found, n, err := a.scanFile(file, command == "fix")
		if err != nil {
			return false, fmt.Errorf("%s: %w", file, err)
		}
		results, fixed = append(results, found...), fixed+n
	}
	report := a.out
	if command == "fix" && slices.Contains(files, "-") {
		report = a.err // the fixed text takes stdout
	}
	if err := print(report, results, *asJSON); err != nil {
		return false, err
	}
	if command == "fix" && !*asJSON {
		fmt.Fprintf(a.err, "%d か所を直した。残りは %d か所\n", fixed, len(results))
	}
	return (len(results) > 0) != (command == "find"), nil
}

// scanFile returns what is left to report and the number of places it fixed.
func (a *app) scanFile(file string, fix bool) (results []result, fixed int, err error) {
	source, err := a.read(file)
	if err != nil {
		return nil, 0, err
	}
	dir, markdown := ".", true
	if file != "-" {
		dir, markdown = filepath.Dir(file), filepath.Ext(file) != ".txt"
	}
	e, err := a.engineFor(dir)
	if err != nil {
		return nil, 0, err
	}
	found, err := e.Check(source, markdown)
	if err != nil {
		return nil, 0, err
	}
	if fix {
		// A rewrite can match another rule. The limit stops rules that undo each other.
		for range 10 {
			after, n := engine.Apply(source, found)
			if n == 0 {
				break
			}
			source, fixed = after, fixed+n
			if found, err = e.Check(source, markdown); err != nil {
				return nil, 0, err
			}
		}
		if fixed > 0 || file == "-" {
			if err := a.write(file, source); err != nil {
				return nil, 0, err
			}
		}
	}
	for _, f := range found {
		line, column := engine.Position(source, f.Start)
		results = append(results, result{file, line, column, f.Action, f.Text, f.Suggestions, f.Rule.Ask, f.Note, f.Rule.Topic, f.Rule.Why})
	}
	return results, fixed, nil
}

func print(w io.Writer, results []result, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(results)
	}
	for _, r := range results {
		fmt.Fprintln(w, r)
	}
	return nil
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
		err = errors.New("文字コードが UTF-8 ではない")
	}
	return string(b), err
}

func (a *app) write(file, text string) error {
	if file == "-" {
		_, err := io.WriteString(a.out, text)
		return err
	}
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
