package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// bench holds what trying the changes takes.
type bench struct {
	dir, kept, tmp string
	goflags        string
	goenv          string // what else of go's settings decides what the tests do
	args           testArgs
	edits          []edit
	patterns       []string // the packages whose tests run, as go test is given them
	tests          []testPackage
	base           baseline
	recordings     []*recording
	least          time.Duration                 // see command.patience
	embedded       []string                      // files that are part of a package as data
	mu             sync.Mutex                    // for what is learned while the changes are tried
	slow           map[string]map[string]float64 // by package, tests that took this long since
}

func newBench(ctx context.Context, c command, tmp string, a testArgs, changes []change) (*bench, error) {
	b := &bench{dir: c.dir, kept: c.kept, tmp: tmp, args: a, least: c.patience, slow: map[string]map[string]float64{}, edits: make([]edit, len(changes)), patterns: a.packages}
	base, err := realPath(c.dir)
	if err != nil {
		return nil, err
	}
	folders := make([]string, len(changes)) // the real folder of each file's package
	var asked []string
	for i, change := range changes {
		e := &b.edits[i]
		e.change = change
		path := change.file
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		source, err := os.ReadFile(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			e.problem = "no such file"
		case err != nil:
			e.problem = err.Error()
		default:
			e.locate(string(source))
		}
		if e.problem != "" {
			continue
		}
		folder := resolved(filepath.Dir(path))
		e.real = filepath.Join(folder, filepath.Base(path))
		folders[i] = packageFolder(folder, base)
		rel, err := filepath.Rel(base, folders[i])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", change.file, err)
		}
		if pattern := "./" + filepath.ToSlash(rel); !slices.Contains(asked, pattern) {
			asked = append(asked, pattern)
		}
	}
	if len(asked) == 0 {
		b.patterns = nil
		return b, nil
	}
	if len(b.patterns) == 0 {
		b.patterns = asked
	}

	var build []string
	for _, f := range a.flags {
		if slices.Contains([]string{"tags", "race", "mod", "modfile"}, f.name) {
			build = append(build, f.tokens...)
		}
	}
	packages, err := list(ctx, c.dir, build, slices.Concat(asked, b.patterns))
	if err != nil {
		return nil, err
	}
	goenv, err := output(ctx, c.dir, "env", "GOFLAGS", "GOVERSION", "GOOS", "GOARCH", "CGO_ENABLED", "GOEXPERIMENT")
	if err != nil {
		return nil, err
	}
	b.goenv = string(goenv)
	b.goflags, _, _ = strings.Cut(b.goenv, "\n")
	known, listed, code := map[string]goPackage{}, map[string]goPackage{}, hashes{map[string]string{}}
	for _, p := range packages {
		p.ImportPath, _, _ = strings.Cut(p.ImportPath, " ")
		if _, ok := listed[p.ImportPath]; !ok || p.ForTest == "" {
			listed[p.ImportPath] = p
		}
	}
	for _, p := range packages {
		if p.Dir == "" || p.ForTest != "" || strings.HasSuffix(p.ImportPath, ".test") {
			continue
		}
		known[resolved(p.Dir)] = p
		for _, name := range slices.Concat(p.EmbedFiles, p.TestEmbedFiles, p.XTestEmbedFiles) {
			b.embedded = append(b.embedded, filepath.Join(p.Dir, name))
		}
		if slices.ContainsFunc(p.Match, func(m string) bool {
			return slices.ContainsFunc(b.patterns, func(asked string) bool { return filepath.Clean(asked) == filepath.Clean(m) })
		}) {
			t, err := b.testPackage(p, listed, &code)
			if err != nil {
				return nil, err
			}
			b.tests = append(b.tests, t)
		}
	}
	for i := range b.edits {
		e := &b.edits[i]
		if e.problem != "" {
			continue
		}
		p, ok := known[folders[i]]
		rel, err := filepath.Rel(folders[i], e.real)
		switch {
		case !ok || err != nil:
			e.problem = "go finds no package there"
		case slices.Contains(p.IgnoredGoFiles, rel):
			e.problem = "its build constraints leave it out here"
		default:
			e.path = filepath.Join(p.Dir, rel)
			b.recordingFor(e, p, rel)
		}
	}
	if len(b.recordings) == 0 {
		b.recordings = []*recording{newRecording(goPackage{}, 0)}
	}
	if !slices.ContainsFunc(b.edits, func(e edit) bool { return e.problem == "" }) {
		b.patterns = nil
	}
	return b, nil
}

