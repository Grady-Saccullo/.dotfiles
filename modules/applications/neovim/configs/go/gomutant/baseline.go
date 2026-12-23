package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const processEnv = "GOMUTANT_TEST"

//go:embed recorder/recorder.go
var recorderSource string

// baseline is what the tests do without any change.
type baseline struct {
	packages map[string]*packageRun
	recorded bool
	failing  map[string][]string // package to its tests that fail
	broken   map[string]string   // package to why the rest of its tests have no result
	opened   map[string][]string // real path of a file to the packages whose tests open it
}

// unchanged runs the tests of which it is not known yet what they reach.
func (b *bench) unchanged(ctx context.Context) error {
	b.base = baseline{packages: map[string]*packageRun{}, recorded: true, failing: map[string][]string{}, broken: map[string]string{}, opened: map[string][]string{}}
	b.recall()
	c, asked, missing := b.missing()
	if len(c.packages) > 0 {
		if err := b.record(ctx, c, missing); err != nil {
			return err
		}
	}
	b.addKnown(asked)
	return nil
}

// missing gives the run that is still needed, and by package the tests that the arguments ask
// for and those of them that it is for.
func (b *bench) missing() (c call, asked, missing map[string][]string) {
	c = call{dir: b.dir, goflags: b.goflags, keepGoing: true}
	asked, missing = map[string][]string{}, map[string][]string{}
	pattern := b.args.value("run")
	match, err := regexp.Compile(pattern)
	if err != nil || strings.Contains(pattern, "/") || b.args.has("skip") || b.args.has("exec") ||
		slices.ContainsFunc(b.tests, func(t testPackage) bool { return !t.keeps }) || len(b.tests) == 0 {
		// Which tests these run is go's to say, so nothing known stands in for them.
		c.packages = b.patterns
		for _, r := range b.recordings {
			clear(r.reached)
			clear(r.keys)
		}
		return c, asked, missing
	}
	known := false
	for _, t := range b.tests {
		for name := range t.bodies {
			if !match.MatchString(name) {
				continue
			}
			asked[t.ImportPath] = append(asked[t.ImportPath], name)
			if slices.ContainsFunc(b.recordings, func(r *recording) bool {
				got := r.reached[t.ImportPath]
				return got == nil || got.Tests[name] == nil
			}) {
				missing[t.ImportPath] = append(missing[t.ImportPath], name)
			} else {
				known = true
			}
		}
	}
	c.packages = slices.Sorted(maps.Keys(missing))
	if known && len(missing) > 0 {
		c.run = only(missing)
	}
	return c, asked, missing
}

// record runs unchanged tests, each of which says what it reaches.
func (b *bench) record(ctx context.Context, c call, missing map[string][]string) error {
	folder := filepath.Join(b.tmp, "unchanged")
	reached := filepath.Join(folder, "reached")
	var err error
	if c.overlay, b.base.recorded, err = b.recorders(folder, reached); err != nil {
		return err
	}
	if self, err := os.Executable(); err == nil && !b.args.has("exec") {
		c.exec = fmt.Sprintf("'%s' %s '%s'", self, standInMark, folder)
	}
	got := goTest(ctx, b.args, c)
	broken := got.troubled()
	if b.base.recorded && len(broken) > 0 && ctx.Err() == nil {
		c.overlay = ""
		plain := goTest(ctx, b.args, c)
		anyway := plain.troubled()
		for name := range broken {
			if anyway[name] == "" {
				got, b.base.recorded, broken = plain, false, anyway
				break
			}
			broken[name] = anyway[name] // which speaks of the files as they are
		}
	}
	if len(got.packages) == 0 {
		return errors.New("go test: " + strings.TrimSpace(got.build+got.other))
	}
	b.base.packages, b.base.broken = got.packages, broken
	for name, p := range got.packages {
		for _, test := range p.topLevel() {
			if p.tests[test].state != "pass" && p.tests[test].state != "skip" {
				b.base.failing[name] = append(b.base.failing[name], test)
			}
		}
	}
	b.addRuns(func(pkg, test string) bool { return slices.Contains(missing[pkg], test) })
	if err := errors.Join(b.readReached(reached), b.readOpened(folder)); err != nil {
		return err
	}
	if b.base.recorded && len(b.base.failing) > 0 && ctx.Err() == nil {
		b.absolve(ctx)
	}
	return nil
}

