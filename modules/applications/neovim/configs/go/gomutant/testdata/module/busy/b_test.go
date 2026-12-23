package busy

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestSlowerLater is quick only the first time, as tests are before the computer gets busy.
func TestSlowerLater(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	ran := filepath.Dir(dir) + "-ran"
	if _, err := os.Stat(ran); err == nil {
		time.Sleep(4 * time.Second)
	}
	if err := os.WriteFile(ran, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	One()
}
