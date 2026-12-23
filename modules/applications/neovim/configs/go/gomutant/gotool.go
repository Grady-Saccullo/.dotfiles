package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// goPackage is what go list says of a package.
type goPackage struct {
	Dir, ImportPath, ForTest                    string
	Standard, Incomplete                        bool
	Match, Deps                                 []string
	GoFiles, IgnoredGoFiles, TestGoFiles        []string
	XTestGoFiles                                []string
	EmbedFiles, TestEmbedFiles, XTestEmbedFiles []string
	Module                                      *struct {
		Path, Dir, GoMod string
		Main             bool
		Version          string
		Replace          *struct{ Version string }
	}
}

// local tells whether the package's files can change under one version of its module.
func (p goPackage) local() bool {
	return !p.Standard && (p.Module == nil || p.Module.Main || p.Module.Version == "" || p.Module.Replace != nil && p.Module.Replace.Version == "")
}

// list gives the packages, what they and their tests are built from, and for each a "<path>.test".
func list(ctx context.Context, dir string, tags, patterns []string) ([]goPackage, error) {
	args := slices.Concat([]string{"list", "-e", "-test", "-deps", "-json=Dir,ImportPath,ForTest,Standard,Incomplete,Match,Deps,GoFiles,IgnoredGoFiles,TestGoFiles,XTestGoFiles,EmbedFiles,TestEmbedFiles,XTestEmbedFiles,Module"}, tags, patterns)
	printed, err := output(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	var all []goPackage
	for d := json.NewDecoder(bytes.NewReader(printed)); ; {
		var p goPackage
		if err := d.Decode(&p); errors.Is(err, io.EOF) {
			return all, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		all = append(all, p)
	}
}

func output(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	printed, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		err = errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil {
		return nil, fmt.Errorf("go %s: %w", args[0], err)
	}
	return printed, nil
}

func realPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

// call is one run of go test.
type call struct {
	dir       string
	goflags   string // which reach the go commands that tests run too, unlike arguments
	overlay   string
	run       string
	limit     time.Duration
	patience  func(pkg, test string) time.Duration // how long one test may run
	keepGoing bool
	exec      string
	packages  []string
}

// goTest leaves vet out: it costs time, and what it reports is not a test failing.
func goTest(ctx context.Context, a testArgs, c call) outcome {
	args := []string{"test", "-json", "-vet=off", "-count=1"}
	if !c.keepGoing {
		args = append(args, "-failfast")
	}
	if c.limit > 0 {
		args = append(args, "-timeout="+c.limit.String())
	}
	if c.exec != "" {
		args = append(args, "-exec="+c.exec)
	}
	if c.run == "" {
		args = append(args, a.tokens("")...)
	} else {
		args = append(append(args, a.tokens("run")...), "-run="+c.run)
	}
	running, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(running, "go", slices.Concat(args, c.packages, a.binary)...)
	cmd.Dir = c.dir
	flags := c.goflags
	if c.overlay != "" {
		flags += " -overlay=" + c.overlay
	}
	cmd.Env = append(cmd.Environ(), "GOFLAGS="+strings.TrimSpace(flags))
	// Its own process group, so that stopping go stops the test binaries it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 5 * time.Second
	w := newWatch()
	cmd.Stdout, cmd.Stderr = w, w
	if c.patience != nil && !a.has("timeout") {
		go w.guard(running, stop, c.patience)
	}
	err := cmd.Run()
	stop()
	w.mu.Lock()
	defer w.mu.Unlock()
	o := readOutcome(w.printed.Bytes(), err)
	for name, tests := range w.hung {
		o.passed = false
		if p := o.packages[name]; p != nil {
			p.state, p.hung, p.after = "fail", tests, w.after
		}
	}
	return o
}

// outcome is what one run of go test showed.
type outcome struct {
	passed, buildFailed bool
	packages            map[string]*packageRun
	build               string // what the compiler said
	other               string // what go said that is no event of a test
}

type packageRun struct {
	state   string // pass, fail or skip
	elapsed float64
	order   []string
	tests   map[string]*testRun
	output  string
	hung    []string // tests that were stopped for running past their time
	after   time.Duration
}

type testRun struct {
	state   string // empty while it runs
	elapsed float64
}

func readOutcome(printed []byte, err error) outcome {
	o := outcome{passed: err == nil, packages: map[string]*packageRun{}}
	outputs := map[string]*strings.Builder{}
	var build, other strings.Builder
	for line := range bytes.Lines(printed) {
		var e struct {
			Action, Package, Test, Output, FailedBuild string
			Elapsed                                    float64
		}
		if json.Unmarshal(line, &e) != nil {
			other.Write(line)
			continue
		}
		switch e.Action {
		case "build-output":
			build.WriteString(e.Output)
			continue
		case "build-fail":
			o.buildFailed = true
			continue
		}
		p := o.packages[e.Package]
		if p == nil {
			p = &packageRun{tests: map[string]*testRun{}}
			o.packages[e.Package], outputs[e.Package] = p, &strings.Builder{}
		}
		outputs[e.Package].WriteString(e.Output)
		o.buildFailed = o.buildFailed || e.FailedBuild != "" || strings.Contains(e.Output, "[setup failed]")
		ended := e.Action == "pass" || e.Action == "fail" || e.Action == "skip"
		switch {
		case e.Test == "" && ended:
			p.state, p.elapsed = e.Action, e.Elapsed
		case e.Test == "":
		case e.Action == "run":
			if p.tests[e.Test] == nil {
				p.order, p.tests[e.Test] = append(p.order, e.Test), &testRun{}
			}
			if t := p.tests[e.Test]; t.state != "fail" {
				t.state = "" // -count runs a test again
			}
		case ended && p.tests[e.Test] != nil:
			t := p.tests[e.Test]
			t.elapsed += e.Elapsed
			if t.state != "fail" {
				t.state = e.Action
			}
		}
	}
	for name, p := range o.packages {
		p.output = outputs[name].String()
	}
	o.build, o.other = build.String(), other.String()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		o.other += err.Error()
	}
	return o
}

// names gives the innermost tests in a state: a test is not named for what its subtest did.
func (p *packageRun) names(state string) []string {
	var out []string
	for _, name := range p.order {
		inner := func(other string) bool {
			return strings.HasPrefix(other, name+"/") && p.tests[other].state == state
		}
		if p.tests[name].state == state && !slices.ContainsFunc(p.order, inner) {
			out = append(out, name)
		}
	}
	return out
}

// topLevel counts the tests that ran, without their subtests.
func (p *packageRun) topLevel() []string {
	return slices.DeleteFunc(slices.Clone(p.order), func(name string) bool { return strings.Contains(name, "/") })
}

var (
	heading   = regexp.MustCompile(`(?m)^# .*\n`)
	refused   = regexp.MustCompile(`(?m)^flag provided but not defined: .*$`)
	died      = regexp.MustCompile(`(?m)^(panic|fatal error): .*$`)
	timedOut  = regexp.MustCompile(`(?m)^panic: test timed out after (\S+)$`)
	stillRuns = regexp.MustCompile(`(?m)^\t+(\S+) \(\S+\)$`)
)

// brokeOff tells whether the package ended before its tests did, or failed with none of them.
func (p *packageRun) brokeOff() bool {
	return p.state == "fail" && (len(p.names("fail")) == 0 || died.MatchString(p.output))
}

// longest gives the longest that a test or a subtest of it took.
func (p *packageRun) longest(test string) float64 {
	out := 0.0
	for name, t := range p.tests {
		if name == test || strings.HasPrefix(name, test+"/") {
			out = max(out, t.elapsed)
		}
	}
	return out
}

// reason says what made the package fail.
func (p *packageRun) reason() string {
	if len(p.hung) > 0 {
		return fmt.Sprintf("%s, still running after %s", naming(p.hung), p.after)
	}
	if m := timedOut.FindStringSubmatchIndex(p.output); m != nil {
		var names []string
		stack := strings.Index(p.output[m[1]:], "\n\ngoroutine ")
		if stack >= 0 {
			for _, n := range stillRuns.FindAllStringSubmatch(p.output[m[1]:m[1]+stack], -1) {
				names = append(names, n[1])
			}
		}
		if names == nil {
			names = []string{"the tests"}
		}
		return naming(names) + ", still running after " + p.output[m[2]:m[3]]
	}
	if failed := p.names("fail"); len(failed) > 0 {
		return naming(failed)
	}
	if line := refused.FindString(p.output); line != "" {
		return line
	}
	if line := died.FindString(p.output); line != "" {
		if running := p.names(""); len(running) > 0 {
			return naming(running) + ": " + line
		}
		return "a crash: " + line
	}
	return lastLines(p.output)
}

func naming(names []string) string {
	if len(names) > 3 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:2], ", "), len(names)-2)
	}
	return strings.Join(names, ", ")
}

func lastLines(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-6):], "\n")
}

const standInMark = "gomutant-runs-test"

func standsIn(args []string) bool { return len(args) > 3 && args[1] == standInMark }

// standIn is what go starts in place of a test binary of the unchanged code. It becomes that
// binary, which then logs the files it opens.
func standIn(args []string) int {
	folder, binary := args[2], args[3]
	dir, err := os.Getwd()
	if err == nil {
		pid := fmt.Sprint(os.Getpid())
		logTo := filepath.Join(folder, "opened-"+pid)
		env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, processEnv+"=") })
		if err = os.WriteFile(filepath.Join(folder, "dir-"+pid), []byte(dir), 0o600); err == nil {
			err = syscall.Exec(binary, slices.Concat([]string{binary, "-test.testlogfile=" + logTo}, args[4:]), append(env, processEnv+"="+pid+":"+dir))
		}
	}
	_, _ = fmt.Fprintf(os.Stderr, "gomutant: %v\n", err)
	return 2
}
