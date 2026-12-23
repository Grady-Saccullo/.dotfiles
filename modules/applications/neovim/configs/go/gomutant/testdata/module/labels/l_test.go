package labels

import (
	"runtime/pprof"
	"strings"
	"testing"
)

// TestNoLabels fails while gomutant records what it reaches, which takes a label.
func TestNoLabels(t *testing.T) {
	var profile strings.Builder
	if err := pprof.Lookup("goroutine").WriteTo(&profile, 1); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(profile.String(), "labels:") || One() != 1 {
		t.Fatal(One())
	}
}
