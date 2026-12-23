package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// recording is what the unchanged tests reach in one package.
type recording struct {
	pkg     goPackage
	files   []recordedFile
	first   int // the number of its first point, counting those of the recordings before it
	points  int
	reached map[string]*testsReach // by test package
	keys    map[string]string      // by test package, where to keep that
}

type recordedFile struct {
	path, source string
	blocks       []codeBlock
	points       []int // in source, numbered on from first
	first        int
}

// testsReach is what the tests of one package reach in another. It holds for later calls
// too, as long as the code, which names its file, and the rest of the fields stay the same.
type testsReach struct {
	Helpers string            // a hash of what the test files hold besides tests
	Opened  map[string]string // the files of the tree that the tests open, with a hash of each
	Tests   map[string]*testReach
	Unnamed []int // points that serve more tests than the one that runs them
	Elapsed float64
}

type testReach struct {
	Body    string // a hash of its source
	Ran     bool
	Points  []int
	Elapsed float64 // the longest that it or a subtest of it took
	Apart   bool    // it is known to pass without other tests

	// Recording disturbs it, so what it reaches is not known and it tries every change.
	Everywhere bool

	failed bool
}

// tryers gives the tests that try a change at a point, with those among them of which it is
// not known whether they reach it, or tells that every test has to.
func (r *testsReach) tryers(point int) (names, blind []string, every bool) {
	if r == nil || slices.Contains(r.Unnamed, point) {
		return nil, nil, true
	}
	for name, t := range r.Tests {
		if t.Everywhere || slices.Contains(t.Points, point) {
			names = append(names, name)
		}
		if t.Everywhere {
			blind = append(blind, name)
		}
	}
	slices.Sort(names)
	return names, blind, false
}

// testPackage is a package whose tests run.
type testPackage struct {
	goPackage
	root    string            // the tree it is in
	code    string            // a hash of what its tests are built from, besides themselves
	helpers string            // a hash of what its test files hold besides tests
	bodies  map[string]string // its tests, with a hash of each
	uses    map[string]bool   // the packages its tests are built from
	keeps   bool
}

func (b *bench) testPackage(p goPackage, listed map[string]goPackage, code *hashes) (testPackage, error) {
	t := testPackage{goPackage: p, bodies: map[string]string{}, root: treeOf(resolved(p.Dir))}
	t.keeps = p.Module != nil && p.Module.Main && !p.Incomplete
	helpers := sha256.New()
	for _, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
		source, err := os.ReadFile(filepath.Join(p.Dir, name))
		if err != nil {
			return t, fmt.Errorf("tests of %s: %w", p.ImportPath, err)
		}
		rest, tests, err := splitTests(string(source))
		if err != nil {
			t.keeps = false // the tests do not build, which go says better
			continue
		}
		_, _ = fmt.Fprintf(helpers, "%s\n%s\n", name, rest)
		for name, body := range tests {
			t.bodies[name] = hashOf(body)
		}
	}
	for _, name := range slices.Concat(p.TestEmbedFiles, p.XTestEmbedFiles) {
		_, _ = fmt.Fprintln(helpers, name, hashFile(filepath.Join(p.Dir, name)))
	}
	t.helpers = hex.EncodeToString(helpers.Sum(nil))
	t.code = code.of(p.ImportPath, listed)
	t.uses = map[string]bool{p.ImportPath: true}
	for _, dep := range listed[p.ImportPath+".test"].Deps {
		dep, _, _ = strings.Cut(dep, " ")
		t.uses[dep] = true
	}
	return t, nil
}

// splitTests parts the source of each test from the rest of a test file. Imports are in
// neither, since what they bring counts as code.
func splitTests(source string) (rest string, tests map[string]string, err error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "", source, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return "", nil, err
	}
	text := func(from, to token.Pos) string {
		f := files.File(file.Pos())
		return source[f.Offset(from):f.Offset(to)]
	}
	var others strings.Builder
	tests = map[string]string{}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && isTest(d.Name.Name) {
				tests[d.Name.Name] = text(d.Pos(), d.End())
				continue
			}
			others.WriteString(text(d.Pos(), d.End()))
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			from := d.Pos()
			if d.Doc != nil {
				from = d.Doc.Pos() // which can hold a go:embed
			}
			others.WriteString(text(from, d.End()))
		}
		others.WriteString("\n")
	}
	return others.String(), tests, nil
}

func isTest(name string) bool {
	for _, kind := range []string{"Test", "Fuzz", "Example"} {
		if rest, ok := strings.CutPrefix(name, kind); ok && name != "TestMain" {
			first, _ := utf8.DecodeRuneInString(rest)
			return !unicode.IsLower(first)
		}
	}
	return false
}

