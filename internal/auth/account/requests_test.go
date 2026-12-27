package account

import (
	"strings"
	"testing"
)

func TestValidBinding(t *testing.T) {
	if !ValidBinding(NewBinding()) {
		t.Fatal("generated cookie did not validate")
	}
	for _, invalid := range []string{"", strings.Repeat("A", 42) + "\n", strings.Repeat("A", 42) + "=", strings.Repeat("A", 42) + "B"} {
		if ValidBinding(invalid) {
			t.Fatalf("accepted noncanonical binding %q", invalid)
		}
	}
}
