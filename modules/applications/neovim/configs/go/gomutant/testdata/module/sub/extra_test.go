//go:build extra

package sub

import "testing"

func TestExtra(t *testing.T) {
	if extra != 1 {
		t.Fatal(extra)
	}
}
