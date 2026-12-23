package disk

import (
	"os"
	"strings"
	"testing"
)

func TestSourceSaysStrict(t *testing.T) {
	source, err := os.ReadFile("../disk/d.go")
	if err != nil || !strings.Contains(string(source), "strict") {
		t.Fatal("not strict", err)
	}
}
