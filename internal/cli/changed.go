package cli

import (
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ranges are the first and last lines of each change.
type ranges [][2]int

var everyLine = ranges{{1, math.MaxInt}}

func (r ranges) overlap(first, last int) bool {
	for _, x := range r {
		if first <= x[1] && last >= x[0] {
			return true
		}
	}
	return false
}

var hunk = regexp.MustCompile(`(?m)^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)

// changedLines asks git which lines of file differ from the last commit.
// Every line of a file that git does not track is new.
func changedLines(file string) (ranges, error) {
	if file == "-" {
		return nil, errors.New("--changed は、標準入力には使えない")
	}
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", filepath.Dir(file)}, args...)...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("git: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return string(out), err
	}
	path := "./" + filepath.Base(file)
	tracked, err := git("ls-files", "--", path)
	if err != nil {
		return nil, err
	}
	if tracked == "" {
		return everyLine, nil
	}
	diff, err := git("diff", "--unified=0", "--no-color", "--no-ext-diff", "HEAD", "--", path)
	if err != nil {
		return nil, err
	}
	var r ranges
	for _, m := range hunk.FindAllStringSubmatch(diff, -1) {
		first, _ := strconv.Atoi(m[1])
		count := 1
		if m[2] != "" {
			count, _ = strconv.Atoi(m[2])
		}
		if count > 0 {
			r = append(r, [2]int{first, first + count - 1})
		}
	}
	return r, nil
}