// addRuns makes room for what the tests that ran reach. A test go was to run and says nothing
// of, such as an example with no output, reaches nothing.
func (b *bench) addRuns(asked func(pkg, test string) bool) {
	for _, t := range b.tests {
		p := b.base.packages[t.ImportPath]
		if p == nil {
			continue
		}
		for _, r := range b.recordings {
			to := r.reached[t.ImportPath]
			if to == nil {
				to = &testsReach{Helpers: t.helpers, Opened: map[string]string{}, Tests: map[string]*testReach{}}
				r.reached[t.ImportPath] = to
			}
			to.Elapsed = max(to.Elapsed, p.elapsed)
			for test, body := range t.bodies {
				if ran := p.tests[test]; ran != nil {
					to.Tests[test] = &testReach{Body: body, Ran: true, Elapsed: p.longest(test), failed: slices.Contains(b.base.failing[t.ImportPath], test)}
				} else if asked(t.ImportPath, test) {
					to.Tests[test] = &testReach{Body: body}
				}
			}
		}
	}
}

// addKnown adds the tests that did not have to run again.
func (b *bench) addKnown(asked map[string][]string) {
	for name, tests := range asked {
		reach := b.recordings[0].reached[name]
		if reach == nil {
			continue
		}
		p := b.base.packages[name]
		if p == nil {
			p = &packageRun{state: "pass", tests: map[string]*testRun{}}
			b.base.packages[name] = p
		}
		p.elapsed = max(p.elapsed, reach.Elapsed)
		slices.Sort(tests)
		for _, test := range tests {
			if t := reach.Tests[test]; t != nil && t.Ran && p.tests[test] == nil {
				p.order = append(p.order, test)
				p.tests[test] = &testRun{state: "pass", elapsed: t.Elapsed}
			}
		}
	}
	for _, t := range b.tests {
		if reach := b.recordings[0].reached[t.ImportPath]; reach != nil {
			for file := range reach.Opened {
				b.base.open(filepath.Join(t.root, file), t.ImportPath)
			}
		}
	}
}

func (base *baseline) open(path, by string) {
	if real := resolved(path); !slices.Contains(base.opened[real], by) {
		base.opened[real] = append(base.opened[real], by)
	}
}

// absolve finds the tests that only the recording makes fail, and has them try every change.
func (b *bench) absolve(ctx context.Context) {
	plain := goTest(ctx, b.args, call{dir: b.dir, goflags: b.goflags, keepGoing: true, run: only(b.base.failing), packages: slices.Sorted(maps.Keys(b.base.failing))})
	for name, tests := range b.base.failing {
		b.base.failing[name] = slices.DeleteFunc(tests, func(test string) bool {
			p := plain.packages[name]
			if p == nil || p.tests[test] == nil || p.tests[test].state != "pass" {
				return false
			}
			for _, r := range b.recordings {
				r.reached[name].Tests[test].Everywhere, r.reached[name].Tests[test].failed = true, false
			}
			return true
		})
	}
	maps.DeleteFunc(b.base.failing, func(_ string, tests []string) bool { return len(tests) == 0 })
}

// troubled gives the packages that did not build or run to their end, with why.
func (o outcome) troubled() map[string]string {
	out := map[string]string{}
	for name, p := range o.packages {
		switch {
		case p.state == "fail" && len(p.order) == 0 && o.build != "":
			out[name] = strings.TrimSpace(heading.ReplaceAllString(o.build, ""))
		case p.brokeOff():
			out[name] = p.reason()
		}
	}
	return out
}

