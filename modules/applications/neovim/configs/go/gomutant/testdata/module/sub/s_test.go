package sub_test

import (
	"testing"

	"m/sub"
)

func TestAdd(t *testing.T) {
	if sub.Add(1, 2) != 3 {
		t.Fatal("add")
	}
}
