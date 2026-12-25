package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"go.xchunk.org/vela/internal/service"
)

const callbackPath = "/_vela/auth/callback"

// OIDC binds browser flows to a single configured issuer. Tokens only live
// in server memory. Restarting velad requires a new sign-in.
type OIDC struct {
	issuer   string
	provider *oidc.Provider
	config   oauth2.Config
	mu       sync.Mutex
	pending  map[string]loginAttempt
	sessions map[string]accountSession
}

type loginAttempt struct {
	nonce, verifier string
	expires         time.Time
}

type accountSession struct {
	token   *oauth2.Token
	subject string
	expires time.Time
}

// NewOIDC loads issuer metadata before accepting browser requests.
func NewOIDC(ctx context.Context, issuer, client, secret, base string) (*OIDC, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err
	}
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	return &OIDC{issuer: issuer, provider: provider, config: oauth2.Config{
		ClientID: client, ClientSecret: secret, Endpoint: endpoint, RedirectURL: base + callbackPath,
		Scopes: []string{oidc.ScopeOpenID, "profile"},
	}, pending: make(map[string]loginAttempt), sessions: make(map[string]accountSession)}, nil
}

func browserSecret() string {
	var raw [32]byte
	rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request) {
	s.htmlHeaders(w.Header(), true)
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	client := s.opts.OIDC
	state := browserSecret()
	now := time.Now()
	attempt := loginAttempt{nonce: browserSecret(), verifier: oauth2.GenerateVerifier(), expires: now.Add(5 * time.Minute)}
	client.mu.Lock()
	for id, a := range client.pending {
		if now.After(a.expires) {
			delete(client.pending, id)
		}
	}
	if len(client.pending) >= 4096 {
		client.mu.Unlock()
		http.Error(w, "Try again later", http.StatusServiceUnavailable)
		return
	}
	client.pending[state] = attempt
	client.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "vela_oidc_state", Value: state, Path: callbackPath, HttpOnly: true, Secure: !s.opts.InsecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: 300}) // #nosec G124 -- insecure cookies are explicitly enabled only in development.
	dest := client.config.AuthCodeURL(state, oidc.Nonce(attempt.nonce), oauth2.S256ChallengeOption(attempt.verifier))
	http.Redirect(w, r, dest, http.StatusFound)
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	s.htmlHeaders(w.Header(), true)
	w.Header().Set("Referrer-Policy", "no-referrer")
	client := s.opts.OIDC
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie("vela_oidc_state")
	if r.Method != http.MethodGet || err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		http.Error(w, "Invalid login", http.StatusBadRequest)
		return
	}
	client.mu.Lock()
	attempt, ok := client.pending[state]
	delete(client.pending, state)
	client.mu.Unlock()
	if !ok || time.Now().After(attempt.expires) {
		http.Error(w, "Login expired", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	token, err := client.config.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(attempt.verifier))
	if err != nil {
		http.Error(w, "Login failed", http.StatusUnauthorized)
		return
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := client.provider.Verifier(&oidc.Config{ClientID: client.config.ClientID}).Verify(ctx, raw)
	if err != nil || id.Subject == "" || id.Nonce != attempt.nonce || token.AccessToken == "" || token.Expiry.IsZero() {
		http.Error(w, "Invalid identity", http.StatusUnauthorized)
		return
	}
	session := accountSession{subject: id.Subject, token: token, expires: token.Expiry}
	principal, err := s.accountPrincipal(ctx, session)
	if err != nil {
		http.Error(w, "Account unavailable", http.StatusServiceUnavailable)
		return
	}
	key := browserSecret()
	client.mu.Lock()
	for id, entry := range client.sessions {
		if time.Now().After(entry.expires) {
			delete(client.sessions, id)
		}
	}
	delete(client.sessions, s.cookieValue(r))
	client.sessions[key] = session
	client.mu.Unlock()
	s.setSessionCookie(w, key, int(time.Until(session.expires).Seconds()))
	http.Redirect(w, r, folderURL(principal.Prefix), http.StatusSeeOther) // #nosec G710 -- local path with escaped query and validated segments.
}

func (s *Server) accountPrincipal(ctx context.Context, session accountSession) (service.Principal, error) {
	client := s.opts.OIDC
	if time.Now().After(session.expires) {
		return service.Principal{}, service.ErrUnauthorized
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	user, err := client.provider.UserInfo(ctx, oauth2.StaticTokenSource(session.token))
	if err != nil || user.Subject != session.subject {
		return service.Principal{}, service.ErrUnauthorized
	}
	var claims struct {
		Username string `json:"preferred_username"`
	}
	if err = user.Claims(&claims); err != nil || claims.Username == "" {
		return service.Principal{}, errors.New("missing username")
	}
	return s.svc.Account(ctx, client.issuer, session.subject, claims.Username)
}

func (s *Server) oidcSession(r *http.Request, id string) *service.Principal {
	client := s.opts.OIDC
	client.mu.Lock()
	session, ok := client.sessions[id]
	client.mu.Unlock()
	if !ok {
		return nil
	}
	principal, err := s.accountPrincipal(r.Context(), session)
	if err != nil {
		return nil
	}
	return &principal
}

func (s *Server) oidcLogout(r *http.Request, id string) {
	client := s.opts.OIDC
	client.mu.Lock()
	session, ok := client.sessions[id]
	delete(client.sessions, id)
	client.mu.Unlock()
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, client.issuer+"/logout", nil)
	if err != nil {
		return
	}
	session.token.SetAuthHeader(req)
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}
