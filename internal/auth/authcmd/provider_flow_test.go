package authcmd

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/provider"
)

func TestProviderAuthorizationCodeFlow(t *testing.T) {
	h := newAuthWeb(t, false)
	h.now = time.Now().UTC()
	user, _, sessionToken := activateAccount(t, h.service, "alice")
	var providerTime atomic.Int64
	providerTime.Store(h.now.UnixMilli())
	redirectURI := clientOrigin + "/_vela/auth/callback"
	protocol, err := provider.New(t.Context(), provider.Options{Issuer: authOrigin, ClientID: "vela",
		ClientSecret: "fixture client secret", RedirectURI: redirectURI, Idle: 7 * 24 * time.Hour, Logger: slog.New(slog.NewJSONHandler(&h.log, nil))}, h.db, func() time.Time { return time.UnixMilli(providerTime.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	h.protocol = protocol.Serve
	h.attach(t)
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&h.log, &slog.HandlerOptions{ReplaceAttr: safeProviderLogAttr})))
	t.Cleanup(func() { slog.SetDefault(prior) })
	server := httptest.NewTLSServer(h.handler)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse(authOrigin)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	transport := client.Transport
	client.Transport = authTestTransport(func(r *http.Request) (*http.Response, error) {
		request := r.Clone(r.Context())
		request.URL.Scheme, request.URL.Host = target.Scheme, target.Host
		return transport.RoundTrip(request)
	})
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Jar, err = cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client.Jar.SetCookies(origin, []*http.Cookie{{Name: "__Host-vela_auth", Value: sessionToken, Secure: true, Path: "/"}})
	send := func(r *http.Request) *httptest.ResponseRecorder {
		t.Helper()
		r.RequestURI = ""
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		out := httptest.NewRecorder()
		for key, values := range res.Header {
			out.Header()[key] = values
		}
		out.WriteHeader(res.StatusCode)
		if _, err = io.Copy(out, res.Body); err != nil {
			t.Fatal(err)
		}
		return out
	}
	verifier := strings.Repeat("x", 44)
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {"vela"}, "redirect_uri": {redirectURI}, "response_type": {"code"}, "scope": {"openid profile"},
		"state": {"fixture-state"}, "nonce": {"fixture-nonce"}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	authorize := send(h.request(http.MethodGet, "/authorize?"+query.Encode(), nil))
	cookies := authorize.Result().Cookies()
	if authorize.Code != http.StatusFound || len(cookies) != 1 {
		t.Fatalf("authorization response: status %d, cookies %d", authorize.Code, len(cookies))
	}
	login := send(h.request(http.MethodGet, authorize.Header().Get("Location"), nil))
	if login.Code != http.StatusSeeOther {
		t.Fatalf("sign-in continuation: %d", login.Code)
	}
	locations := make(chan string, 2)
	for range 2 {
		go func() {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, authOrigin+"/authorize?"+query.Encode(), nil)
			if err != nil {
				locations <- ""
				return
			}
			res, err := client.Do(req)
			if err != nil {
				locations <- ""
				return
			}
			defer func() { _ = res.Body.Close() }()
			if res.StatusCode != http.StatusFound {
				locations <- ""
				return
			}
			locations <- res.Header.Get("Location")
		}()
	}
	first, second := <-locations, <-locations
	if first == "" || second == "" || first == second {
		t.Fatal("concurrent authorizations did not create two independent requests")
	}
	callbackPath := login.Header().Get("Location")
	wrong := h.send(h.request(http.MethodGet, "/login", nil)).Result().Cookies()[0]
	for _, binding := range [][]*http.Cookie{nil, {wrong}} {
		rejected := h.send(h.request(http.MethodGet, callbackPath, nil, binding...))
		if rejected.Code != http.StatusBadRequest || !strings.Contains(rejected.Body.String(), "This sign-in has expired") {
			t.Fatalf("callback with no matching browser binding: %d", rejected.Code)
		}
	}
	callback := send(h.request(http.MethodGet, login.Header().Get("Location"), nil))
	if callback.Code != http.StatusFound {
		t.Fatalf("callback: %d", callback.Code)
	}
	if otherTab := h.send(h.request(http.MethodGet, callbackPath, nil, cookies[0])); otherTab.Code != http.StatusBadRequest {
		t.Fatalf("a second tab received a new authorization response: %d", otherTab.Code)
	}
	redirect, err := url.Parse(callback.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	parts := redirect.Query()
	if parts.Get("iss") != authOrigin || parts.Get("state") != "fixture-state" || parts.Get("code") == "" {
		t.Fatal("invalid authorization response fields")
	}
	tokenRequest := h.request(http.MethodPost, "/token", url.Values{
		"grant_type": {"authorization_code"}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}, "code": {parts.Get("code")},
	})
	tokenRequest.SetBasicAuth("vela", url.QueryEscape("fixture client secret"))
	exchange := send(tokenRequest)
	var token struct {
		Access  string `json:"access_token"`
		ID      string `json:"id_token"`
		Refresh string `json:"refresh_token"`
	}
	if err = json.Unmarshal(exchange.Body.Bytes(), &token); err != nil || exchange.Code != http.StatusOK ||
		token.Access == "" || token.ID == "" || token.Refresh != "" {
		t.Fatalf("token exchange: status %d, decode %v", exchange.Code, err)
	}
	verifyCtx := oidc.ClientContext(t.Context(), client)
	verifierConfig := &oidc.Config{ClientID: "vela", SupportedSigningAlgs: []string{"RS256"}}
	identity, err := oidc.NewVerifier(authOrigin, oidc.NewRemoteKeySet(verifyCtx, authOrigin+"/jwks"), verifierConfig).Verify(verifyCtx, token.ID)
	if err != nil || identity.Subject != user.ID || identity.Nonce != "fixture-nonce" {
		t.Fatalf("independent ID token verification failed: %v", err)
	}
	if lifetime := identity.Expiry.Sub(identity.IssuedAt); lifetime < 5*time.Minute-time.Second || lifetime > 5*time.Minute {
		t.Fatalf("ID token lifetime was %v", lifetime)
	}
	if _, err := oidc.NewVerifier(authOrigin, &oidc.StaticKeySet{}, verifierConfig).Verify(verifyCtx, token.ID); err == nil {
		t.Fatal("ID token was accepted without its signing key")
	}
	if err := identity.VerifyAccessToken(token.Access); err != nil {
		t.Fatal(err)
	}

	wrongAudience := &oidc.Config{ClientID: "other", SupportedSigningAlgs: []string{"RS256"}}
	keys := oidc.NewRemoteKeySet(verifyCtx, authOrigin+"/jwks")
	if _, err := oidc.NewVerifier(authOrigin, keys, wrongAudience).Verify(verifyCtx, token.ID); err == nil {
		t.Fatal("ID token was accepted for a different audience")
	}
	if _, err := oidc.NewVerifier(clientOrigin, keys, verifierConfig).Verify(verifyCtx, token.ID); err == nil {
		t.Fatal("ID token was accepted for a different issuer")
	}

	infoRequest := h.request(http.MethodGet, "/userinfo", nil)
	infoRequest.Header.Set("Authorization", "bearer "+token.Access)
	infoResult := send(infoRequest)
	var info struct {
		Subject  string `json:"sub"`
		Username string `json:"preferred_username"`
	}
	if err = json.Unmarshal(infoResult.Body.Bytes(), &info); err != nil || infoResult.Code != http.StatusOK || info.Subject != user.ID || info.Username != "alice" {
		t.Fatalf("userinfo: status %d, decode %v", infoResult.Code, err)
	}
	renameForm := send(h.request(http.MethodGet, "/account/username", nil))
	rename := send(h.request(http.MethodPost, "/account/username", url.Values{
		"username": {"alice-renamed"}, "current-password": {firstPassword},
		"csrf": {readCSRF(t, renameForm)},
	}))
	assertAccountResponse(t, rename, http.StatusOK, "Username changed.")
	updated := send(infoRequest)
	if updated.Code != http.StatusOK || json.Unmarshal(updated.Body.Bytes(), &info) != nil ||
		info.Subject != user.ID || info.Username != "alice-renamed" {
		t.Fatalf("userinfo after rename: HTTP %d", updated.Code)
	}

	finishTab := func(location string) string {
		t.Helper()
		login := send(h.request(http.MethodGet, location, nil))
		if login.Code != http.StatusSeeOther {
			t.Fatalf("tab sign-in status %d", login.Code)
		}
		callback := send(h.request(http.MethodGet, login.Header().Get("Location"), nil))
		target, err := url.Parse(callback.Header().Get("Location"))
		if err != nil || callback.Code != http.StatusFound || target.Query().Get("code") == "" {
			t.Fatalf("tab callback status %d, error %v", callback.Code, err)
		}
		return target.Query().Get("code")
	}
	usedCode, waitingCode := finishTab(first), finishTab(second)
	exchangeTab := func(code string) *httptest.ResponseRecorder {
		r := h.request(http.MethodPost, "/token", url.Values{
			"grant_type": {"authorization_code"}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}, "code": {code},
		})
		r.SetBasicAuth("vela", url.QueryEscape("fixture client secret"))
		return send(r)
	}
	tabExchange := exchangeTab(usedCode)
	var tabToken struct {
		Access string `json:"access_token"`
		ID     string `json:"id_token"`
	}
	if err = json.Unmarshal(tabExchange.Body.Bytes(), &tabToken); err != nil || tabExchange.Code != http.StatusOK || tabToken.Access == "" {
		t.Fatalf("tab exchange: status %d, error %v", tabExchange.Code, err)
	}
	if res := exchangeTab(usedCode); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "invalid_grant") {
		t.Fatalf("repeat exchange status %d", res.Code)
	}
	tabInfo := h.request(http.MethodGet, "/userinfo", nil)
	tabInfo.Header.Set("Authorization", "Bearer "+tabToken.Access)
	if res := send(tabInfo); res.Code != http.StatusUnauthorized && res.Code != http.StatusForbidden {
		t.Fatalf("token after repeated code use: %d", res.Code)
	}
	for _, value := range []string{token.Access, token.Access, "unknown-token"} {
		revoke := h.request(http.MethodPost, "/revoke", url.Values{"token": {value}})
		revoke.SetBasicAuth("vela", url.QueryEscape("fixture client secret"))
		if result := send(revoke); result.Code != http.StatusOK {
			t.Fatalf("revocation: %d", result.Code)
		}
	}
	if strings.Count(h.log.String(), `"msg":"session_revoked","account_id":"`+user.ID+`"`) != 1 {
		t.Fatal("expected exactly one session revocation audit event")
	}
	if result := send(infoRequest); result.Code != http.StatusForbidden && result.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session still usable: %d", result.Code)
	}
	if res := exchangeTab(waitingCode); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "invalid_grant") {
		t.Fatalf("pending exchange after HTTP revocation: %d", res.Code)
	}
	for _, secret := range []string{parts.Get("code"), token.Access, token.ID, "fixture client secret", sessionToken, cookies[0].Value, verifier, usedCode, waitingCode, tabToken.Access, tabToken.ID, "fixture-state", "fixture-nonce"} {
		if strings.Contains(h.log.String(), secret) {
			t.Fatal("protocol log contains sensitive material")
		}
	}
	providerTime.Add((90*24*time.Hour + time.Millisecond).Milliseconds())
	if err = protocol.MaintainKeys(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkPublishedKey := func() error {
		_, err := oidc.NewVerifier(authOrigin, oidc.NewRemoteKeySet(verifyCtx, authOrigin+"/jwks"), verifierConfig).Verify(verifyCtx, token.ID)
		return err
	}
	if err = checkPublishedKey(); err != nil {
		t.Fatalf("retired key unavailable through JWKS: %v", err)
	}
	providerTime.Add((24 * time.Hour).Milliseconds())
	if err = protocol.MaintainKeys(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = checkPublishedKey(); err == nil {
		t.Fatal("retired key still published at retention deadline")
	}

}

type authTestTransport func(*http.Request) (*http.Response, error)

func (f authTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProviderRouteIsolation(t *testing.T) {
	h := newAuthWeb(t, false)
	protocol, err := provider.New(t.Context(), provider.Options{Issuer: authOrigin, ClientID: "vela",
		ClientSecret: "fixture client secret", RedirectURI: clientOrigin + "/_vela/auth/callback", Idle: time.Hour}, h.db, func() time.Time { return h.now })
	if err != nil {
		t.Fatal(err)
	}
	h.protocol = protocol.Serve
	h.attach(t)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/.well-known/openid-configuration", 200},
		{http.MethodGet, "/jwks", 200},
		{http.MethodGet, "/healthz", 200},
		{http.MethodGet, "/authorize", 400},
		{http.MethodGet, "/authorize/callback", 400},
		{http.MethodPost, "/token", 400},
		{http.MethodPost, "/revoke", 401},
		{http.MethodGet, "/userinfo", 401},
		{http.MethodHead, "/authorize", 405},
		{http.MethodGet, "/token", 405},
		{http.MethodPost, "/userinfo", 405},
		{http.MethodOptions, "/jwks", 405},
		{http.MethodGet, "/oauth/introspect", 404},
		{http.MethodGet, "/device_authorization", 404},
		{http.MethodGet, "/end_session", 404},
		{http.MethodGet, "/keys", 404},
	} {
		req := h.request(tc.method, tc.path, nil)
		req.Header.Set("Origin", clientOrigin)
		result := h.send(req)
		if result.Code != tc.status {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, result.Code, tc.status)
		}
		for key := range result.Header() {
			if strings.HasPrefix(strings.ToLower(key), "access-control-") {
				t.Errorf("%s sent CORS header %s", tc.path, key)
			}
		}
	}
	authorizeQuery := url.Values{
		"client_id": {"vela"}, "redirect_uri": {clientOrigin + "/_vela/auth/callback"},
		"response_type": {"code"}, "scope": {"openid"}, "state": {"fixture-state"},
		"nonce": {"fixture-nonce"},
	}
	for _, invalid := range []string{"missing challenge", "plain challenge", "unregistered redirect"} {
		t.Run(invalid, func(t *testing.T) {
			values := url.Values{}
			for key, entries := range authorizeQuery {
				values[key] = entries
			}
			if invalid == "plain challenge" {
				values.Set("code_challenge", strings.Repeat("a", 43))
				values.Set("code_challenge_method", "plain")
			}
			if invalid == "unregistered redirect" {
				values.Set("redirect_uri", clientOrigin+"/unregistered")
			}
			result := h.send(h.request(http.MethodGet, "/authorize?"+values.Encode(), nil))
			if result.Code == http.StatusBadRequest {
				return
			}
			target, err := url.Parse(result.Header().Get("Location"))
			if invalid == "unregistered redirect" || err != nil || result.Code != http.StatusFound || target.Query().Get("error") != "invalid_request" {
				t.Fatalf("unexpected authorization rejection: %d", result.Code)
			}
		})
	}
}

