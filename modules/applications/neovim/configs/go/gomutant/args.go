package main

import (
	"slices"
	"strings"
)

// The flags of go test that take no value, so that what follows one is not taken for its value.
var switches = strings.Fields("a n race msan asan cover v work x json short failfast benchmem linkshared modcacherw trimpath artifacts fullpath c i")

type testFlag struct {
	name   string
	tokens []string
}

func (f testFlag) value() string {
	if _, value, joined := strings.Cut(f.tokens[0], "="); joined {
		return value
	}
	return strings.Join(f.tokens[1:], "")
}

// testArgs are the arguments of go test, taken apart.
type testArgs struct {
	flags    []testFlag
	packages []string
	binary   []string // -args and what follows it
}

func splitArgs(args []string) testArgs {
	var a testArgs
	for len(args) > 0 {
		if !strings.HasPrefix(args[0], "-") {
			a.packages, args = append(a.packages, args[0]), args[1:]
			continue
		}
		name, _, joined := strings.Cut(strings.TrimPrefix(strings.TrimLeft(args[0], "-"), "test."), "=")
		if name == "args" {
			a.binary = args
			break
		}
		n := 1
		if !joined && !slices.Contains(switches, name) && len(args) > 1 {
			n = 2
		}
		a.flags, args = append(a.flags, testFlag{name, args[:n]}), args[n:]
	}
	return a
}

func (a testArgs) value(name string) string {
	for _, f := range slices.Backward(a.flags) {
		if f.name == name {
			return f.value()
		}
	}
	return ""
}

func (a testArgs) has(name string) bool {
	return slices.ContainsFunc(a.flags, func(f testFlag) bool { return f.name == name })
}

// tokens gives the flags as they came, without the one named.
func (a testArgs) tokens(without string) []string {
	var out []string
	for _, f := range a.flags {
		if f.name != without {
			out = append(out, f.tokens...)
		}
	}
	return out
}
