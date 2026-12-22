package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A build of this package may set flags that do not suit the modules the tests make.
func TestMain(m *testing.M) {
	for name, value := range map[string]string{"GOFLAGS": "", "GOWORK": "off", "GOPROXY": "off"} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

const (
	sums = `

func Add(a, b int) int { return a + b }

func Sub(a, b int) int { return a - b }
`
	addTest = `

import "testing"

func TestAdd(t *testing.T) {
	t.Run("small", func(t *testing.T) {
		if Add(1, 2) != 3 {
			t.Fatal("add")
		}
	})
}
`
)

func module(t *testing.T) (string, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":            "module m\n\ngo 1.26\n",
		"m.go":              "package m" + sums,
		"m_test.go":         "package m" + addTest,
		"sub/s.go":          "package sub" + sums,
		"sub/s_test.go":     "package sub" + addTest,
		"sub/plan9.go":      "//go:build plan9\n\npackage sub\n\nconst Plan = 9\n",
		"sub/extra.go":      "//go:build extra\n\npackage sub\n\nfunc init() { extra = 1 }\n",
		"sub/var.go":        "package sub\n\nvar extra int\n",
		"sub/extra_test.go": "//go:build extra\n\npackage sub\n\nimport \"testing\"\n\nfunc TestExtra(t *testing.T) {\n\tif extra != 1 {\n\t\tt.Fatal(extra)\n\t}\n}\n",
		"crash/c.go":        "package crash\n\nvar table = []int{1}\n\nvar First = table[0]\n",
		"crash/c_test.go":   "package crash\n\nimport \"testing\"\n\nfunc TestFirst(t *testing.T) { _ = First }\n",
		"broken/b.go":       "package broken\n\nconst One = 1\n",
		"broken/b_test.go":  "package broken\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) { t.Fatal(\"always\") }\n",
		"slow/s.go":         "package slow\n\nconst One = 1\n",
		"slow/s_test.go": "package slow\n\nimport (\n\t\"os\"\n\t\"strconv\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestOne(t *testing.T) {\n" +
			"\t_ = os.WriteFile(\"pid-\"+strconv.Itoa(os.Getpid()), nil, 0o600)\n\ttime.Sleep(time.Minute)\n}\n",
		"untested/u.go":    "package untested\n\nconst One = 1\n",
		"notgo/readme.txt": "a + b\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, files
}

func TestVerdicts(t *testing.T) {
	t.Parallel()
	dir, files := module(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	covered := []string{"-m", "m.go", "a + b", "a * b"}
	for _, c := range []struct {
		name, dir string
		args      []string
		code      int
		want      []string // the start of each line
	}{
		{"a covered change is caught, by the innermost test", dir, covered, 0, []string{"1  caught      m.go:3  by TestAdd/small and 1 more"}},
		{"an uncovered change survives", dir, []string{"-m", "m.go", "a - b", "a * b"}, 1, []string{"1  survived    m.go:5"}},
		{"changes are tried apart and reported in order", dir,
			[]string{"-m", "m.go", "a - b", "a * b", "-m", "sub/s.go", "a + b", "b - a", "-m", "m.go", "a + b", ""}, 2,
			[]string{"1  survived    m.go:5", "2  caught      sub/s.go:3", "3  no verdict  m.go:3  the change does not build"}},
		{"one at a time gives the same", dir, append([]string{"-j", "1"}, covered...), 0, []string{"1  caught"}},
		{"a folder reached through a symlink", link, covered, 0, []string{"1  caught"}},
		{"a path through a symlink from the real folder", real, []string{"-m", filepath.Join(link, "m.go"), "a + b", "a * b"}, 0, []string{"1  caught"}},
		{"a real path from a symlinked folder", link, []string{"-m", filepath.Join(real, "sub/s.go"), "a + b", "a * b"}, 0, []string{"1  caught"}},
		{"a file above the folder", filepath.Join(dir, "sub"), []string{"-m", "../m.go", "a + b", "a * b"}, 0, []string{"1  caught"}},
		{"arguments go to go test", dir, append(slices.Clone(covered), "--", "./...", "-run", "TestAdd"), 0, []string{"1  caught"}},
		{"tests of another package do not cover it", dir, append(slices.Clone(covered), "--", "./sub"), 1, []string{"1  survived"}},
		{"a crash before any test is caught", dir, []string{"-m", "crash/c.go", "table[0]", "table[len(table)]"}, 0, []string{"1  caught      crash/c.go:5"}},
		{"a file of a build tag that is given", dir, []string{"-m", "sub/extra.go", "extra = 1", "extra = 2", "--", "-tags", "extra", "./sub"}, 0, []string{"1  caught"}},
		{"a file of a build tag that is not given", dir, []string{"-m", "sub/extra.go", "extra = 1", "extra = 2"}, 2, []string{"1  no verdict  sub/extra.go  its build constraints"}},
		{"a file of another system", dir, []string{"-m", "sub/plan9.go", "9", "8"}, 2, []string{"1  no verdict  sub/plan9.go  its build constraints"}},
		{"tests that fail without the change", dir, []string{"-m", "broken/b.go", "1", "2"}, 2, []string{"1  no verdict  broken/b.go:3  the tests fail without the change: TestOne"}},
		{"no test in the package", dir, []string{"-m", "untested/u.go", "1", "2"}, 2, []string{"1  no verdict  untested/u.go:3  no test ran"}},
		{"a -run that matches nothing", dir, append(slices.Clone(covered), "--", ".", "-run", "Nope"), 2, []string{"1  no verdict  m.go:3  no test ran"}},
		{"a flag go test does not know", dir, append(slices.Clone(covered), "--", "-rnu", "x"), 2, []string{"1  no verdict  m.go:3  the tests fail without the change"}},
		{"text that is not there", dir, []string{"-m", "m.go", "zz", "a"}, 2, []string{"1  no verdict  m.go  OLD occurs 0 times"}},
		{"text that is there twice", dir, []string{"-m", "m.go", "return a", "return b"}, 2, []string{"1  no verdict  m.go  OLD occurs 2 times"}},
		{"one without a verdict outweighs one that survives", dir, []string{"-m", "m.go", "zz", "a", "-m", "m.go", "a - b", "a * b"}, 2,
			[]string{"1  no verdict  m.go", "2  survived    m.go:5"}},
		{"a file that is not there", dir, []string{"-m", "gone.go", "a", "b"}, 2, []string{"1  no verdict  gone.go"}},
		{"a folder that is not there", dir, append([]string{"-m", "gone/g.go", "a", "b"}, covered...), 2, []string{"1  no verdict  gone/g.go  no such directory", "2  caught"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			code := run(t.Context(), c.dir, c.args, &out, &errOut)
			var lines []string
			for line := range strings.Lines(out.String()) {
				if !strings.HasPrefix(line, " ") {
					lines = append(lines, line)
				}
			}
			if code != c.code || !slices.EqualFunc(lines, c.want, strings.HasPrefix) {
				t.Errorf("exit %d, want %d\n%s%s\nwant %q", code, c.code, &out, &errOut, c.want)
			}
		})
	}
	t.Cleanup(func() {
		for name := range maps.Keys(files) {
			if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != files[name] {
				t.Errorf("%s was changed: %v", name, err)
			}
		}
	})
}

func TestArgumentsThatAreRefused(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"none":                      nil,
		"a change with no NEW":      {"-m", "m.go", "a"},
		"no change":                 {"--", "./..."},
		"go test arguments with no": {"-m", "m.go", "a", "b", "./..."},
		"-j 0":                      {"-j", "0", "-m", "m.go", "a", "b"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			if code := run(t.Context(), t.TempDir(), args, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage:") || out.Len() > 0 {
				t.Errorf("exit %d, out %q, err %q", code, &out, &errOut)
			}
		})
	}
}

func TestStoppingEndsTheTests(t *testing.T) {
	t.Parallel()
	dir, _ := module(t)
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	started := func() []string {
		pids, _ := filepath.Glob(filepath.Join(dir, "slow", "pid-*"))
		return pids
	}
	go func() {
		for ctx.Err() == nil && len(started()) < 2 {
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
	}()
	var out, errOut bytes.Buffer
	code := run(ctx, dir, []string{"-m", "slow/s.go", "1", "2"}, &out, &errOut)
	if code != 2 || !strings.Contains(out.String(), "stopped") || len(started()) != 2 {
		t.Fatalf("exit %d with %d tests started:\n%s%s", code, len(started()), &out, &errOut)
	}
	for _, path := range started() {
		pid, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(path), "pid-"))
		if err != nil {
			t.Fatal(err)
		}
		alive := func() bool { return syscall.Kill(pid, 0) == nil }
		for deadline := time.Now().Add(5 * time.Second); alive() && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
		if alive() {
			t.Errorf("the test process %d still runs", pid)
		}
	}
}
