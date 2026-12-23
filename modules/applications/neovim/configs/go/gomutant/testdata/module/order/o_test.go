package order

import "testing"

func TestAPrepare(t *testing.T) { Prepare() }

func TestBReady(t *testing.T) {
	if !Ready() {
		t.Fatal("needs TestAPrepare first")
	}
}