// recorders writes an overlay in which each test says which points it reaches.
func (b *bench) recorders(folder, reached string) (string, bool, error) {
	if err := os.MkdirAll(reached, 0o700); err != nil {
		return "", false, fmt.Errorf("recording: %w", err)
	}
	imports, body, err := recorderParts()
	if err != nil {
		return "", false, err
	}
	files := map[string]string{}
	add := func(path, source, imports, body string, all []insertion) error {
		file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.PackageClauseOnly)
		if err == nil {
			files[path] = insert(source, append(all, insertion{at: int(file.Name.End()) - 1, text: "; import (" + imports + ")"})) + "\n" + body
		}
		return err
	}
	for _, r := range b.recordings {
		written := false
		for _, f := range r.files {
			if len(f.points) == 0 {
				continue
			}
			var all []insertion
			for i, at := range f.points {
				all = append(all, insertion{at: at, text: fmt.Sprintf("gomutantReached(%d); ", r.first+f.first+i)})
			}
			with, end := `_ "unsafe"`, ""
			if !written {
				with, end = imports, fmt.Sprintf("%s\nvar gomutantOut, gomutantPoints = %q, %d\n", body, reached, b.points())
				written = true
			}
			if add(f.path, f.source, with, end, all) != nil {
				return "", false, nil // the unchanged code does not build, which go says better
			}
		}
	}
	if len(files) == 0 {
		return "", true, nil
	}
	const labels = `gomutantcontext "context"; gomutantpprof "runtime/pprof"; _ "unsafe"`
	for _, p := range b.tests {
		for i, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
			path := filepath.Join(p.Dir, name)
			source, err := os.ReadFile(path)
			if err != nil {
				return "", false, fmt.Errorf("recording: %w", err)
			}
			var calls []string
			end := ""
			for n, r := range b.recordings {
				switch {
				case r.points == 0 || !p.uses[r.pkg.ImportPath]:
				case r.pkg.ImportPath == p.ImportPath && i < len(p.TestGoFiles):
					calls = append(calls, "gomutantMark")
				default:
					mark := fmt.Sprintf("gomutantMark_%d_%d", i, n)
					calls = append(calls, mark)
					end += fmt.Sprintf("\n//go:linkname %s %s.gomutantMark\nfunc %s(string, interface { Name() string; Cleanup(func()) })\n", mark, r.pkg.ImportPath, mark)
				}
			}
			if marks := testMarks(string(source), p.ImportPath, calls); len(marks) > 0 {
				if add(path, string(source), labels, end, marks) != nil {
					return "", false, nil
				}
			}
		}
	}
	overlay, err := writeOverlay(filepath.Join(folder, "overlay"), files)
	return overlay, err == nil, err
}

// recorderParts gives the recorder's imports, on one line, and the rest of it.
func recorderParts() (imports, body string, err error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", recorderSource, parser.ImportsOnly)
	if err != nil {
		return "", "", fmt.Errorf("recorder: %w", err)
	}
	var specs []string
	for _, spec := range file.Imports {
		specs = append(specs, spec.Name.Name+" "+spec.Path.Value)
	}
	return strings.Join(specs, "; "), recorderSource[file.Decls[0].End()-1:], nil
}

// testMarks gives the insertions that name each test of a file to the recorders.
func testMarks(source, pkg string, recorders []string) []insertion {
	file, err := parser.ParseFile(token.NewFileSet(), "", source, parser.SkipObjectResolution)
	if err != nil || len(recorders) == 0 {
		return nil
	}
	var out []insertion
	for _, d := range file.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Recv != nil || f.Body == nil || !isTest(f.Name.Name) || len(f.Type.Params.List) != 1 {
			continue // an example has no parameter, and what it reaches goes without a name
		}
		param := f.Type.Params.List[0]
		name := "gomutantT"
		switch {
		case len(param.Names) == 0:
			out = append(out, insertion{at: int(param.Pos()) - 1, text: name + " "})
		case param.Names[0].Name == "_":
			out = append(out, insertion{at: int(param.Pos()) - 1, cut: 1, text: name})
		default:
			name = param.Names[0].Name
		}
		marks := ` gomutantpprof.SetGoroutineLabels(gomutantpprof.WithLabels(gomutantcontext.Background(), gomutantpprof.Labels("gomutant", "")));`
		for _, r := range recorders {
			marks += fmt.Sprintf(" %s(%q, %s);", r, pkg, name)
		}
		out = append(out, insertion{at: int(f.Body.Lbrace), text: marks})
	}
	return out
}

