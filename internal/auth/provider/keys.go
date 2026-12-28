// Package provider adapts the Vela Auth store to OpenID Connect.
package provider

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

const rotationAge = 90 * 24 * time.Hour
const retentionAge = 24 * time.Hour

// KeyRepository persists signing keys and the provider encryption key.
type KeyRepository interface {
	SigningKeys(context.Context) ([]model.SigningKey, error)
	PrepareProviderKeys(context.Context, *model.SigningKey, []byte, int64, int64, int64) ([]byte, error)
}

// Keys manages provider signing keys using the injected clock.
type Keys struct {
	repo KeyRepository
	now  func() time.Time
}

// NewKeys constructs a signing-key manager.
func NewKeys(repo KeyRepository, now func() time.Time) *Keys {
	return &Keys{repo: repo, now: now}
}

// Maintain initializes or rotates keys, then returns the persistent encryption key.
func (k *Keys) Maintain(ctx context.Context) ([32]byte, error) {
	now := k.now()
	rotateBefore := now.Add(-rotationAge).UnixMilli()
	keys, err := k.repo.SigningKeys(ctx)
	if err != nil {
		return [32]byte{}, err
	}
	needed := true
	for _, key := range keys {
		if key.RetiredAt == nil && key.CreatedAt >= rotateBefore {
			if _, err := parseSigningKey(key); err != nil {
				return [32]byte{}, err
			}
			needed = false
		}
	}
	var replacement *model.SigningKey
	if needed {
		private, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return [32]byte{}, fmt.Errorf("generate provider signing key: %w", err)
		}
		encoded, err := x509.MarshalPKCS8PrivateKey(private)
		if err != nil {
			return [32]byte{}, fmt.Errorf("encode provider signing key: %w", err)
		}
		var id [16]byte
		rand.Read(id[:])
		replacement = &model.SigningKey{ID: hex.EncodeToString(id[:]), PKCS8: encoded, CreatedAt: now.UnixMilli()}
	}
	var secret [32]byte
	rand.Read(secret[:])
	persisted, err := k.repo.PrepareProviderKeys(ctx, replacement, secret[:], now.UnixMilli(), rotateBefore, now.Add(-retentionAge).UnixMilli())
	if err != nil {
		return [32]byte{}, err
	}
	if len(persisted) != len(secret) {
		return [32]byte{}, errors.New("invalid persisted provider encryption key length")
	}
	copy(secret[:], persisted)
	return secret, nil
}

func parseSigningKey(key model.SigningKey) (*rsa.PrivateKey, error) {
	decoded, err := x509.ParsePKCS8PrivateKey(key.PKCS8)
	if err != nil {
		return nil, errors.New("invalid persisted provider signing key encoding")
	}
	private, ok := decoded.(*rsa.PrivateKey)
	if !ok || private.N.BitLen() != 2048 {
		return nil, errors.New("invalid persisted provider signing key algorithm or size")
	}
	return private, nil
}
