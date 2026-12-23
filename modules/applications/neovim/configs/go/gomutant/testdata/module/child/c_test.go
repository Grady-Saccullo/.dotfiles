package child

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestHelperProcess(t *testing.T) {
	switch os.Getenv("HELPER") {
	case "1":
		fmt.Println(Reply())
	case "2":
		fmt.Println(Answer())
	}
}

func TestChildReplies(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), "HELPER=1")
	said, err := cmd.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(said), "pong\n") {
		t.Fatal(string(said), err)
	}
}

func TestChildWithAnEnvironmentOfItsOwn(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = []string{"HELPER=2"}
	said, err := cmd.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(said), "yes\n") {
		t.Fatal(string(said), err)
	}
}
