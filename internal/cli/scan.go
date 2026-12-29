package cli

import (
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
	"github.com/kiki-ki/katanuki/internal/rule"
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

func (a *app) scan(command string, args []string) (bool, error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	expr := flags.String("e", "", "")
	asJSON := flags.Bool("json", false, "")
	changed := flags.Bool("changed", false, "")
	paths, err := parseFlags(flags, args)
	if err != nil {
		return false, fmt.Errorf("オプションを読み取れない: %w", err)
	}
	var only *rule.Rule
	switch {
	case command == "find" && *expr != "":
		return false, errors.New("find では -e を使えない")
	case command == "find":
		if len(paths) == 0 {
			return false, errors.New("探す語がない")
		}
		only, paths = &rule.Rule{Match: paths[:1]}, paths[1:]
	case *expr != "":
		r, err := rule.ParseInline(*expr)
		if err != nil {
			return false, fmt.Errorf("-e: %w", err)
		}
		only = &r
	}
	if only != nil {
		if a.one, err = a.compile([]rule.Rule{*only}); err != nil {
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
		found, n, err := a.scanFile(file, command == "fix", *changed)
		if err != nil {
			return false, err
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
	if command == "fix" {
		fmt.Fprintf(a.err, "%d か所を直した。残りは %d か所\n", fixed, len(results))
	}
	for _, next := range nextSteps {
		if slices.ContainsFunc(results, func(r result) bool { return r.Action == next.action }) {
			fmt.Fprintf(a.err, "%s: %s\n", next.action, next.step)
		}
	}
	return (len(results) > 0) != (command == "find"), nil
}

// scanFile returns what is left to report and the number of places it fixed.
func (a *app) scanFile(file string, fix, changed bool) (results []result, fixed int, err error) {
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
	lines := everyLine
	if changed {
		if lines, err = changedLines(file); err != nil {
			return nil, 0, err
		}
	}
	// A safe rewrite never adds or removes a line, so lines stays valid after one.
	check := func() ([]engine.Finding, error) {
		found, err := e.Check(source, markdown)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		return slices.DeleteFunc(found, func(f engine.Finding) bool {
			first, _ := engine.Position(source, f.Start)
			last, _ := engine.Position(source, f.End)
			return !lines.overlap(first, last)
		}), nil
	}
	found, err := check()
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
			if found, err = check(); err != nil {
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
		results = append(results, result{file, line, column, f.Action, f.Text, f.Suggestions, f.Rule.Ask, f.Note, f.Rule.ID})
	}
	return results, fixed, nil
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
