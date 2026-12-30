package account

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPasswordRules(t *testing.T) {
	for _, tc := range []struct {
		password, username string
		valid              bool
	}{
		{"abcdefghijklmné", "", true},
		{"abcdefghijklmé", "", false},
		{"abcdabcdabcdabc", "", false},
		{"abcdeabcdeabcde", "", true},
		{"AbcdeAbcdeAbcde", "abcdeabcdeabcde", false},
		{"abcdef" + strings.Repeat("x", 1018), "", true},
		{"abcdef" + strings.Repeat("x", 1019), "", false},
		{"abcdefghijklmno\xff", "", false},
	} {
		if err := CheckNew(tc.password, tc.username); (err == nil) != tc.valid {
			t.Errorf("password length %d: unexpected result %v", len(tc.password), err)
		}
	}
}

func TestPasswordNormalizationAndMalformedHash(t *testing.T) {
	ctx := context.Background()
	hasher := Hasher{}
	encoded, err := hasher.Hash(ctx, "abcdefghijklmné")
	if err != nil {
		t.Fatal(err)
	}
	if ok, outdated, err := hasher.Verify(ctx, "abcdefghijklmne\u0301", encoded); !ok || outdated || err != nil {
		t.Fatalf("Verify = %v, %v, %v", ok, outdated, err)
	}
	for _, malformed := range []string{"", strings.Replace(encoded, "m=65536", "m=99999999", 1)} {
		if ok, _, err := hasher.Verify(ctx, "abcdefghijklmné", malformed); ok || err != nil {
			t.Fatalf("malformed hash: Verify = %v, %v", ok, err)
		}
	}
}

func TestHasherCanceledQueue(t *testing.T) {
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
		defer func() { <-hashSlots }()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Hasher{}).Hash(ctx, "valid input"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Hash = %v", err)
	}
}

func TestPasswordPHCVectors(t *testing.T) {
	for _, tc := range []struct {
		encoded  string
		outdated bool
	}{
		{passwordPrefix + "MDEyMzQ1Njc4OWFiY2RlZg$uKZLaN6muIyoyIYr5waqw3y+zaDbe9aLSPj6Ln/rbz4", false},
		{"$argon2id$v=19$m=32768,t=2,p=1$MDEyMzQ1Njc4OWFiY2RlZg$b2kA8UMgA4T/bbfPJdo2ijZ5mdt7yIteLAhcIb5Rdp8", true},
	} {
		if ok, outdated, err := (Hasher{}).Verify(t.Context(), "password", tc.encoded); !ok || outdated != tc.outdated || err != nil {
			t.Fatalf("Verify = %v, %v, %v", ok, outdated, err)
		}
	}
}

func TestHasherBoundsConcurrentWork(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 10)
	release := make(chan struct{})
	done := make(chan error, 10)
	for range 10 {
		go func() {
			_, err := withHashSlot(ctx, func() []byte {
				started <- struct{}{}
				<-release
				return nil
			})
			done <- err
		}()
	}
	for range 4 {
		<-started
	}
	cancel()
	// The four admitted jobs still hold their slots until release.
	for range 6 {
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("queued hash: %v", err)
			}
		case <-started:
			close(release)
			t.Fatal("more than four hashes started")
		}
	}
	close(release)
	for range 4 {
		if err := <-done; err != nil {
			t.Errorf("admitted hash: %v", err)
		}
	}
}
