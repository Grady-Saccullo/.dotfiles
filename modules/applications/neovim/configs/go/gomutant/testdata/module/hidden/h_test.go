package hidden

import (
	"os"
	"testing"
)

func TestRuleIsStrict(t *testing.T) {
	if rule, err := os.ReadFile(".rules/r.txt"); err != nil || string(rule) != "strict\n" {
		t.Fatal("not strict", err)
	}
}
