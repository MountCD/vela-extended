package provider

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/url"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type client struct {
	id, redirect string
	secret       [32]byte
	insecure     bool
}

func newClient(id, redirect, secret string, insecure bool) client {
	return client{id: id, redirect: redirect, secret: sha256.Sum256([]byte(secret)), insecure: insecure}
}

func (c client) checkSecret(presented string) error {
	digest := sha256.Sum256([]byte(presented))
	if subtle.ConstantTimeCompare(c.secret[:], digest[:]) != 1 {
		return errors.New("invalid client credentials")
	}
	return nil
}

func (c client) GetID() string                     { return c.id }
func (c client) RedirectURIs() []string            { return []string{c.redirect} }
func (client) PostLogoutRedirectURIs() []string    { return nil }
func (client) ApplicationType() op.ApplicationType { return op.ApplicationTypeWeb }
func (client) AuthMethod() oidc.AuthMethod         { return oidc.AuthMethodBasic }
func (client) ResponseTypes() []oidc.ResponseType  { return []oidc.ResponseType{oidc.ResponseTypeCode} }
func (client) GrantTypes() []oidc.GrantType        { return []oidc.GrantType{oidc.GrantTypeCode} }
func (client) LoginURL(id string) string           { return "/login?request=" + url.QueryEscape(id) }
func (client) AccessTokenType() op.AccessTokenType { return op.AccessTokenTypeBearer }
func (client) IDTokenLifetime() time.Duration      { return 5 * time.Minute }
func (c client) DevMode() bool                     { return c.insecure }

//revive:disable-next-line:var-naming Required by the pinned provider interface.
func (client) RestrictAdditionalIdTokenScopes() func([]string) []string     { return supportedScopes }
func (client) RestrictAdditionalAccessTokenScopes() func([]string) []string { return supportedScopes }
func (client) IsScopeAllowed(scope string) bool {
	return scope == oidc.ScopeOpenID || scope == oidc.ScopeProfile
}
func (client) IDTokenUserinfoClaimsAssertion() bool { return true }
func (client) ClockSkew() time.Duration             { return 0 }

func supportedScopes(scopes []string) []string {
	var accepted []string
	for _, scope := range scopes {
		if (client{}).IsScopeAllowed(scope) {
			accepted = append(accepted, scope)
		}
	}
	return accepted
}

var _ op.Client = client{}
