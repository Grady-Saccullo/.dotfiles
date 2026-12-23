package main

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A build of this package may set flags that do not suit the fixture module.
func TestMain(m *testing.M) {
	if standsIn(os.Args) {
		os.Exit(standIn(os.Args))
	}
	for name, value := range map[string]string{"GOFLAGS": "", "GOWORK": "off", "GOPROXY": "off"} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

func module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/module")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// marks is the file in which the fixture's TestCounted counts its runs.
func marks(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real + "-marks"
}

func block(file, search, replace string) string {
	return file + "\n<<<<<<< SEARCH\n" + search + "\n=======\n" + strings.TrimPrefix(replace+"\n", "\n") + ">>>>>>> REPLACE\n\n"
}

// verdicts gives the output's lines in the order of the changes, with the closing count last.
func verdicts(out string) []string {
	var lines []string
	for line := range strings.Lines(out) {
		if !strings.HasPrefix(line, " ") {
			lines = append(lines, strings.TrimSuffix(line, "\n"))
		}
	}
	if len(lines) > 0 {
		number := func(line string) int {
			n, _ := strconv.Atoi(strings.Fields(line)[0])
			return n
		}
		slices.SortStableFunc(lines[:len(lines)-1], func(a, b string) int { return cmp.Compare(number(a), number(b)) })
	}
	return lines
}

func TestVerdicts(t *testing.T) {
	t.Parallel()
	dir := module(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	covered := block("m.go", "a + b", "a * b")
	for _, c := range []struct {
		name, dir string
		args      []string
		changes   string
		code      int
		want      []string // the start of each line, without the closing count
	}{
		{"a covered change is caught, by the innermost test", dir, nil, covered, 0, []string{"1  caught      m.go:3  by TestAdd/small"}},
		{"an uncovered change survives", dir, nil, block("m.go", "a - b", "a * b"), 1, []string{"1  survived    m.go:5  no test reaches it"}},
		{"a package spelled with a slash at its end", dir, []string{"./"}, block("m.go", "a - b", "a * b"), 1, []string{"1  survived    m.go:5  no test reaches it"}},
		{"a change that is reached but not checked names the tests to strengthen", dir, nil, block("m.go", "n < 0", "n <= 0"), 1,
			[]string{"1  survived    m.go:10  reached by TestSignOfPositive"}},
		{"changes are tried apart", dir, nil,
			block("m.go", "a - b", "a * b") + block("sub/s.go", "a + b", "b - a") + block("m.go", "return a + b", ""), 2,
			[]string{"1  survived    m.go:5", "2  caught      sub/s.go:3", "3  no verdict  m.go:3  does not build: m.go:3:"}},
		{"a file named once serves the blocks after it", dir, nil,
			covered + strings.TrimPrefix(block("", "a - b", "a * b"), "\n"), 1, []string{"1  caught      m.go:3", "2  survived    m.go:5"}},
		{"the line is that of the difference", dir, nil, block("m.go", "\tif negative {\n\t\treturn -1", "\tif negative {\n\t\treturn -2"), 1,
			[]string{"1  survived    m.go:12  no test reaches it"}},
		{"a change outside a function is tried by every test", dir, nil, block("m.go", "Limit = 10", "Limit = 11"), 0, []string{"1  caught      m.go:7  by TestLimit"}},
		{"one at a time gives the same", dir, []string{"-p", "1"}, covered, 0, []string{"1  caught"}},
		{"a folder reached through a symlink", link, nil, covered, 0, []string{"1  caught"}},
		{"a path through a symlink from the real folder", real, nil, block(filepath.Join(link, "m.go"), "a + b", "a * b"), 0, []string{"1  caught"}},
		{"a real path from a symlinked folder", link, nil, block(filepath.Join(real, "sub/s.go"), "a + b", "a * b"), 0, []string{"1  caught"}},
		{"a file above the folder", filepath.Join(dir, "sub"), nil, block("../m.go", "a + b", "a * b"), 0, []string{"1  caught"}},
		{"arguments go to go test", dir, []string{"./sub", ".", "-run", "TestAdd", "-count=2"}, covered, 0, []string{"1  caught"}},
		{"tests that -run leaves out do not count", dir, []string{"-run", "TestLimit"}, covered, 1, []string{"1  survived    m.go:3  no test reaches it"}},
		{"tests of another package do not cover it", dir, []string{"./sub"}, covered, 1, []string{"1  survived"}},
		{"a crash before any test is caught", dir, nil, block("crash/c.go", "table[0]", "table[len(table)]"), 0, []string{"1  caught      crash/c.go:5  by a crash: panic: runtime error"}},
		{"a file of a build tag that is given", dir, []string{"-tags", "extra", "./sub"}, block("sub/extra.go", "extra = 1", "extra = 2"), 0, []string{"1  caught"}},
		{"a file of a build tag that is not given", dir, nil, block("sub/extra.go", "extra = 1", "extra = 2"), 2, []string{"1  no verdict  sub/extra.go:5  its build constraints"}},
		{"a file of another system", dir, nil, block("sub/plan9.go", "Plan = 9", "Plan = 8"), 2, []string{"1  no verdict  sub/plan9.go:5  its build constraints"}},
		{"only tests that fail anyway reach it", dir, nil, block("broken/b.go", "return 1", "return 3"), 2,
			[]string{"1  no verdict  broken/b.go:3  TestOne reaches it but fails without the change"}},
		{"a test that fails anyway does not hide the others", dir, nil, block("broken/b.go", "return 2", "return 3"), 0, []string{"1  caught      broken/b.go:5  by TestTwo"}},
		{"recording opens no file while a test runs", dir, nil, block("nofiles/n.go", "return 2", "return 3"), 1, []string{"1  survived    nofiles/n.go:5  no test reaches it"}},
		{"tests that do not build without the change", dir, nil, block("nobuild/n.go", "return 1", "return 2"), 2,
			[]string{"1  no verdict  nobuild/n.go:3  m/nobuild fails without the change: nobuild/n_test.go:6:14: undefined: one"}},
		{"a test that ends the others without the change", dir, nil, block("dies/d.go", "return 1", "return 2"), 2,
			[]string{"1  no verdict  dies/d.go:3  m/dies fails without the change: TestDies"}},
		{"a -run that is no pattern", dir, []string{".", "-run", "("}, covered, 2, []string{"1  no verdict  m.go:3  m fails without the change: "}},
		{"no test in the package", dir, nil, block("untested/u.go", "1", "2"), 2, []string{"1  no verdict  untested/u.go:3  no test ran"}},
		{"a -run that matches nothing", dir, []string{".", "-run", "Nope"}, covered, 2, []string{"1  no verdict  m.go:3  no test ran"}},
		{"text that is not there", dir, nil, block("m.go", "zz", "a"), 2, []string{"1  no verdict  m.go  SEARCH is not in the file"}},
		{"text that is there more than once", dir, nil, block("m.go", "return a", "return b"), 2, []string{"1  no verdict  m.go  SEARCH is on lines 3 and 5"}},
		{"no difference", dir, nil, block("m.go", "a + b", "a + b"), 2, []string{"1  no verdict  m.go:3  REPLACE is the same as SEARCH"}},
		{"one without a verdict outweighs one that survives", dir, nil, block("m.go", "zz", "a") + block("m.go", "a - b", "a * b"), 2,
			[]string{"1  no verdict  m.go", "2  survived    m.go:5"}},
		{"a file that is not there", dir, nil, block("gone.go", "a", "b"), 2, []string{"1  no verdict  gone.go  no such file"}},
		{"a folder that is not there", dir, nil, block("gone/g.go", "a", "b") + covered, 2, []string{"1  no verdict  gone/g.go  no such file", "2  caught"}},
		{"a variable the change leaves unused", dir, nil, block("m.go", "if negative {", "if false {"), 1, []string{"1  survived    m.go:11  reached by TestSignOfPositive"}},
		{"an import the change leaves unused", dir, nil, block("tool/main.go", `fmt.Println("hello")`, ""), 0, []string{"1  caught      tool/main.go:5  by TestSaysHello"}},
		{"a program the test starts with go run", dir, nil, block("tool/main.go", "hello", "bye"), 0, []string{"1  caught      tool/main.go:5  by TestSaysHello"}},
		{"a source file the test reads", dir, nil, block("disk/d.go", "strict", "loose"), 0, []string{"1  caught      disk/d.go:3  by TestSourceSaysStrict"}},
		{"a file the test reads from a hidden folder", dir, []string{"./hidden"}, block("hidden/.rules/r.txt", "strict", "loose"), 0, []string{"1  caught      hidden/.rules/r.txt:1  by TestRuleIsStrict"}},
		{"a file in one hidden folder, from another", filepath.Join(dir, "hidden/.from"), []string{".."}, block("../.rules/r.txt", "strict", "loose"), 0, []string{"1  caught      ../.rules/r.txt:1  by TestRuleIsStrict"}},
		{"a Go file that is embedded, not imported", dir, []string{"./source"}, block("source/part/p.go", "return 1", "return 2"), 0, []string{"1  caught      source/part/p.go:3  by TestPart"}},
		{"an embedded file", dir, nil, block("embedded/sql/q.sql", "select 1", "select 2"), 0, []string{"1  caught      embedded/sql/q.sql:1  by TestQuery"}},
		{"code only a child process reaches", dir, nil, block("child/c.go", "pong", "ping"), 0, []string{"1  caught      child/c.go:3  by TestChildReplies"}},
		{"code in a goroutine another test started", dir, nil, block("shared/s.go", "n * 2", "n * 3"), 0, []string{"1  caught      shared/s.go:21  by TestSecondToAsk"}},
		{"a value the first test to ask builds for all", dir, nil, block("shared/s.go", "{1, 2}", "{1, 3}"), 0, []string{"1  caught      shared/s.go:28  by TestSecondToAsk"}},
		{"a test that needs another to run first", dir, nil, block("order/o.go", "seen := ready", "seen := ready && true"), 1, []string{"1  survived    order/o.go:8"}},
		{"a test that looks for the sources go lists", dir, nil, block("listing/l.go", "a - b", "a * b"), 1, []string{"1  survived    listing/l.go:5  no test reaches it"}},
		{"code only a child process with an environment of its own reaches", dir, nil, block("child/c.go", "yes", "no"), 0, []string{"1  caught      child/c.go:5  by TestChildWithAnEnvironmentOfItsOwn"}},
		{"tests that end early only while recorded", dir, nil, block("labelcrash/l.go", "return 2", "return 3"), 0, []string{"1  caught      labelcrash/l.go:5  by TestTwo"}},
		{"what such tests reach is not known", dir, nil, block("labelcrash/l.go", "return 1", "return 3"), 1, []string{"1  survived    labelcrash/l.go:3  tried by every test (2)"}},
		{"a test that recording what it reaches disturbs", dir, nil, block("labels/l.go", "return 1", "return 3"), 0, []string{"1  caught      labels/l.go:3  by TestNoLabels"}},
		{"what such a test reaches is not known", dir, nil, block("labels/l.go", "return 2", "return 3"), 1, []string{"1  survived    labels/l.go:5  tried by TestNoLabels"}},
		{"a build error comes without the other packages' output", dir, []string{"./sub", "./noise"}, block("sub/s.go", "a + b", "a + c"), 2,
			[]string{"1  no verdict  sub/s.go:3  does not build: sub/s.go:3:37: undefined: c"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			tool := command{c.dir, t.TempDir(), leastPatience}
			for _, call := range []string{"first", "second"} {
				var out, errOut bytes.Buffer
				code := tool.run(t.Context(), c.args, strings.NewReader(c.changes), &out, &errOut)
				lines := verdicts(out.String())
				if code != c.code || len(lines) != len(c.want)+1 || !slices.EqualFunc(lines[:len(c.want)], c.want, strings.HasPrefix) {
					t.Errorf("%s call: exit %d, want %d\n%s%s\nwant %q", call, code, c.code, &out, &errOut, c.want)
				}
			}
		})
	}
	t.Cleanup(func() {
		fixture := os.DirFS("testdata/module")
		_ = fs.WalkDir(fixture, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			want, _ := fs.ReadFile(fixture, name)
			if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s was changed: %v", name, err)
			}
			return nil
		})
	})
}

