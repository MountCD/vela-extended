package provider

import (
	"context"
	"crypto/rsa"
	"errors"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type signingKey struct {
	id      string
	private *rsa.PrivateKey
}

func (k signingKey) ID() string                                  { return k.id }
func (k signingKey) Key() any                                    { return k.private }
func (k signingKey) SignatureAlgorithm() jose.SignatureAlgorithm { return jose.RS256 }

type verificationKey struct {
	id     string
	public *rsa.PublicKey
}

func (k verificationKey) ID() string                         { return k.id }
func (k verificationKey) Key() any                           { return k.public }
func (k verificationKey) Algorithm() jose.SignatureAlgorithm { return jose.RS256 }
func (k verificationKey) Use() string                        { return "sig" }

// SigningKey returns the currently active signing key.
func (k *Keys) SigningKey(ctx context.Context) (op.SigningKey, error) {
	keys, err := k.repo.SigningKeys(ctx)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if key.RetiredAt == nil {
			private, err := parseSigningKey(key)
			if err != nil {
				return nil, err
			}
			return signingKey{id: key.ID, private: private}, nil
		}
	}
	return nil, errors.New("no active provider signing key")
}

// SignatureAlgorithms returns the provider signing algorithm.
func (*Keys) SignatureAlgorithms(context.Context) ([]jose.SignatureAlgorithm, error) {
	return []jose.SignatureAlgorithm{jose.RS256}, nil
}

// KeySet returns only the public parts of active and recently retired keys.
func (k *Keys) KeySet(ctx context.Context) ([]op.Key, error) {
	keys, err := k.repo.SigningKeys(ctx)
	if err != nil {
		return nil, err
	}
	cutoff := k.now().Add(-retentionAge).UnixMilli()
	public := make([]op.Key, 0, len(keys))
	for _, key := range keys {
		if key.RetiredAt != nil && *key.RetiredAt <= cutoff {
			continue
		}
		private, err := parseSigningKey(key)
		if err != nil {
			return nil, err
		}
		public = append(public, verificationKey{id: key.ID, public: &private.PublicKey})
	}
	return public, nil
}
