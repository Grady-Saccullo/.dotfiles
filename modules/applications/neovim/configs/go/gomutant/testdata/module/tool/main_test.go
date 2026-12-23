package main

import (
	"os/exec"
	"testing"
)

func TestSaysHello(t *testing.T) {
	said, err := exec.Command("go", "run", ".").CombinedOutput()
	if err != nil || string(said) != "hello\n" {
		t.Fatal(string(said), err)
	}
}
