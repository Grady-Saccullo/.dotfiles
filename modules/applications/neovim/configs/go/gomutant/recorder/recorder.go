// Package recorder records which points of the code each test reaches. gomutant adds what is
// below to a file of the package it asks about, since tests may look for every file go lists.
// So all its names are its own, and it uses the standard library alone.
package recorder

import (
	gomutantos "os"
	gomutantruntime "runtime"
	gomutantstrconv "strconv"
	gomutantstrings "strings"
	gomutantsync "sync"
	gomutantatomic "sync/atomic"
	gomutantsyscall "syscall"
	gomutantunsafe "unsafe"
)

type gomutantTest struct {
	over    gomutantatomic.Bool
	reached []gomutantatomic.Uint32
}

var (
	gomutantTests gomutantsync.Map // the label of a test's goroutines, which the ones they start inherit, to its *gomutantTest

	// The process and the folder of the test binary that go started.
	gomutantPid, gomutantDir, _ = gomutantstrings.Cut(gomutantos.Getenv("GOMUTANT_TEST"), ":")
	gomutantDirect              = gomutantPid == gomutantstrconv.Itoa(gomutantos.Getpid()) // not a process that a test started

	gomutantUnnamed, gomutantFailed = gomutantOpen(gomutantDir, "")
)

//go:linkname gomutantLabel runtime/pprof.runtime_getProfLabel
func gomutantLabel() gomutantunsafe.Pointer

// gomutantOpen gives a mark for each point. They are a file in memory, so setting one takes
// no time that could change how the tests run, and a process that dies leaves them behind.
func gomutantOpen(where, name string) ([]gomutantatomic.Uint32, error) {
	f, err := gomutantos.CreateTemp(gomutantOut, "")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size := 4 * gomutantPoints
	if _, err := f.WriteString(gomutantstrings.Repeat("\x00", size) + where + "\t" + name); err != nil {
		return nil, err
	}
	marks, err := gomutantsyscall.Mmap(int(f.Fd()), 0, size, gomutantsyscall.PROT_READ|gomutantsyscall.PROT_WRITE, gomutantsyscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return gomutantunsafe.Slice((*gomutantatomic.Uint32)(gomutantunsafe.Pointer(&marks[0])), gomutantPoints), nil
}

// gomutantMark has what the goroutine reaches count as the test's. It has a label by then.
func gomutantMark(pkg string, t interface {
	Name() string
	Cleanup(func())
}) {
	if !gomutantDirect {
		return
	}
	reached, err := gomutantOpen(pkg, t.Name())
	if err != nil {
		panic(err)
	}
	x := &gomutantTest{reached: reached}
	gomutantTests.Store(gomutantLabel(), x)
	t.Cleanup(func() { x.over.Store(true) })
}

// gomutantReached records the test that comes to a point, or no name when the code there
// serves more tests than the one that runs it.
func gomutantReached(point int) {
	if gomutantFailed != nil {
		panic(gomutantFailed)
	}
	if gomutantUnnamed[point].Load() != 0 {
		return
	}
	if found, ok := gomutantTests.Load(gomutantLabel()); ok {
		x := found.(*gomutantTest)
		if !x.over.Load() && (x.reached[point].Load() != 0 || !gomutantInsideOnce()) {
			x.reached[point].Store(1)
			return
		}
	}
	gomutantUnnamed[point].Store(1)
}

// gomutantInsideOnce tells whether the result is kept for whoever asks next.
func gomutantInsideOnce() bool {
	pcs := make([]uintptr, 256)
	frames := gomutantruntime.CallersFrames(pcs[:gomutantruntime.Callers(3, pcs)])
	for {
		frame, more := frames.Next()
		if frame.Function == "sync.(*Once).doSlow" {
			return true
		}
		if !more {
			return false
		}
	}
}