// points tells how many there are in all the recordings.
func (b *bench) points() int {
	n := 0
	for _, r := range b.recordings {
		n = max(n, r.first+r.points)
	}
	return n
}

// readReached reads what the recorder left: four bytes for each point, then the package or
// the folder, and the test.
func (b *bench) readReached(folder string) error {
	files, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("recording: %w", err)
	}
	folders, points := b.byFolder(), b.points()
	for _, f := range files {
		written, err := os.ReadFile(filepath.Join(folder, f.Name()))
		if err != nil {
			return fmt.Errorf("recording: %w", err)
		}
		if len(written) < 4*points {
			continue // the process ended before it reached anything
		}
		where, test, _ := strings.Cut(string(written[4*points:]), "\t")
		pkg, known := folders[resolved(where)]
		for _, r := range b.recordings {
			for n := range r.points {
				if at := 4 * (r.first + n); bytes.Equal(written[at:at+4], make([]byte, 4)) {
					continue
				}
				if to := r.reached[where]; test != "" && to != nil && to.Tests[test] != nil {
					to.Tests[test].Points = append(to.Tests[test].Points, n)
					continue
				}
				for name, to := range r.reached {
					if (!known || name == pkg) && !slices.Contains(to.Unnamed, n) {
						to.Unnamed = append(to.Unnamed, n)
					}
				}
			}
		}
	}
	return nil
}

// readOpened reads the logs in which the test binaries name the files they open.
func (b *bench) readOpened(folder string) error {
	folders := b.byFolder()
	logs, err := filepath.Glob(filepath.Join(folder, "opened-*"))
	if err != nil {
		return fmt.Errorf("recording: %w", err)
	}
	for _, path := range logs {
		written, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("recording: %w", err)
		}
		started, err := os.ReadFile(strings.Replace(path, "opened-", "dir-", 1))
		if err != nil {
			return fmt.Errorf("recording: %w", err)
		}
		pkg, dir := folders[resolved(string(started))], string(started)
		i := slices.IndexFunc(b.tests, func(t testPackage) bool { return t.ImportPath == pkg })
		for line := range strings.Lines(string(written)) {
			action, name, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
			if !filepath.IsAbs(name) {
				name = filepath.Join(dir, name)
			}
			switch action {
			case "chdir":
				dir = name
			case "open":
				if i < 0 {
					continue
				}
				b.base.open(name, pkg)
				rel, err := filepath.Rel(b.tests[i].root, resolved(name))
				if err != nil || !filepath.IsLocal(rel) {
					continue
				}
				for _, r := range b.recordings {
					if to := r.reached[pkg]; to != nil && to.Opened[rel] == "" {
						to.Opened[rel] = hashFile(filepath.Join(b.tests[i].root, rel))
					}
				}
			}
		}
	}
	return nil
}

func (b *bench) byFolder() map[string]string {
	out := map[string]string{}
	for _, t := range b.tests {
		out[resolved(t.Dir)] = t.ImportPath
	}
	return out
}

func resolved(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// only gives a -run that matches the tests and no others.
func only(tests map[string][]string) string {
	var names []string
	for _, all := range tests {
		for _, name := range all {
			names = append(names, regexp.QuoteMeta(name))
		}
	}
	slices.Sort(names)
	return "^(" + strings.Join(slices.Compact(names), "|") + ")$"
}
