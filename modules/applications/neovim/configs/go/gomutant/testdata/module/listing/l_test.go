package listing

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestEverySourceIsThere(t *testing.T) {
	listed, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{$dir := .Dir}}{{range .GoFiles}}{{$dir}}/{{.}}\n{{end}}{{end}}", ".").Output()
	if err != nil || Add(1, 1) != 2 {
		t.Fatal(err)
	}
	for _, path := range strings.Fields(string(listed)) {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
}
