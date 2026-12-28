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

func TestAccountPasswordReentryThrottle(t *testing.T) {
	h := newAuthWeb(t, false)
	_, _, token := activateAccount(t, h.service, "alice")
	session := &http.Cookie{Name: "__Host-vela_auth", Value: token}
	page := h.send(h.request(http.MethodGet, "/account/username", nil, session))
	flow := page.Result().Cookies()[0]
	form := url.Values{"csrf": {readCSRF(t, page)}, "username": {"new-name"}, "current-password": {strings.Repeat("x", 1025)}}
	for range 10 {
		assertAccountResponse(t, h.send(h.request(http.MethodPost, "/account/username", form, session, flow)), http.StatusUnauthorized, "The current password is incorrect.")
	}
	denied := h.send(h.request(http.MethodPost, "/account/username", form, session, flow))
	assertAccountResponse(t, denied, http.StatusTooManyRequests, "Too many failed attempts.")
	if denied.Header().Get("Retry-After") == "" {
		t.Fatal("missing retry time")
	}
}

func assertAccountResponse(t *testing.T, res *httptest.ResponseRecorder, status int, text string) {
	t.Helper()
	if res.Code != status || !strings.Contains(res.Body.String(), text) {
		t.Fatalf("HTTP %d, want %d and %q", res.Code, status, text)
	}
}
