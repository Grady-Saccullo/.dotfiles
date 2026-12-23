package shared

import "testing"

func TestFirstToAsk(t *testing.T) {
	if Double(1) != 2 || Table()[0] != 1 {
		t.Fatal("first")
	}
}

func TestSecondToAsk(t *testing.T) {
	if Double(20) != 40 || Table()[1] != 2 {
		t.Fatal("second")
	}
}