func TestTheCountOfVerdictsComesLast(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	changes := block("m.go", "a + b", "a * b") + block("m.go", "a - b", "a * b") + block("m.go", "zz", "a") + block("sub/s.go", "a + b", "a")
	command{module(t), t.TempDir(), leastPatience}.run(t.Context(), nil, strings.NewReader(changes), &out, &errOut)
	if want := "\n2 caught, 1 survived, 1 no verdict\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("want the end %q\n%s%s", want, &out, &errOut)
	}
}

func TestOnlyTheTestsThatReachAChangeTryIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change string
		runs   int
	}{
		"not the unrelated tests":              {block("m.go", "a + b", "a * b"), 1},
		"every test, for a change to them all": {block("m.go", "Limit = 10", "Limit = 5 * 2"), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := module(t)
			var out, errOut bytes.Buffer
			command{dir, t.TempDir(), leastPatience}.run(t.Context(), nil, strings.NewReader(c.change), &out, &errOut)
			if got, err := os.ReadFile(marks(t, dir)); err != nil || len(got) != c.runs {
				t.Errorf("the test that counts ran %d times, want %d: %v\n%s%s", len(got), c.runs, err, &out, &errOut)
			}
		})
	}
}

func TestWhatTheTestsReachIsKeptUntilItCouldDiffer(t *testing.T) {
	t.Parallel()
	const everyTest, theEdited, none = 1, 0, 0
	for name, c := range map[string]struct {
		file, search, replace string // an edit between the two calls
		change                string
		before, after         string
		recounted             int // runs of the test that counts in the second call
	}{
		"nothing is edited": {
			"m.go", "", "", block("m.go", "a - b", "a * b"),
			"1  survived    m.go:5  no test reaches it", "1  survived    m.go:5  no test reaches it", none,
		},
		"a test is made to check more": {
			"m_test.go", "\tif Sign(2) != 1 {", "\tif Sign(2) != 1 || Sign(0) != 1 {", block("m.go", "n < 0", "n <= 0"),
			"1  survived    m.go:10", "1  caught      m.go:10  by TestSignOfPositive", theEdited,
		},
		"a test is added": {
			"m_test.go", "func TestLimit(", "func TestSub(t *testing.T) {\n\tif Sub(3, 1) != 2 {\n\t\tt.Fatal()\n\t}\n}\n\nfunc TestLimit(", block("m.go", "a - b", "a * b"),
			"1  survived    m.go:5  no test reaches it", "1  caught      m.go:5  by TestSub", theEdited,
		},
		"the code reaches further": {
			"m.go", "return a + b", "return Sub(a, -b)", block("m.go", "a - b", "a * b"),
			"1  survived    m.go:5  no test reaches it", "1  caught      m.go:5  by TestAdd/small", everyTest,
		},
		"a helper of the tests reaches further": {
			"helper_test.go", "// checks nothing", "if Sub(2, 1) != 1 { t.Fatal() }", block("m.go", "a - b", "a * b"),
			"1  survived    m.go:5  no test reaches it", "1  caught      m.go:5  by TestAdd/small", everyTest,
		},
		"a file that a test reads": {
			"cases.txt", "skip", "check", block("m.go", "a - b", "a * b"),
			"1  survived    m.go:5  no test reaches it", "1  caught      m.go:5  by TestCases", everyTest,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := module(t)
			edit := func(file, search, replace string) {
				path := filepath.Join(dir, file)
				source, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(source), search) {
					t.Fatal(file, search, err)
				}
				if err := os.WriteFile(path, []byte(strings.Replace(string(source), search, replace, 1)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for file, content := range map[string]string{
				"cases.txt":      "skip\n",
				"helper_test.go": "package m\n\nimport \"testing\"\n\nfunc check(t *testing.T) {\n\t// checks nothing\n\t_ = t\n}\n",
				"cases_test.go":  "package m\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestCases(t *testing.T) {\n\tcases, _ := os.ReadFile(\"cases.txt\")\n\tif string(cases) == \"check\\n\" && Sub(2, 1) != 1 {\n\t\tt.Fatal()\n\t}\n}\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			edit("m_test.go", "if Add(1, 2) != 3 {", "check(t)\n\t\tif Add(1, 2) != 3 {")
			tool := command{dir, t.TempDir(), leastPatience}
			try := func(want string, runs int) {
				t.Helper()
				var out, errOut bytes.Buffer
				tool.run(t.Context(), nil, strings.NewReader(c.change), &out, &errOut)
				if !strings.HasPrefix(out.String(), want) {
					t.Errorf("want %q\n%s%s", want, &out, &errOut)
				}
				if got, err := os.ReadFile(marks(t, dir)); err != nil || len(got) != runs {
					t.Errorf("the test that counts ran %d times, want %d: %v", len(got), runs, err)
				}
			}
			try(c.before, 1)
			edit(c.file, c.search, c.replace)
			try(c.after, 1+c.recounted)
		})
	}
}

func TestAChangeThatHangsEndsSoonAndHoldsNothingBack(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	command{module(t), t.TempDir(), 2 * time.Second}.run(t.Context(), nil, strings.NewReader(block("hang/h.go", "!ready", "ready")+block("m.go", "a + b", "a * b")), &out, &errOut)
	// Had go's own limit ended it, the other test of the package would hang as well.
	want := regexp.MustCompile(`^2  caught      m\.go:3  by TestAdd/small\n1  caught      hang/h\.go:4  by TestReadyDoesNotWait, still running after \d+s\n`)
	if !want.MatchString(out.String()) {
		t.Errorf("want %s\n%s%s", want, &out, &errOut)
	}
}

func TestAComputerThatGetsBusyIsNoHang(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := command{module(t), t.TempDir(), 2 * time.Second}.run(t.Context(), nil, strings.NewReader(block("busy/b.go", "return 1", "return 2")), &out, &errOut)
	if want := "1  survived    busy/b.go:3  reached by TestSlowerLater\n"; code != 1 || !strings.HasPrefix(out.String(), want) {
		t.Errorf("exit %d, want %q\n%s%s", code, want, &out, &errOut)
	}
}

func TestInputThatIsRefused(t *testing.T) {
	t.Parallel()
	good := block("m.go", "a + b", "a * b")
	for name, c := range map[string]struct {
		args    []string
		changes string
		want    string
	}{
		"nothing to try":             {nil, "\n", "no changes"},
		"a block with no file":       {nil, block("", "a", "b"), "line 2: no file"},
		"a block that does not end":  {nil, strings.Replace(good, ">>>>>>> REPLACE", "", 1), "line 2: "},
		"a block with no divider":    {nil, strings.Replace(good, "=======", "", 1), "line 2: "},
		"two lines before a block":   {nil, "some words\n" + good, `line 1: "some words"`},
		"words after the last block": {nil, good + "some words\n", `line 8: "some words"`},
		"an overlay of one's own":    {[]string{"-overlay=x.json"}, good, "-overlay"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			code := command{t.TempDir(), t.TempDir(), leastPatience}.run(t.Context(), c.args, strings.NewReader(c.changes), &out, &errOut)
			if code != 2 || !strings.Contains(errOut.String(), c.want) || !strings.Contains(errOut.String(), "usage:") || out.Len() > 0 {
				t.Errorf("exit %d, out %q, err %q, want %q", code, &out, &errOut, c.want)
			}
		})
	}
}

func TestAFlagTheTestsDoNotKnowIsNamed(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	code := command{module(t), t.TempDir(), leastPatience}.run(t.Context(), []string{"-rnu", "x"}, strings.NewReader(block("m.go", "a + b", "a * b")), &out, &errOut)
	if code != 2 || !strings.Contains(out.String(), "flag provided but not defined: -rnu") {
		t.Errorf("exit %d\n%s%s", code, &out, &errOut)
	}
}

func TestStoppingEndsTheTests(t *testing.T) {
	t.Parallel()
	dir := module(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	started := func() []string {
		pids, _ := filepath.Glob(filepath.Join(dir, "slow", "pid-*"))
		return pids
	}
	go func() {
		for ctx.Err() == nil && len(started()) == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
	}()
	var out, errOut bytes.Buffer
	code := command{dir, t.TempDir(), leastPatience}.run(ctx, []string{"-timeout", "50s"}, strings.NewReader(block("slow/s.go", "return 1", "return 2")), &out, &errOut)
	if code != 2 || !strings.Contains(out.String(), "stopped") || len(started()) != 1 {
		t.Fatalf("exit %d with %d tests started:\n%s%s", code, len(started()), &out, &errOut)
	}
	pid, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(started()[0]), "pid-"))
	if err != nil {
		t.Fatal(err)
	}
	alive := func() bool { return syscall.Kill(pid, 0) == nil }
	for deadline := time.Now().Add(30 * time.Second); alive() && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if alive() {
		t.Errorf("the test process %d still runs", pid)
	}
}

func TestOnlyATestThatRunsCanBeStuck(t *testing.T) {
	for name, c := range map[string]struct {
		events string
		want   []string
	}{
		"a test":                               {"run P", []string{"P"}},
		"no test that is over":                 {"run P, pass P", nil},
		"no test that waits for its turn":      {"run P, pause P", nil},
		"a test that got its turn":             {"run P, pause P, cont P", []string{"P"}},
		"the subtest, not the test around it":  {"run P, run P/a", []string{"P/a"}},
		"no test whose subtests wait":          {"run P, run P/a, pause P/a", nil},
		"a test whose subtests are over":       {"run P, run P/a, pass P/a", []string{"P"}},
		"no test for another with a like name": {"run P, pass P, run PQ, pause PQ", nil},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWatch()
			for event := range strings.SplitSeq(c.events, ", ") {
				action, test, _ := strings.Cut(event, " ")
				if _, err := fmt.Fprintf(w, "{\"Action\":%q,\"Package\":\"m\",\"Test\":%q}\n", action, test); err != nil {
					t.Fatal(err)
				}
			}
			w.stuck(func(string, string) time.Duration { return -1 })
			if got := w.hung["m"]; !slices.Equal(got, c.want) {
				t.Errorf("stuck: %v, want %v", got, c.want)
			}
		})
	}
}

func TestATestThatEndsASubtestIsNotStuck(t *testing.T) {
	w := newWatch()
	event := func(action, test string) {
		_, _ = fmt.Fprintf(w, "{\"Action\":%q,\"Package\":\"m\",\"Test\":%q}\n", action, test)
	}
	event("run", "P")
	event("run", "P/a")
	w.since["m"]["P"] = time.Now().Add(-time.Hour)
	event("pass", "P/a")
	if w.stuck(func(string, string) time.Duration { return time.Minute }) {
		t.Errorf("stuck: %v", w.hung)
	}
}
