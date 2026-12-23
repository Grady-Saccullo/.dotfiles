package source

import (
	"strings"
	"testing"
)

func TestPart(t *testing.T) {
	if !strings.Contains(Part, "return 1") {
		t.Fatal(Part)
	}
}
