package labelcrash

import (
	"runtime/pprof"
	"strings"
	"testing"
)

// TestNoLabels ends all the tests while gomutant records what they reach, which takes a label.
func TestNoLabels(t *testing.T) {
	var profile strings.Builder
	if err := pprof.Lookup("goroutine").WriteTo(&profile, 1); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(profile.String(), "labels:") {
		panic("a label")
	}
}

func TestTwo(t *testing.T) {
	if Two() != 2 {
		t.Fatal(Two())
	}
}