func TestProviderRejectsInvalidTokenCredentials(t *testing.T) {
	h := newAuthWeb(t, false)
	h.now = time.Now().UTC()
	user, session, _ := activateAccount(t, h.service, "alice")
	redirectURI := clientOrigin + "/_vela/auth/callback"
	const secret = "fixture client secret"
	protocol, err := provider.New(t.Context(), provider.Options{Issuer: authOrigin, ClientID: "vela",
		ClientSecret: secret, RedirectURI: redirectURI, Idle: time.Hour, Logger: slog.New(slog.NewJSONHandler(&h.log, nil))}, h.db, func() time.Time { return h.now })
	if err != nil {
		t.Fatal(err)
	}
	h.protocol = protocol.Serve
	h.attach(t)
	verifier := strings.Repeat("x", 44)
	challenge := sha256.Sum256([]byte(verifier))
	for _, test := range []struct{ name, verifier, secret string }{
		{"incorrect verifier", strings.Repeat("y", 44), secret},
		{"incorrect secret", verifier, "incorrect"},
		{"expired code", verifier, secret},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			binding := account.NewBinding()
			request, err := h.requests.Create(ctx, account.AuthRequest{ClientID: "vela", RedirectURI: redirectURI, Scopes: "openid",
				Nonce: "fixture-nonce", CodeChallenge: base64.RawURLEncoding.EncodeToString(challenge[:])}, binding)
			if err != nil {
				t.Fatal(err)
			}
			if err = h.requests.Complete(ctx, request.ID, session.ID); err != nil {
				t.Fatal(err)
			}
			callback := h.send(h.request(http.MethodGet, "/authorize/callback?id="+request.ID, nil, &http.Cookie{Name: "__Host-vela_auth_flow", Value: binding}))
			if callback.Code != http.StatusFound {
				t.Fatalf("callback: %d", callback.Code)
			}
			destination, err := url.Parse(callback.Header().Get("Location"))
			if err != nil || destination.Query().Get("code") == "" {
				t.Fatal("authorization code missing")
			}
			code := destination.Query().Get("code")
			post := func(password, verifier string) int {
				req := h.request(http.MethodPost, "/token", url.Values{
					"grant_type": {"authorization_code"}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}, "code": {code},
				})
				req.SetBasicAuth("vela", url.QueryEscape(password))
				return h.send(req).Code
			}
			if test.name == "expired code" {
				h.now = h.now.Add(time.Minute)
			}
			if status := post(test.secret, test.verifier); status < 400 {
				t.Fatalf("invalid credentials accepted: %d", status)
			}
			if status := post(secret, verifier); status != http.StatusBadRequest {
				t.Fatalf("failed exchange did not consume code: %d", status)
			}
		})
	}
	if !strings.Contains(h.log.String(), `"msg":"code_reused","account_id":"`+user.ID+`"`) {
		t.Fatal("missing code reuse audit event")
	}

}

