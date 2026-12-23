package m

import (
	"os"
	"testing"
)

func TestAdd(t *testing.T) {
	t.Run("small", func(t *testing.T) {
		if Add(1, 2) != 3 {
			t.Fatal("add")
		}
	})
}

func TestLimit(t *testing.T) {
	if Limit != 10 {
		t.Fatal(Limit)
	}
}

func TestSignOfPositive(t *testing.T) {
	if Sign(2) != 1 {
		t.Fatal("sign")
	}
}

// TestCounted leaves a mark beside the module for each time it runs.
func TestCounted(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(dir+"-marks", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _ = f.WriteString("x")
}
