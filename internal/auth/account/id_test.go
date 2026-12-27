package account

import (
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"
)

func TestIDsUseInjectedTimeAndLowercase(t *testing.T) {
	now := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, raw := range []string{newID(now), New(nil, func() time.Time { return now }).newFullSession("user", "", now).ID} {
		id, err := ulid.ParseStrict(raw)
		if err != nil || id.Time() != ulid.Timestamp(now) || raw != strings.ToLower(raw) {
			t.Fatalf("unexpected ID %q: %v", raw, err)
		}
	}
}
