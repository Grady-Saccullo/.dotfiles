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
	"time"
)

const usage = `usage: gomutant [go test arguments] <<'EOF'
path/to/file.go
<<<<<<< SEARCH
text that is in the file once
=======
what to put in its place
>>>>>>> REPLACE
EOF

Do the tests fail when the code changes like this? Each block is a change of its
own. Give any number: all are tried at once, each by the tests that reach it. The
working tree is never written. Without packages, the tests are those of the
packages the files are in. Use -p 1 when the tests share a port or a file.

caught      a test fails, so the tests cover the change
survived    no test reaches the change, or those that do all pass
no verdict  the change does not apply or build, or its tests fail without it

exit 0: all caught. 1: any survived. 2: any without a verdict.
`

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
	if standsIn(os.Args) {
		os.Exit(standIn(os.Args))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	kept, err := os.UserCacheDir()
	if err == nil {
		kept = filepath.Join(kept, "gomutant")
	}
	code := command{dir: ".", kept: kept, patience: leastPatience}.run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

type command struct {
	dir      string
	kept     string        // the folder for what later calls can use, or none
	patience time.Duration // how long a test that takes no time may run before it counts as stuck
}

func (c command) run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) == 1 && slices.Contains([]string{"-h", "-help", "--help"}, args[0]) {
		_, _ = io.WriteString(out, usage)
		return 0
	}
	a := splitArgs(args)
	changes, err := readChanges(in)
	if err == nil && a.has("overlay") {
		err = errors.New("-overlay is what gomutant makes the changes with, so it takes none")
	}
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "gomutant: %v\n\n%s", err, usage)
		return 2
	}
	r := reporter{out: out, counts: map[verdict]int{}}
	if err := c.tryAll(ctx, a, changes, r.report); err != nil {
		_, _ = fmt.Fprintf(errOut, "gomutant: %v\n", err)
		return 2
	}
	return r.close()
}

// reporter prints each verdict as it comes, so that a slow change holds none back.
type reporter struct {
	out    io.Writer
	mu     sync.Mutex
	counts map[verdict]int
}

func (r *reporter) report(i int, got result) {
	line := fmt.Sprintf("%d  %-10s  %s", i+1, got.verdict, got.where)
	if got.detail != "" {
		line += "  " + strings.ReplaceAll(strings.TrimSpace(got.detail), "\n", "\n      ")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counts[got.verdict]++
	_, _ = fmt.Fprintln(r.out, line)
}

func (r *reporter) close() int {
	var parts []string
	for _, v := range []verdict{caught, survived, noVerdict} {
		if n := r.counts[v]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, v))
		}
	}
	_, _ = fmt.Fprintln(r.out, strings.Join(parts, ", "))
	switch {
	case r.counts[noVerdict] > 0:
		return 2
	case r.counts[survived] > 0:
		return 1
	}
	return 0
}

func (c command) tryAll(ctx context.Context, a testArgs, changes []change, report func(int, result)) error {
	tmp, err := os.MkdirTemp("", "gomutant-")
	if err != nil {
		return fmt.Errorf("temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	b, err := newBench(ctx, c, tmp, a, changes)
	if err != nil {
		return err
	}
	if len(b.patterns) > 0 {
		if err := b.unchanged(ctx); err != nil && ctx.Err() == nil {
			return err
		}
		if ctx.Err() == nil {
			b.keep()
			defer b.keep() // with what trying the changes tells of the tests
		}
	}
	limit := max(2, runtime.NumCPU()/2)
	if n, err := strconv.Atoi(a.value("p")); err == nil && n > 0 {
		limit = n
	}
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := range b.edits {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			report(i, b.try(ctx, i))
		})
	}
	wg.Wait()
	return nil
}

// writeOverlay needs a folder of its own: go caches a build by the overlay's path and size.
func writeOverlay(folder string, files map[string]string) (string, error) {
	replace := map[string]string{}
	err := os.Mkdir(folder, 0o700)
	for target, content := range files {
		path := filepath.Join(folder, filepath.Base(target))
		if len(files) > 1 {
			path = filepath.Join(folder, strconv.Itoa(len(replace))+"-"+filepath.Base(target))
		}
		replace[target] = path
		err = errors.Join(err, os.WriteFile(path, []byte(content), 0o600))
	}
	doc, jsonErr := json.Marshal(map[string]map[string]string{"Replace": replace})
	overlay := filepath.Join(folder, "overlay.json")
	if err = errors.Join(err, jsonErr, os.WriteFile(overlay, doc, 0o600)); err != nil {
		return "", fmt.Errorf("overlay: %w", err)
	}
	return overlay, nil
}