func newRecording(p goPackage, first int) *recording {
	return &recording{pkg: p, first: first, reached: map[string]*testsReach{}, keys: map[string]string{}}
}

// recordingFor sets what will tell which tests reach the change, if anything can.
func (b *bench) recordingFor(e *edit, p goPackage, name string) {
	if !slices.Contains(p.GoFiles, name) || slices.Contains(b.embedded, e.path) {
		return
	}
	var r *recording
	if i := slices.IndexFunc(b.recordings, func(r *recording) bool { return r.pkg.ImportPath == p.ImportPath }); i >= 0 {
		r = b.recordings[i]
	} else {
		first := 0
		if len(b.recordings) > 0 {
			last := b.recordings[len(b.recordings)-1]
			first = last.first + last.points
		}
		r = newRecording(p, first)
		for _, file := range p.GoFiles {
			path := filepath.Join(p.Dir, file)
			source, err := os.ReadFile(path)
			if err != nil {
				return
			}
			f := recordedFile{path: path, source: string(source), blocks: blocksOf(path, string(source)), first: r.points}
			f.points = pointsOf(f.blocks)
			r.points += len(f.points)
			r.files = append(r.files, f)
		}
		b.recordings = append(b.recordings, r)
	}
	f := r.files[slices.Index(p.GoFiles, name)]
	if at, ok := e.point(f.blocks); ok {
		e.recording, e.at = r, f.first+slices.Index(f.points, at)
	}
}

// packageFolder finds the package that a file which is not Go belongs to, such as an embedded one.
func packageFolder(folder, base string) string {
	for at := folder; ; at = filepath.Dir(at) {
		if found, _ := filepath.Glob(filepath.Join(at, "*.go")); len(found) > 0 {
			return at
		}
		if at == base || at == filepath.Dir(at) {
			return folder
		}
	}
}

// plan says which tests try a change.
type plan struct {
	some    map[string][]string // package to the tests that reach the change
	whole   []string            // packages of which every test has to try it
	blind   []string            // tests that try it since what they reach is not known
	failing []string            // tests that reach it but fail without it
}

func (b *bench) plan(i int) plan {
	p := plan{some: map[string][]string{}}
	e := &b.edits[i]
	b.mu.Lock()
	defer b.mu.Unlock()
	for name, ran := range b.base.packages {
		if b.base.broken[name] != "" {
			continue
		}
		tests, blind, every := []string(nil), []string(nil), true
		if b.base.recorded && e.recording != nil {
			tests, blind, every = e.recording.reached[name].tryers(e.at)
		}
		if every {
			tests = ran.topLevel()
		}
		var sound []string
		for _, test := range tests {
			if ran.tests[test] == nil {
				continue // -run leaves it out this time
			}
			if slices.Contains(b.base.failing[name], test) {
				p.failing = append(p.failing, test)
				continue
			}
			sound = append(sound, test)
			if slices.Contains(blind, test) {
				p.blind = append(p.blind, test)
			}
		}
		switch {
		case len(sound) == 0:
		case !every:
			p.some[name] = sound
		default:
			p.whole = append(p.whole, name)
		}
	}
	slices.Sort(p.whole)
	slices.Sort(p.failing)
	return p
}

// says tells which tests the change got past.
func (p plan) says(base baseline) string {
	var parts []string
	if len(p.whole) > 0 {
		n := 0
		for _, name := range p.whole {
			n += len(base.packages[name].topLevel()) - len(base.failing[name])
		}
		parts = append(parts, fmt.Sprintf("tried by every test (%d)", n))
	} else if len(p.some) > 0 {
		var names []string
		for _, name := range slices.Sorted(maps.Keys(p.some)) {
			names = append(names, p.some[name]...)
		}
		names = slices.DeleteFunc(names, func(test string) bool { return slices.Contains(p.blind, test) })
		if len(names) > 0 {
			parts = append(parts, "reached by "+naming(names))
		}
		if len(p.blind) > 0 {
			parts = append(parts, "tried by "+naming(p.blind)+", as recording what they reach fails")
		}
	}
	switch len(p.failing) {
	case 0:
	case 1:
		parts = append(parts, p.failing[0]+" reaches it but fails without the change")
	default:
		parts = append(parts, naming(p.failing)+" reach it but fail without the change")
	}
	if parts == nil {
		return "no test reaches it"
	}
	return strings.Join(parts, "; ")
}

