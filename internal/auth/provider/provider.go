package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/zitadel/oidc/v3/pkg/op"

	"go.xchunk.org/vela/internal/auth/account"
)

// Options is the validated configuration of the single relying party.
type Options struct {
	Logger                                      *slog.Logger
	Issuer, ClientID, ClientSecret, RedirectURI string
	Insecure                                    bool
	Idle                                        time.Duration
}

type repository interface {
	KeyRepository
	grantRepository
	account.AuthRequestRepository
}

// Routes limits the pinned provider's public HTTP surface.
type Routes struct {
	options   Options
	storage   *storage
	provider  http.Handler
	discovery http.Handler
}

// New initializes keys and configures the pinned OIDC provider.
func New(ctx context.Context, opts Options, repo repository, now func() time.Time) (*Routes, error) {
	keys := NewKeys(repo, now)
	secret, err := keys.Maintain(ctx)
	if err != nil {
		return nil, err
	}
	backend := &storage{Keys: keys, repo: repo, requests: account.NewAuthRequests(repo, now, opts.Idle),
		client: newClient(opts.ClientID, opts.RedirectURI, opts.ClientSecret, opts.Insecure), idle: opts.Idle, logger: opts.Logger}
	options := []op.Option{op.WithCORSOptions(nil), op.WithCustomEndpoints(
		op.NewEndpoint("/authorize"), op.NewEndpoint("/token"), op.NewEndpoint("/userinfo"),
		op.NewEndpoint("/revoke"), op.NewEndpoint("/logout"), op.NewEndpoint("/jwks"))}
	if opts.Insecure {
		options = append(options, op.WithAllowInsecure())
	}
	instance, err := op.NewProvider(&op.Config{CryptoKey: secret, CodeMethodS256: true,
		SupportedScopes: []string{"openid", "profile"}, AuthorizationResponseIssParameterSupported: true}, backend, op.StaticIssuer(opts.Issuer), options...)
	if err != nil {
		return nil, fmt.Errorf("configure OIDC provider: %w", err)
	}
	return &Routes{options: opts, storage: backend, provider: instance, discovery: Discovery(opts.Issuer)}, nil
}

// MaintainKeys rotates provider keys when due.
func (rt *Routes) MaintainKeys(ctx context.Context) error {
	_, err := rt.storage.Maintain(ctx)
	return err
}

// Serve forwards only supported protocol routes; expired renders the shared browser error.
func (rt *Routes) Serve(w http.ResponseWriter, r *http.Request, expired func(http.ResponseWriter)) {
	method := http.MethodGet
	switch r.URL.Path {
	case "/token", "/revoke":
		method = http.MethodPost
	case "/authorize", "/authorize/callback", "/userinfo", "/jwks", "/.well-known/openid-configuration":
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		rt.discovery.ServeHTTP(w, r)
		return
	case "/authorize", "/authorize/callback":
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || !uniqueValues(query) {
			if r.URL.Path == "/authorize/callback" {
				expired(w)
			} else {
				protocolError(w, "invalid_request")
			}
			return
		}
		binding := rt.binding(r)
		if r.URL.Path == "/authorize" {
			if query.Get("redirect_uri") != rt.options.RedirectURI || query.Get("client_id") != rt.options.ClientID ||
				query.Get("response_type") != "code" || query.Has("request") || query.Has("request_uri") {
				protocolError(w, "invalid_request")
				return
			}
			if binding == "" {
				binding = account.NewBinding()
				http.SetCookie(w, &http.Cookie{Name: rt.bindingName(), Value: binding, Path: "/", // #nosec G124 -- explicit loopback development mode may disable Secure
					HttpOnly: true, Secure: !rt.options.Insecure, SameSite: http.SameSiteLaxMode})
			}
		}
		r = r.WithContext(context.WithValue(r.Context(), bindingKey{}, binding))
		if r.URL.Path == "/authorize/callback" {
			request, err := rt.storage.AuthRequestByID(r.Context(), query.Get("id"))
			if err != nil || !request.Done() {
				expired(w)
				return
			}
		}
	case "/token", "/revoke":
		if !parseProtocolForm(w, r) {
			return
		}
		if r.URL.Path == "/token" && r.PostForm.Get("grant_type") != "authorization_code" {
			protocolError(w, "unsupported_grant_type")
			return
		}
		if _, _, ok := r.BasicAuth(); !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="vela-auth"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	case "/userinfo":
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if r.URL.RawQuery != "" || len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") || token == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	rt.provider.ServeHTTP(w, r)
}

func (rt *Routes) bindingName() string {
	if rt.options.Insecure {
		return "vela_auth_flow"
	}
	return "__Host-vela_auth_flow"
}

func (rt *Routes) binding(r *http.Request) string {
	cookies := r.CookiesNamed(rt.bindingName())
	if len(cookies) == 1 && account.ValidBinding(cookies[0].Value) {
		return cookies[0].Value
	}
	return ""
}

func uniqueValues(values url.Values) bool {
	for _, list := range values {
		if len(list) != 1 {
			return false
		}
	}
	return true
}

func parseProtocolForm(w http.ResponseWriter, r *http.Request) bool {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" {
		protocolError(w, "invalid_request")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err = r.ParseForm(); err != nil || !uniqueValues(r.PostForm) ||
		r.PostForm.Has("client_id") || r.PostForm.Has("client_secret") || r.PostForm.Has("client_assertion") || r.PostForm.Has("client_assertion_type") {
		protocolError(w, "invalid_request")
		return false
	}
	return true
}

func protocolError(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

// AuthorizeDirectoryClient checks the configured client credentials for directory lookup.
func (rt *Routes) AuthorizeDirectoryClient(ctx context.Context, id, secret string) error {
	return rt.storage.AuthorizeClientIDSecret(ctx, id, secret)
}
