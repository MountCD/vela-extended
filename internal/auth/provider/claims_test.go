package provider

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type claimsStorage struct {
	op.Storage
	key signingKey
}

func (s claimsStorage) SigningKey(context.Context) (op.SigningKey, error) { return s.key, nil }

type claimsRequest struct{ authTime time.Time }

func (r claimsRequest) GetAMR() []string       { return []string{"pwd"} }
func (r claimsRequest) GetAudience() []string  { return nil }
func (r claimsRequest) GetAuthTime() time.Time { return r.authTime }
func (r claimsRequest) GetClientID() string    { return "vela" }
func (r claimsRequest) GetScopes() []string    { return nil }
func (r claimsRequest) GetSubject() string     { return "fixture-user" }

func TestPinnedProviderClaims(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const code = "fixture-code"
	const secret = "fixture client secret"
	registered := newClient("vela", "https://files.example.com/_vela/auth/callback", secret, false)
	if err := registered.checkSecret(secret); err != nil {
		t.Fatal("configured client secret rejected")
	}
	if err := registered.checkSecret("incorrect"); err == nil {
		t.Fatal("incorrect client secret accepted")
	}
	token, err := op.CreateIDToken(t.Context(), "https://auth.example.com", claimsRequest{authTime: time.Now()},
		5*time.Minute, "", code, claimsStorage{key: signingKey{id: "fixture-key", private: private}}, registered)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := signed.Verify(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	var claims oidc.IDTokenClaims
	if err = json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	expected, err := oidc.ClaimHash(code, jose.RS256)
	if err != nil || claims.ClientID != "vela" || claims.CodeHash != expected {
		t.Fatalf("signed token disagrees with the documented client_id and c_hash: %v", err)
	}
}
