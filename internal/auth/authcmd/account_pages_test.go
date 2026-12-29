package authcmd

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/model"
)

func TestAccountPagesCredentials(t *testing.T) {
	h := newAuthWeb(t, false)
	user, current, token := activateAccount(t, h.service, "alice")
	other, otherToken := signIn(t, h.service, "alice", firstPassword)
	if err := h.db.CreateAccessToken(t.Context(), model.AccessToken{
		ID: "fixture-access", SessionID: other.ID, AuthRequestID: "fixture-request", ExpiresAt: other.ExpiresAt.UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	session := &http.Cookie{Name: "__Host-vela_auth", Value: token}
	overview := h.send(h.request(http.MethodGet, "/account", nil, session))
	flow := overview.Result().Cookies()[0]

	username := h.send(h.request(http.MethodGet, "/account/username", nil, session, flow))
	usernameForm := url.Values{"csrf": {readCSRF(t, username)}, "username": {"alice-new"}, "current-password": {"wrong password example"}}
	wrong := h.send(h.request(http.MethodPost, "/account/username", usernameForm, session, flow))
	assertAccountResponse(t, wrong, http.StatusUnauthorized, "The current password is incorrect.")
	if strings.Contains(wrong.Body.String(), "wrong password example") {
		t.Fatal("password rendered in form")
	}
	usernameForm.Set("current-password", firstPassword)
	changed := h.send(h.request(http.MethodPost, "/account/username", usernameForm, session, flow))
	assertAccountResponse(t, changed, http.StatusOK, "Username changed.")
	renamed, _, err := h.service.Resolve(t.Context(), token)
	if err != nil || renamed.ID != user.ID || renamed.Username != "alice-new" {
		t.Fatalf("unexpected identity after change: %v", err)
	}
	if _, _, err = h.service.Resolve(t.Context(), otherToken); err != nil {
		t.Fatalf("username change dropped other session: %v", err)
	}

	password := h.send(h.request(http.MethodGet, "/account/password", nil, session, flow))
	passwordForm := url.Values{"csrf": {readCSRF(t, password)}, "current-password": {firstPassword},
		"password": {"example replacement password"}, "confirm": {"invalid confirmation"}}
	mismatch := h.send(h.request(http.MethodPost, "/account/password", passwordForm, session, flow))
	assertAccountResponse(t, mismatch, http.StatusBadRequest, "The passwords do not match.")
	passwordForm.Set("confirm", passwordForm.Get("password"))
	rotated := h.send(h.request(http.MethodPost, "/account/password", passwordForm, session, flow))
	assertAccountResponse(t, rotated, http.StatusOK, "Password changed. Other sessions were signed out.")
	cookies := rotated.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != session.Name || cookies[0].Value == token {
		t.Fatal("session cookie did not rotate")
	}
	_, kept, err := h.service.Resolve(t.Context(), cookies[0].Value)
	if err != nil || kept.ID != current.ID || !kept.ExpiresAt.Equal(current.ExpiresAt) {
		t.Fatalf("current session changed: %v", err)
	}
	assertSignedOut(t, h.service, token)
	assertSignedOut(t, h.service, otherToken)
	if _, err = h.db.AccessTokenByID(t.Context(), "fixture-access"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("revoked session retained an access token: %v", err)
	}
}

func TestAccountPagesSessionOwnership(t *testing.T) {
	h := newAuthWeb(t, false)
	_, current, token := activateAccount(t, h.service, "alice")
	_, foreign, foreignToken := activateAccount(t, h.service, "bob")
	const hostileAgent = "<img src=x onerror=alert(1)>"
	other, otherToken, err := h.service.SignIn(t.Context(), account.SignInInput{
		Username: "alice", Password: firstPassword, UserAgent: hostileAgent, IP: accountTestIP,
	})
	if err != nil {
		t.Fatal(err)
	}
	session := &http.Cookie{Name: "__Host-vela_auth", Value: token}
	page := h.send(h.request(http.MethodGet, "/account", nil, session))
	assertAccountResponse(t, page, http.StatusOK, "This session")
	if strings.Contains(page.Body.String(), hostileAgent) || !strings.Contains(page.Body.String(), "&lt;img") {
		t.Fatal("user agent was not safely rendered")
	}
	if strings.Contains(page.Body.String(), foreign.ID) || strings.Contains(page.Body.String(), current.ID) {
		t.Fatal("unavailable session was offered for revocation")
	}
	flow := page.Result().Cookies()[0]
	csrf := readCSRF(t, page)
	revoke := func(form url.Values) *httptest.ResponseRecorder {
		form.Set("csrf", csrf)
		return h.send(h.request(http.MethodPost, "/account/sessions/revoke", form, flow, session))
	}
	assertAccountResponse(t, revoke(url.Values{"id": {foreign.ID}}), http.StatusNotFound, "Session not found")
	if _, _, err = h.service.Resolve(t.Context(), foreignToken); err != nil {
		t.Fatal("another account's session was changed")
	}
	assertAccountResponse(t, revoke(url.Values{"id": {other.ID}}), http.StatusOK, "Session signed out.")
	assertSignedOut(t, h.service, otherToken)
	_, secondToken := signIn(t, h.service, "alice", firstPassword)
	assertAccountResponse(t, revoke(url.Values{"others": {"1"}}), http.StatusOK, "Session signed out.")
	assertSignedOut(t, h.service, secondToken)

	h.now = h.now.Add(time.Hour)
	confirm := h.send(h.request(http.MethodGet, "/logout", nil, flow, session))
	assertAccountResponse(t, confirm, http.StatusOK, "Sign out of Vela?")
	_, live, err := h.service.InspectSession(t.Context(), token)
	if err != nil || !live.LastSeenAt.Equal(current.LastSeenAt) {
		t.Fatalf("GET /logout modified the session: %v", err)
	}
	post := h.request(http.MethodPost, "/logout", url.Values{"csrf": {"incorrect"}}, flow, session)
	assertAccountResponse(t, h.send(post), http.StatusForbidden, "Forbidden")
	signedOut := h.send(h.request(http.MethodPost, "/logout", url.Values{"csrf": {readCSRF(t, confirm)}}, flow, session))
	assertAccountResponse(t, signedOut, http.StatusOK, "You are signed out.")
	cleared := signedOut.Result().Cookies()
	if len(cleared) != 1 || cleared[0].Name != session.Name || cleared[0].MaxAge != -1 {
		t.Fatal("session cookie was not cleared")
	}
	assertSignedOut(t, h.service, token)
	for _, path := range []string{"/account", "/account/username", "/account/password"} {
		denied := h.send(h.request(http.MethodGet, path, nil, session))
		if denied.Code != http.StatusSeeOther || denied.Header().Get("Location") != "/login" {
			t.Fatalf("unauthenticated %s: %d", path, denied.Code)
		}
	}
}

func TestAccountPasswordReentryThrottle(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		form       url.Values
	}{
		{"username", "/account/username", url.Values{"username": {"new-name"}}},
		{"password", "/account/password", url.Values{"password": {"example replacement password"}, "confirm": {"example replacement password"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newAuthWeb(t, false)
			_, _, alice := activateAccount(t, h.service, "alice")
			_, _, bob := activateAccount(t, h.service, "bob")
			const ipA, ipB = "192.0.2.20:1234", "192.0.2.21:1234"
			reenter := func(token, remote, password string) *httptest.ResponseRecorder {
				session := &http.Cookie{Name: "__Host-vela_auth", Value: token}
				page := h.send(h.request(http.MethodGet, tc.path, nil, session))
				flow := page.Result().Cookies()[0]
				tc.form.Set("csrf", readCSRF(t, page))
				tc.form.Set("current-password", password)
				req := h.request(http.MethodPost, tc.path, tc.form, session, flow)
				req.RemoteAddr = remote
				return h.send(req)
			}
			const wrongPassword = "wrong password example"
			assertAccountResponse(t, reenter(alice, ipA, wrongPassword), http.StatusUnauthorized, "The current password is incorrect.")
			oversize := strings.Repeat("x", 1025)
			for range 9 {
				assertAccountResponse(t, reenter(alice, ipA, oversize), http.StatusUnauthorized, "The current password is incorrect.")
			}
			for _, tc := range []struct{ name, token, remote string }{
				{"username limit from another IP", alice, ipB},
				{"IP limit for another account", bob, ipA},
			} {
				t.Run(tc.name, func(t *testing.T) {
					denied := reenter(tc.token, tc.remote, wrongPassword)
					assertAccountResponse(t, denied, http.StatusTooManyRequests, "Too many failed attempts.")
					if denied.Header().Get("Retry-After") == "" {
						t.Fatal("missing retry time")
					}
				})
			}
			assertAccountResponse(t, reenter(bob, ipB, wrongPassword), http.StatusUnauthorized, "The current password is incorrect.")
		})
	}
}

func assertAccountResponse(t *testing.T, res *httptest.ResponseRecorder, status int, text string) {
	t.Helper()
	if res.Code != status || !strings.Contains(res.Body.String(), text) {
		t.Fatalf("HTTP %d, want %d and %q", res.Code, status, text)
	}
}