func (b *bench) try(ctx context.Context, i int) result {
	e := &b.edits[i]
	got := result{verdict: noVerdict, where: e.where(), detail: e.problem}
	if e.problem != "" {
		return got
	}
	if ctx.Err() != nil {
		got.detail = "stopped"
		return got
	}
	p := b.plan(i)
	says := p.says(b.base)
	if len(p.some) > 0 {
		o := b.settled(ctx, func() outcome {
			return b.withChange(ctx, i, call{dir: b.dir, run: only(p.some), packages: slices.Sorted(maps.Keys(p.some)), limit: b.limit()})
		})
		if v, detail, ok := judge(ctx, o); ok {
			if v != caught || b.passApart(ctx, o) {
				return result{v, got.where, detail}
			}
			p.whole = slices.Sorted(maps.Keys(b.base.packages))
		}
	}
	if len(p.whole) > 0 {
		o := b.settled(ctx, func() outcome {
			return b.withChange(ctx, i, call{dir: b.dir, packages: p.whole, limit: b.limit()})
		})
		if v, detail, ok := judge(ctx, o); ok {
			return result{v, got.where, detail}
		}
	}
	readers := b.readers(e)
	if len(readers) > 0 {
		o, err := b.inCopy(ctx, i, readers)
		if err != nil {
			got.detail = "its tests read the file, and changing it in a copy of the tree fails: " + err.Error()
			return got
		}
		if v, detail, ok := judge(ctx, o); ok {
			return result{v, got.where, detail}
		}
		says = "read from disk by the tests of " + naming(readers)
	}

	ran := 0
	for _, p := range b.base.packages {
		ran += len(p.order)
	}
	switch {
	case ctx.Err() != nil:
		got.detail = "stopped"
	case len(b.base.broken) > 0:
		name := slices.Min(slices.Collect(maps.Keys(b.base.broken)))
		got.detail = name + " fails without the change: " + b.base.broken[name]
	case ran == 0:
		got.detail = "no test ran"
	case len(p.some)+len(p.whole)+len(readers) == 0 && len(p.failing) > 0:
		got.detail = says
	default:
		got.verdict, got.detail = survived, says
	}
	return got
}

// judge reads a verdict from a run with the change. There is none yet if every test passed.
func judge(ctx context.Context, o outcome) (verdict, string, bool) {
	switch {
	case ctx.Err() != nil:
		return noVerdict, "stopped", true
	case o.passed:
		return "", "", false
	case o.buildFailed:
		return noVerdict, "does not build: " + strings.TrimSpace(o.build), true
	}
	for _, name := range slices.Sorted(maps.Keys(o.packages)) {
		if p := o.packages[name]; p.state == "fail" {
			return caught, "by " + p.reason(), true
		}
	}
	return noVerdict, lastLines(o.other), true
}

const leastPatience = 10 * time.Second

// patience gives a test well over the time it takes without a change, since one can make it hang.
func (b *bench) patience(pkg, test string) time.Duration {
	test, _, _ = strings.Cut(test, "/")
	b.mu.Lock()
	took := b.slow[pkg][test]
	b.mu.Unlock()
	if p := b.base.packages[pkg]; p != nil {
		took = max(took, p.longest(test))
	}
	return b.least + time.Duration(5*took*float64(time.Second))
}

// limit is for a hang outside any test, so it comes after the patience with each of them.
func (b *bench) limit() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	longest := 0.0
	for name, p := range b.base.packages {
		longest = max(longest, p.elapsed)
		for _, took := range b.slow[name] {
			longest = max(longest, took)
		}
	}
	return (2*b.least + time.Duration(5*longest*float64(time.Second))).Round(time.Second)
}

