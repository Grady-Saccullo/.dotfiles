package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// file is a mutant's file as go knows it.
type file struct {
	path    string // go ignores an overlay for any other spelling, such as one with a symlink resolved
	pkg     string // relative to the directory the tests run in
	problem string // why it cannot be changed, if it cannot
}

// locate asks go for each file's path, in one call because each costs a process.
func locate(ctx context.Context, dir string, o options) ([]file, error) {
	files := make([]file, len(o.mutants))
	reals := make([]string, len(o.mutants))
	base, err := realPath(dir)
	if err != nil {
		return nil, err
	}
	for i, m := range o.mutants {
		path := m.file
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		if reals[i], err = realPath(filepath.Dir(path)); err != nil {
			files[i].problem = "no such directory"
			continue
		}
		rel, err := filepath.Rel(base, reals[i])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.file, err)
		}
		files[i].pkg = "./" + filepath.ToSlash(rel)
	}
	asked := packages(files)
	if len(asked) == 0 {
		return files, nil
	}

	args := slices.Concat([]string{"list", "-e", "-json=Dir,IgnoredGoFiles"}, buildTags(o.testArgs), asked)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	listed, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = errors.New(strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("go list: %w", err)
	}
	type listing struct {
		Dir            string
		IgnoredGoFiles []string
	}
	known := map[string]listing{}
	for d := json.NewDecoder(bytes.NewReader(listed)); ; {
		var l listing
		if err := d.Decode(&l); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		if real, err := realPath(l.Dir); err == nil && l.Dir != "" {
			known[real] = l
		}
	}
	for i, m := range o.mutants {
		l, ok := known[reals[i]]
		name := filepath.Base(m.file)
		switch {
		case files[i].problem != "":
		case !ok:
			files[i].problem = "go finds no package there"
		case slices.Contains(l.IgnoredGoFiles, name):
			files[i].problem = "its build constraints leave it out here"
		default:
			files[i].path = filepath.Join(l.Dir, name)
		}
	}
	return files, nil
}

func realPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func packages(files []file) []string {
	var out []string
	for _, f := range files {
		if f.pkg != "" && !slices.Contains(out, f.pkg) {
			out = append(out, f.pkg)
		}
	}
	return out
}

func buildTags(testArgs []string) []string {
	for i, a := range testArgs {
		name, _, joined := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name != "tags" || !strings.HasPrefix(a, "-") {
			continue
		}
		if joined {
			return []string{a}
		}
		return testArgs[i:min(i+2, len(testArgs))]
	}
	return nil
}

// outcome is what one go test run showed.
type outcome struct {
	passed, ran, buildFailed bool
	failed                   []string
	output                   string
}

// reason names the first test that failed, else the end of what go printed.
func (o outcome) reason() string {
	switch len(o.failed) {
	case 0:
		lines := strings.Split(strings.TrimSpace(o.output), "\n")
		return strings.Join(lines[max(0, len(lines)-6):], "\n")
	case 1:
		return o.failed[0]
	default:
		return fmt.Sprintf("%s and %d more", o.failed[0], len(o.failed)-1)
	}
}

// goTest leaves vet out: it costs time, and what it reports is not a test failing.
func goTest(ctx context.Context, dir string, args []string) outcome {
	cmd := exec.CommandContext(ctx, "go", append([]string{"test", "-json", "-vet=off", "-failfast"}, args...)...)
	cmd.Dir = dir
	// Its own process group, so that stopping go stops the test binaries it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 5 * time.Second
	printed, err := cmd.CombinedOutput()

	o := outcome{passed: err == nil}
	var text strings.Builder
	for line := range bytes.Lines(printed) {
		var e struct{ Action, Test, Output, FailedBuild string }
		if json.Unmarshal(line, &e) != nil {
			text.Write(line)
			continue
		}
		text.WriteString(e.Output)
		o.buildFailed = o.buildFailed || e.FailedBuild != "" || e.Action == "build-fail"
		switch {
		case e.Action == "run":
			o.ran = true
		case e.Action == "fail" && e.Test != "":
			o.failed = append(o.failed, e.Test)
		}
	}
	o.output = text.String()
	o.buildFailed = o.buildFailed || strings.Contains(o.output, "[setup failed]")
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		o.output += err.Error()
	}
	return o
}
