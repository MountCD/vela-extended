//go:build oidc

package oidc_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestContainerAuthorizationCode(t *testing.T) {
	issuer, dir := os.Getenv("VELA_TEST_ISSUER"), os.Getenv("VELA_TEST_DIR")
	if issuer == "" || dir == "" {
		t.Fatal("run with make test-oidc")
	}
	origin, err := url.Parse(issuer)
	if err != nil {
		t.Fatal(err)
	}
	output, err := os.ReadFile(filepath.Join(dir, "account"))
	if err != nil {
		t.Fatal(err)
	}
	temporary := regexp.MustCompile(`(?m)^Temporary password[ \t]+(\S+)$`).FindStringSubmatch(string(output))
	if len(temporary) != 2 {
		t.Fatal("account command did not return a temporary password")
	}
	secret, err := os.ReadFile(filepath.Join(dir, "client-secret"))
	if err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != origin.Host {
			return nil, &net.AddrError{Err: "unexpected destination", Addr: address}
		}
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort("127.0.0.1", origin.Port()))
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Jar: jar, Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(method, path string, form url.Values, basic bool) (int, string, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, issuer+path, strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal("could not build request")
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", issuer)
		}
		if basic {
			req.SetBasicAuth("vela", strings.TrimSpace(string(secret)))
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal("request to Vela Auth failed")
		}
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal("could not read Vela Auth response")
		}
		return res.StatusCode, res.Header.Get("Location"), body
	}
	verifier := strings.Repeat("v", 48)
	digest := sha256.Sum256([]byte(verifier))
	const redirectURI = "http://vela.localhost:8080/_vela/auth/callback"
	query := url.Values{"client_id": {"vela"}, "redirect_uri": {redirectURI}, "scope": {"openid profile"}, "response_type": {"code"},
		"state": {"fixture-state"}, "nonce": {"fixture-nonce"}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}}
	status, login, _ := send(http.MethodGet, "/authorize?"+query.Encode(), nil, false)
	if status != 302 || !strings.HasPrefix(login, "/login?") {
		t.Fatalf("authorize status %d", status)
	}
	submit := func(path string, form url.Values) string {
		t.Helper()
		status, _, body := send(http.MethodGet, path, nil, false)
		match := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindSubmatch(body)
		if status != 200 || len(match) != 2 {
			t.Fatalf("form response status %d", status)
		}
		form.Set("csrf", string(match[1]))
		status, next, _ := send(http.MethodPost, path, form, false)
		if status != 303 {
			t.Fatalf("form submission status %d", status)
		}
		return next
	}
	setup := submit(login, url.Values{"username": {"alice"}, "password": {temporary[1]}})
	password := "a permanent example password"
	callback := submit(setup, url.Values{"username": {"alice"}, "password": {password}, "confirm": {password}})
	status, location, _ := send(http.MethodGet, callback, nil, false)
	target, err := url.Parse(location)
	if status != 302 || err != nil || !strings.HasPrefix(location, redirectURI+"?") ||
		target.Query().Get("state") != "fixture-state" || target.Query().Get("iss") != issuer || target.Query().Get("code") == "" {
		t.Fatalf("authorization callback status %d", status)
	}
	status, _, body := send(http.MethodPost, "/token", url.Values{"grant_type": {"authorization_code"},
		"redirect_uri": {redirectURI}, "code": {target.Query().Get("code")}, "code_verifier": {verifier}}, true)
	var tokens struct {
		ID     string `json:"id_token"`
		Access string `json:"access_token"`
	}
	if err = json.Unmarshal(body, &tokens); status != 200 || err != nil || tokens.ID == "" || tokens.Access == "" {
		t.Fatalf("token exchange status %d", status)
	}
}