// settled runs tests again when one that looked stuck is as slow by now without the change,
// as when the computer got busy. The patience with it has grown by then.
func (b *bench) settled(ctx context.Context, run func() outcome) outcome {
	for {
		if o := run(); !b.slower(ctx, o) {
			return o
		}
	}
}

func (b *bench) slower(ctx context.Context, o outcome) bool {
	some := map[string][]string{}
	for name, p := range o.packages {
		for _, test := range p.hung {
			if test, _, _ = strings.Cut(test, "/"); !slices.Contains(some[name], test) {
				some[name] = append(some[name], test)
			}
		}
	}
	if len(some) == 0 {
		return false
	}
	now := goTest(ctx, b.args, call{dir: b.dir, goflags: b.goflags, keepGoing: true, run: only(some), packages: slices.Sorted(maps.Keys(some)), limit: b.limit()})
	slower := true
	for name, tests := range some {
		for _, test := range tests {
			took := 0.0
			if p := now.packages[name]; p != nil {
				took = p.longest(test)
			}
			b.mu.Lock()
			if b.slow[name] == nil {
				b.slow[name] = map[string]float64{}
			}
			b.slow[name][test] = max(b.slow[name][test], took)
			b.mu.Unlock()
			slower = slower && 3*took > o.packages[name].after.Seconds()
		}
	}
	return slower
}

// withChange runs tests with the change in place, and again while it only leaves something unused.
func (b *bench) withChange(ctx context.Context, i int, c call) outcome {
	e := &b.edits[i]
	c.goflags, c.keepGoing, c.patience = b.goflags, len(b.base.failing) > 0, b.patience
	for {
		folder := filepath.Join(b.tmp, fmt.Sprintf("%d-%d", i, e.attempts))
		e.attempts++
		overlay, err := writeOverlay(folder, map[string]string{e.path: e.changed})
		if err != nil {
			return outcome{other: err.Error()}
		}
		c.overlay = overlay
		o := goTest(ctx, b.args, c)
		var errs []buildError
		o.build, errs = inFile(o.build, filepath.Join(filepath.Base(b.tmp), filepath.Base(folder), filepath.Base(e.path)), e.file)
		if o.buildFailed && e.attempts < 10 && e.useUnused(errs) {
			continue
		}
		o.forgive(b.base.failing)
		return o
	}
}

// inFile gives the compiler's words about the file it was handed as words about the file changed.
func inFile(build, handed, file string) (string, []buildError) {
	at := regexp.MustCompile(`^\S*` + regexp.QuoteMeta(handed) + `:(\d+):(\d+): (.*)$`)
	var lines []string
	var errs []buildError
	for line := range strings.Lines(build) {
		line = strings.TrimRight(line, "\n")
		if m := at.FindStringSubmatch(line); m != nil {
			row, _ := strconv.Atoi(m[1])
			column, _ := strconv.Atoi(m[2])
			line = fmt.Sprintf("%s:%d:%d: %s", file, row, column, m[3])
			if !slices.Contains(lines, line) {
				errs = append(errs, buildError{row, column, m[3]})
			}
		}
		if !strings.HasPrefix(line, "# ") && !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), errs
}

// forgive takes the tests that fail without a change out of a run.
func (o *outcome) forgive(failing map[string][]string) {
	forgiven := false
	for name, p := range o.packages {
		for _, test := range failing[name] {
			if t := p.tests[test]; t == nil || t.state != "fail" {
				continue
			}
			forgiven = true
			its := func(other string) bool { return other == test || strings.HasPrefix(other, test+"/") }
			p.order = slices.DeleteFunc(p.order, its)
			maps.DeleteFunc(p.tests, func(other string, _ *testRun) bool { return its(other) })
			if len(p.names("fail")) == 0 && !died.MatchString(p.output) {
				p.state = "pass"
			}
		}
	}
	if forgiven && !o.buildFailed {
		o.passed = !slices.ContainsFunc(slices.Collect(maps.Values(o.packages)), func(p *packageRun) bool { return p.state == "fail" })
	}
}

