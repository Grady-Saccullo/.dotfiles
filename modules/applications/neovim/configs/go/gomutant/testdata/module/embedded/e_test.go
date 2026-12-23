package embedded

import "testing"

func TestQuery(t *testing.T) {
	if Query != "select 1\n" {
		t.Fatal(Query)
	}
}
