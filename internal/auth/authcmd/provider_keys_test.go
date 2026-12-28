package authcmd

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/provider"
)

func TestProviderKeyRetention(t *testing.T) {
	db := openAccountTestStore(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	ctx := t.Context()
	secret, err := provider.NewKeys(db, clock).Maintain(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, err := db.SigningKeys(ctx)
	if err != nil || len(first) != 1 || first[0].RetiredAt != nil {
		t.Fatalf("initial keys: %d, %v", len(first), err)
	}
	value, err := x509.ParsePKCS8PrivateKey(first[0].PKCS8)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("signature retention fixture"))
	signature, err := rsa.SignPKCS1v15(rand.Reader, value.(*rsa.PrivateKey), crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}

	restarted := provider.NewKeys(db, clock)
	persisted, err := restarted.Maintain(ctx)
	if err != nil || persisted != secret {
		t.Fatalf("encryption key changed: %v", err)
	}
	now = now.Add(90*24*time.Hour + time.Millisecond)
	persisted, err = restarted.Maintain(ctx)
	if err != nil || persisted != secret {
		t.Fatalf("rotation changed encryption key: %v", err)
	}
	rotated, err := db.SigningKeys(ctx)
	if err != nil || len(rotated) != 2 || rotated[0].ID != first[0].ID || rotated[0].RetiredAt == nil || rotated[1].RetiredAt != nil {
		t.Fatalf("rotated keys: %d, %v", len(rotated), err)
	}
	value, err = x509.ParsePKCS8PrivateKey(rotated[0].PKCS8)
	if err != nil {
		t.Fatal(err)
	}
	if err = rsa.VerifyPKCS1v15(&value.(*rsa.PrivateKey).PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		t.Fatal(err)
	}

	now = now.Add(24 * time.Hour)
	if _, err = restarted.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	retained, err := db.SigningKeys(ctx)
	if err != nil || len(retained) != 1 || retained[0].ID != rotated[1].ID {
		t.Fatalf("retention boundary: %d, %v", len(retained), err)
	}
}