// passApart tells whether a test that failed with the change passes without it when, as then,
// the tests that do not reach the change are left out. If not, it needs those to run first.
func (b *bench) passApart(ctx context.Context, o outcome) bool {
	var pkg, test string
	least := math.Inf(1)
	for name, p := range o.packages {
		for _, failed := range p.topLevel() {
			if state := p.tests[failed].state; p.state != "fail" || state == "pass" || state == "skip" {
				continue
			}
			if b.apart(name, failed, false) {
				return true
			}
			if ran := b.base.packages[name]; ran != nil && ran.tests[failed] != nil && ran.tests[failed].elapsed < least {
				pkg, test, least = name, failed, ran.tests[failed].elapsed
			}
		}
	}
	if test == "" {
		return true
	}
	one := map[string][]string{pkg: {test}}
	alone := goTest(ctx, b.args, call{dir: b.dir, goflags: b.goflags, run: only(one), packages: []string{pkg}, limit: b.limit()})
	return alone.passed && b.apart(pkg, test, true)
}

// apart tells whether a test is known to pass on its own, or makes it known.
func (b *bench) apart(pkg, test string, learn bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, r := range b.recordings {
		if to := r.reached[pkg]; to != nil && to.Tests[test] != nil {
			to.Tests[test].Apart = to.Tests[test].Apart || learn
			learn = learn || to.Tests[test].Apart
		}
	}
	return learn
}

// readers gives the packages whose tests open the file themselves, which no overlay reaches.
func (b *bench) readers(e *edit) []string {
	return slices.DeleteFunc(slices.Clone(b.base.opened[e.real]), func(name string) bool {
		return b.base.packages[name] == nil || b.base.broken[name] != ""
	})
}

// inCopy runs tests in a copy of the tree that has the change written in it.
func (b *bench) inCopy(ctx context.Context, i int, packages []string) (outcome, error) {
	e := &b.edits[i]
	base, err := realPath(b.dir)
	if err != nil {
		return outcome{}, err
	}
	root := treeOf(filepath.Dir(e.real))
	dir, dirErr := filepath.Rel(root, base)
	file, fileErr := filepath.Rel(root, e.real)
	copied := filepath.Join(b.tmp, fmt.Sprintf("tree-%d", i))
	if err := errors.Join(dirErr, fileErr, copyTree(root, copied, file)); err != nil {
		return outcome{}, err
	}
	if err := replace(copied, file, e.changed); err != nil {
		return outcome{}, err
	}
	o := b.settled(ctx, func() outcome {
		return goTest(ctx, b.args, call{dir: filepath.Join(copied, dir), goflags: b.goflags, keepGoing: len(b.base.failing) > 0, packages: packages, limit: b.limit(), patience: b.patience})
	})
	o.forgive(b.base.failing)
	return o, nil
}

// treeOf finds the repository around a folder, else its module.
func treeOf(folder string) string {
	for _, mark := range []string{".git", "go.mod"} {
		for at := folder; at != filepath.Dir(at); at = filepath.Dir(at) {
			if _, err := os.Lstat(filepath.Join(at, mark)); err == nil {
				return at
			}
		}
	}
	return folder
}

// replace writes a file of the copy anew. A root follows no link out of it, to the real tree.
func replace(copied, file, content string) error {
	root, err := os.OpenRoot(copied)
	if err != nil {
		return fmt.Errorf("open the copy: %w", err)
	}
	defer root.Close()
	if err := root.Remove(file); err != nil {
		return fmt.Errorf("replace %s in the copy: %w", file, err)
	}
	if err := root.WriteFile(file, []byte(content), 0o600); err != nil {
		return fmt.Errorf("replace %s in the copy: %w", file, err)
	}
	return nil
}

// copyTree links files instead of copying them. A folder go never builds becomes a link to the
// real one, unless it holds the file that is to change.
func copyTree(from, to, changes string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		switch {
		case d.IsDir() && rel != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") &&
			!strings.HasPrefix(changes, rel+string(filepath.Separator)):
			if err := os.Symlink(path, target); err != nil {
				return err
			}
			return fs.SkipDir
		case d.IsDir():
			return os.Mkdir(target, 0o700)
		case d.Type()&fs.ModeSymlink != 0:
			aim, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(aim, target)
		case !d.Type().IsRegular():
			return nil
		}
		if os.Link(path, target) == nil {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, content, 0o600)
	})
}