func TestProviderSessionRevocation(t *testing.T) {
	for _, name := range []string{"sign out", "disable", "reset password", "revoke all"} {
		t.Run(name, func(t *testing.T) {
			h := newAuthWeb(t, false)
			ctx := t.Context()
			_, session, cookie := activateAccount(t, h.service, "alice")
			clock := func() time.Time { return h.now }
			const idle = time.Hour
			protocol, err := provider.New(ctx, provider.Options{Issuer: authOrigin, ClientID: "vela",
				ClientSecret: "fixture client secret", RedirectURI: clientOrigin + "/_vela/auth/callback", Idle: idle}, h.db, clock)
			if err != nil {
				t.Fatal(err)
			}
			h.protocol = protocol.Serve
			h.attach(t)
			binding := account.NewBinding()
			verifier := strings.Repeat("x", 44)
			challenge := sha256.Sum256([]byte(verifier))
			var codes []string
			for range 2 {
				request, err := h.requests.Create(ctx, account.AuthRequest{ClientID: "vela", RedirectURI: clientOrigin + "/_vela/auth/callback", Scopes: "openid", CodeChallenge: base64.RawURLEncoding.EncodeToString(challenge[:])}, binding)
				if err != nil {
					t.Fatal(err)
				}
				if err = h.requests.Complete(ctx, request.ID, session.ID); err != nil {
					t.Fatal(err)
				}
				res := h.send(h.request(http.MethodGet, "/authorize/callback?id="+request.ID, nil, &http.Cookie{Name: "__Host-vela_auth_flow", Value: binding}))
				location, err := url.Parse(res.Header().Get("Location"))
				if err != nil || res.Code != http.StatusFound || location.Query().Get("code") == "" {
					t.Fatalf("callback status %d, error %v", res.Code, err)
				}
				codes = append(codes, location.Query().Get("code"))
			}
			exchange := func(code string) *httptest.ResponseRecorder {
				token := h.request(http.MethodPost, "/token", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {clientOrigin + "/_vela/auth/callback"}})
				token.SetBasicAuth("vela", url.QueryEscape("fixture client secret"))
				return h.send(token)
			}
			first := exchange(codes[0])
			var response struct {
				Access string `json:"access_token"`
			}
			if err := json.Unmarshal(first.Body.Bytes(), &response); err != nil || first.Code != http.StatusOK || response.Access == "" {
				t.Fatalf("token status %d, error %v", first.Code, err)
			}
			info := h.request(http.MethodGet, "/userinfo", nil)
			info.Header.Set("Authorization", "Bearer "+response.Access)
			if res := h.send(info); res.Code != http.StatusOK {
				t.Fatalf("userinfo before revocation: %d", res.Code)
			}
			switch name {
			case "sign out":
				err = h.service.SignOut(ctx, cookie)
			case "disable":
				_, err = h.service.SetDisabled(ctx, "alice", true)
			case "reset password":
				_, _, err = h.service.ResetPassword(ctx, "alice")
			case "revoke all":
				_, err = h.service.RevokeAll(ctx, "alice")
			}
			if err != nil {
				t.Fatal(err)
			}
			if res := h.send(info); res.Code != http.StatusUnauthorized && res.Code != http.StatusForbidden {
				t.Fatalf("userinfo after revocation: %d", res.Code)
			}
			if res := exchange(codes[1]); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "invalid_grant") {
				t.Fatalf("pending exchange after revocation: %d", res.Code)
			}
		})
	}
}
