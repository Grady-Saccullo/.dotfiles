package dies

import "testing"

func TestDies(t *testing.T) { panic("always") }

func TestOne(t *testing.T) {
	if One() != 1 {
		t.Fatal()
	}
}