// hashes keeps the hash of each package it is asked for.
type hashes struct{ known map[string]string }

// of hashes what the tests of a package are built from, without the test files.
func (h *hashes) of(path string, listed map[string]goPackage) string {
	all := []string{h.one(listed[path])}
	for _, dep := range listed[path+".test"].Deps {
		dep, _, _ = strings.Cut(dep, " ")
		if p, ok := listed[dep]; ok && !p.Standard {
			all = append(all, h.one(p))
		}
	}
	slices.Sort(all)
	return hashOf(strings.Join(slices.Compact(all), "\n"))
}

func (h *hashes) one(p goPackage) string {
	if got, ok := h.known[p.ImportPath]; ok {
		return got
	}
	got := p.ImportPath
	switch {
	case p.local():
		entries, _ := os.ReadDir(p.Dir)
		names := slices.Clone(p.EmbedFiles)
		for _, e := range entries {
			switch filepath.Ext(e.Name()) {
			case ".go", ".s", ".S", ".c", ".cc", ".cpp", ".h", ".hh", ".hpp", ".m", ".syso":
				if !strings.HasSuffix(e.Name(), "_test.go") {
					names = append(names, e.Name())
				}
			}
		}
		for _, name := range names {
			got += "\n" + name + " " + hashFile(filepath.Join(p.Dir, name))
		}
		if p.Module != nil {
			got += "\n" + hashFile(p.Module.GoMod)
		}
	case p.Module.Replace != nil:
		got += "@" + p.Module.Version + "=" + p.Module.Replace.Version
	default:
		got += "@" + p.Module.Version
	}
	h.known[p.ImportPath] = hashOf(got)
	return h.known[p.ImportPath]
}

func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// hashFile hashes a file, or the names in a folder.
func hashFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "none"
	}
	defer func() { _ = f.Close() }()
	if names, err := f.Readdirnames(-1); err == nil {
		slices.Sort(names)
		return hashOf(strings.Join(names, "\n"))
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "none"
	}
	return hex.EncodeToString(h.Sum(nil))
}

// recall names the files to keep the recordings in, and reads the ones there are.
func (b *bench) recall() {
	var flags []string
	for _, f := range b.args.flags {
		if !slices.Contains([]string{"run", "p", "timeout", "v", "json", "failfast"}, f.name) {
			flags = append(flags, f.tokens...)
		}
	}
	self, err := os.Executable()
	if err != nil || b.kept == "" {
		return
	}
	version := hashFile(self) // another build may number the points otherwise
	for _, r := range b.recordings {
		for _, t := range b.tests {
			if !t.keeps {
				continue
			}
			key := hashOf(strings.Join(slices.Concat([]string{version, b.goenv, r.pkg.ImportPath, t.ImportPath, t.code}, flags, b.args.binary), "\n"))
			r.keys[t.ImportPath] = filepath.Join(b.kept, key+".json")
			if got := readReach(r.keys[t.ImportPath], t); got != nil {
				r.reached[t.ImportPath] = got
			}
		}
	}
}

func readReach(path string, t testPackage) *testsReach {
	written, err := os.ReadFile(path)
	var got testsReach
	if err != nil || json.Unmarshal(written, &got) != nil || got.Helpers != t.helpers {
		return nil
	}
	for name, hash := range got.Opened {
		if hashFile(filepath.Join(t.root, name)) != hash {
			return nil
		}
	}
	maps.DeleteFunc(got.Tests, func(name string, was *testReach) bool { return t.bodies[name] != was.Body })
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return &got
}

const keptFor = 14 * 24 * time.Hour

// keep writes the recordings for later calls. Without them those are slow, not wrong.
func (b *bench) keep() {
	if b.kept == "" || !b.base.recorded || os.MkdirAll(b.kept, 0o700) != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, r := range b.recordings {
		for name, path := range r.keys {
			got := r.reached[name]
			if got == nil || b.base.broken[name] != "" {
				continue
			}
			sound := *got
			sound.Tests = maps.Clone(got.Tests)
			maps.DeleteFunc(sound.Tests, func(_ string, t *testReach) bool { return t.failed })
			written, err := json.Marshal(sound)
			if err != nil {
				continue
			}
			partial := fmt.Sprintf("%s.%d", path, os.Getpid())
			if err := errors.Join(os.WriteFile(partial, written, 0o600), os.Rename(partial, path)); err != nil {
				_ = os.Remove(partial)
			}
		}
	}
	entries, _ := os.ReadDir(b.kept)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > keptFor {
			_ = os.Remove(filepath.Join(b.kept, e.Name()))
		}
	}
}
