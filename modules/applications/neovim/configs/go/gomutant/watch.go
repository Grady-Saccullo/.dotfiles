package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// watch reads the events of go test as they come, to see a test that hangs. go's own time
// limit is for all the tests of a package, so among many tests it comes late.
type watch struct {
	mu      sync.Mutex
	printed bytes.Buffer
	read    int                             // how much of printed has been looked at
	since   map[string]map[string]time.Time // by package, the tests that are not over; zero while one waits
	hung    map[string][]string
	after   time.Duration // the longest that one of those had run
}

func newWatch() *watch {
	return &watch{since: map[string]map[string]time.Time{}, hung: map[string][]string{}}
}

func (w *watch) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.printed.Write(p)
	for {
		rest := w.printed.Bytes()[w.read:]
		end := bytes.IndexByte(rest, '\n')
		if end < 0 {
			return len(p), nil
		}
		w.read += end + 1
		w.see(rest[:end])
	}
}

func (w *watch) see(line []byte) {
	var e struct{ Action, Package, Test string }
	if bytes.Contains(line, []byte(`"Action":"output"`)) || json.Unmarshal(line, &e) != nil || e.Test == "" {
		return
	}
	tests := w.since[e.Package]
	if tests == nil {
		tests = map[string]time.Time{}
		w.since[e.Package] = tests
	}
	switch e.Action {
	case "run", "cont":
		tests[e.Test] = time.Now()
	case "pause":
		tests[e.Test] = time.Time{}
	case "pass", "fail", "skip":
		delete(tests, e.Test)
	}
	for around := range tests {
		if strings.HasPrefix(e.Test, around+"/") {
			tests[around] = time.Now() // it got further
		}
	}
}

// stuck tells whether a test has run past its time. One with subtests that are not over is not.
func (w *watch) stuck(patience func(pkg, test string) time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for pkg, running := range w.since {
		names := slices.Sorted(maps.Keys(running))
		for _, name := range names {
			if running[name].IsZero() {
				continue
			}
			inner := func(other string) bool { return strings.HasPrefix(other, name+"/") }
			if ran := time.Since(running[name]); ran > patience(pkg, name) && !slices.ContainsFunc(names, inner) {
				w.hung[pkg], w.after = append(w.hung[pkg], name), max(w.after, ran.Round(time.Second))
			}
		}
	}
	return len(w.hung) > 0
}

// guard stops the tests once one of them is stuck.
func (w *watch) guard(ctx context.Context, stop func(), patience func(pkg, test string) time.Duration) {
	for tick := time.NewTicker(200 * time.Millisecond); ; {
		select {
		case <-ctx.Done():
			tick.Stop()
			return
		case <-tick.C:
			if w.stuck(patience) {
				tick.Stop()
				stop()
				return
			}
		}
	}
}
