package broken

import "testing"

func TestOne(t *testing.T) { t.Fatal("always", One()) }

func TestTwo(t *testing.T) {
	if Two() != 2 {
		t.Fatal("two")
	}
}
