// Command gomutant says whether Go tests catch a change to the code, without making the change.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

const usage = `usage: gomutant [-j N] -m FILE OLD NEW [-m FILE OLD NEW]... [-- go test arguments]

Do the tests fail when OLD in FILE becomes NEW? OLD must occur exactly once, and
NEW may be empty. Each -m is a change of its own, and all are tried at once. The
working tree is never written: a change reaches the compiler through an overlay.
The arguments default to the packages the files are in. Use -j 1 when the tests
share a port or a file.

caught      a test failed, so the tests cover the change
survived    every test passed, so none covers it
no verdict  the change did not apply or build, or the tests fail without it

exit 0: all caught. 1: any survived. 2: any without a verdict.
`

type mutant struct{ file, old, new string }

type options struct {
	limit    int
	mutants  []mutant
	testArgs []string
}

type verdict string

const (
	caught    verdict = "caught"
	survived  verdict = "survived"
	noVerdict verdict = "no verdict"
)

type result struct {
	verdict verdict
	where   string
	detail  string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, ".", os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, dir string, args []string, out, errOut io.Writer) int {
	if len(args) == 1 && slices.Contains([]string{"-h", "-help", "--help"}, args[0]) {
		_, _ = io.WriteString(out, usage)
		return 0
	}
	o, err := parse(args)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "gomutant: %v\n\n%s", err, usage)
		return 2
	}
	results, err := tryAll(ctx, dir, o)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "gomutant: %v\n", err)
		return 2
	}
	return report(out, results)
}

func parse(args []string) (options, error) {
	o := options{limit: max(2, runtime.NumCPU()/2)}
	for len(args) > 0 {
		switch {
		case args[0] == "--":
			o.testArgs, args = args[1:], nil
		case args[0] == "-m" && len(args) > 3:
			o.mutants = append(o.mutants, mutant{file: args[1], old: args[2], new: args[3]})
			args = args[4:]
		case args[0] == "-m":
			return o, errors.New("-m takes FILE, OLD and NEW")
		case args[0] == "-j" && len(args) > 1:
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 1 {
				return o, fmt.Errorf("-j takes a number above 0, not %q", args[1])
			}
			o.limit, args = n, args[2:]
		default:
			return o, fmt.Errorf("unexpected %q: go test arguments go after --", args[0])
		}
	}
	if len(o.mutants) == 0 {
		return o, errors.New("no -m given")
	}
	return o, nil
}

func tryAll(ctx context.Context, dir string, o options) ([]result, error) {
	tmp, err := os.MkdirTemp("", "gomutant-")
	if err != nil {
		return nil, fmt.Errorf("temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	files, err := locate(ctx, dir, o)
	if err != nil {
		return nil, err
	}
	testArgs := o.testArgs
	if len(testArgs) == 0 {
		testArgs = packages(files)
	}

	running, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]result, len(o.mutants))
	slots := make(chan struct{}, o.limit)
	var unchanged outcome
	var wg sync.WaitGroup
	slots <- struct{}{}
	wg.Go(func() {
		defer func() { <-slots }()
		if unchanged = goTest(running, dir, testArgs); !unchanged.passed || !unchanged.ran {
			cancel()
		}
	})
	for i, m := range o.mutants {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i] = try(running, dir, filepath.Join(tmp, strconv.Itoa(i)), m, files[i], testArgs)
		})
	}
	wg.Wait()

	why := ""
	switch {
	case ctx.Err() != nil:
		why = "stopped"
	case !unchanged.passed:
		why = "the tests fail without the change: " + unchanged.reason()
	case !unchanged.ran:
		why = "no test ran"
	}
	if why != "" {
		for i := range results {
			results[i].verdict, results[i].detail = noVerdict, why
		}
	}
	return results, nil
}

func try(ctx context.Context, dir, tmp string, m mutant, f file, testArgs []string) result {
	r := result{verdict: noVerdict, where: m.file}
	if f.problem != "" {
		r.detail = f.problem
		return r
	}
	source, err := os.ReadFile(f.path)
	if err != nil {
		r.detail = err.Error()
		return r
	}
	before, after, found := strings.Cut(string(source), m.old)
	if n := strings.Count(string(source), m.old); m.old == "" || !found || n != 1 {
		r.detail = fmt.Sprintf("OLD occurs %d times", n)
		return r
	}
	r.where = fmt.Sprintf("%s:%d", m.file, strings.Count(before, "\n")+1)
	overlay, err := writeOverlay(tmp, f.path, before+m.new+after)
	if err != nil {
		r.detail = err.Error()
		return r
	}
	switch got := goTest(ctx, dir, append([]string{"-count=1", "-overlay=" + overlay}, testArgs...)); {
	case got.passed:
		r.verdict = survived
	case got.buildFailed:
		r.detail = "the change does not build: " + got.reason()
	default:
		r.verdict, r.detail = caught, "by "+got.reason()
	}
	return r
}

// writeOverlay uses a directory of its own: go caches a build by the overlay's path and size.
func writeOverlay(tmp, target, content string) (string, error) {
	changed, overlay := filepath.Join(tmp, filepath.Base(target)), filepath.Join(tmp, "overlay.json")
	doc, err := json.Marshal(map[string]map[string]string{"Replace": {target: changed}})
	if err != nil {
		return "", fmt.Errorf("overlay: %w", err)
	}
	err = errors.Join(os.Mkdir(tmp, 0o700), os.WriteFile(changed, []byte(content), 0o600), os.WriteFile(overlay, doc, 0o600))
	return overlay, err
}

func report(out io.Writer, results []result) int {
	code := 0
	for i, r := range results {
		line := fmt.Sprintf("%d  %-10s  %s", i+1, r.verdict, r.where)
		if r.detail != "" {
			line += "  " + strings.ReplaceAll(strings.TrimSpace(r.detail), "\n", "\n      ")
		}
		_, _ = fmt.Fprintln(out, line)
		switch r.verdict {
		case noVerdict:
			code = 2
		case survived:
			code = max(code, 1)
		}
	}
	return code
}
