package authcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/provider"
	"go.xchunk.org/vela/internal/auth/store"
	"go.xchunk.org/vela/internal/auth/web"
)

const authOrigin = "https://auth.example.com"
const clientOrigin = "https://files.example.com"

type authLog struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

func (log *authLog) Write(data []byte) (int, error) {
	log.mutex.Lock()
	defer log.mutex.Unlock()
	return log.buffer.Write(data)
}

func (log *authLog) String() string {
	log.mutex.Lock()
	defer log.mutex.Unlock()
	return log.buffer.String()
}

type authWebHarness struct {
	db        *store.Store
	handler   http.Handler
	protocol  func(http.ResponseWriter, *http.Request, func(http.ResponseWriter))
	directory func(context.Context, string, string) error
	service   *account.Service
	requests  *account.AuthRequests
	now       time.Time
	log       authLog
	insecure  bool
}

func newAuthWeb(t *testing.T, insecure bool) *authWebHarness {
	t.Helper()
	db := openAccountTestStore(t)
	h := &authWebHarness{db: db, now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), insecure: insecure}
	clock := func() time.Time { return h.now }
	h.service = account.New(db, clock)
	h.requests = account.NewAuthRequests(db, clock, 7*24*time.Hour)
	h.attach(t)
	return h
}

func (h *authWebHarness) attach(t *testing.T) {
	t.Helper()
	handler, err := web.New(web.Options{Issuer: authOrigin, ClientURL: clientOrigin, SiteTitle: "Vela", Insecure: h.insecure, Protocol: h.protocol, DirectoryClient: h.directory,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}, h.service, h.requests,
		slog.New(slog.NewJSONHandler(&h.log, nil)), h.db.Ping)
	if err != nil {
		t.Fatal(err)
	}
	h.handler = handler
}

func (h *authWebHarness) request(method, path string, form url.Values, cookies ...*http.Cookie) *http.Request {
	r := httptest.NewRequest(method, authOrigin+path, strings.NewReader(form.Encode()))
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", authOrigin)
	}
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	return r
}

func (h *authWebHarness) send(r *http.Request) *httptest.ResponseRecorder {
	result := httptest.NewRecorder()
	h.handler.ServeHTTP(result, r)
	return result
}

var csrfPattern = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func readCSRF(t *testing.T, result *httptest.ResponseRecorder) string {
	t.Helper()
	found := csrfPattern.FindStringSubmatch(result.Body.String())
	if len(found) != 2 {
		t.Fatalf("no CSRF field, HTTP %d", result.Code)
	}
	return found[1]
}

func TestAuthWebHeadersAndPostOrder(t *testing.T) {
	h := newAuthWeb(t, false)
	expected := map[string]string{
		"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "X-Robots-Tag": "noindex, nofollow",
		"Referrer-Policy": "same-origin", "Content-Security-Policy": "default-src 'none'; style-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'self' " + clientOrigin + "; frame-ancestors 'none'",
	}
	for path, status := range map[string]int{"/login": 200, "/setup": 303, "/account": 303, "/assets/style.css": 200,
		"/assets/favicon.svg": 200, "/healthz": 200, "/unknown?private-query-value": 404} {
		result := h.send(h.request(http.MethodGet, path, nil))
		if result.Code != status || result.Header().Get("X-Request-ID") == "" {
			t.Fatalf("%s: status %d, want %d", path, result.Code, status)
		}
		for key, value := range expected {
			if got := result.Header().Get(key); got != value {
				t.Errorf("%s %s: %q, want %q", path, key, got, value)
			}
		}
	}
	if strings.Contains(h.log.String(), "private-query-value") || strings.Contains(h.log.String(), "/unknown") {
		t.Fatal("log contained a raw path or query")
	}
	login := h.send(h.request(http.MethodGet, "/login", nil))
	flow := login.Result().Cookies()[0]
	token := readCSRF(t, login)
	for _, tc := range []struct {
		origin, site, csrf string
		size, status       int
	}{
		{"", "", "", 9000, 403},
		{authOrigin, "cross-site", token, 0, 403},
		{authOrigin, "", "wrong", 0, 403},
		{authOrigin, "", token, 8193, 413},
		{"", "same-origin", token, 8192, 401},
	} {
		form := url.Values{"csrf": {tc.csrf}}
		if tc.size > 0 {
			form.Set("pad", strings.Repeat("x", tc.size-len(form.Encode())-len("&pad=")))
		}
		r := h.request(http.MethodPost, "/login", form, flow)
		r.Header.Del("Origin")
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		if got := h.send(r).Code; got != tc.status {
			t.Errorf("origin %q site %q size %d: %d, want %d", tc.origin, tc.site, tc.size, got, tc.status)
		}
	}
}

func TestAuthWebSetupAndCookies(t *testing.T) {
	for _, insecure := range []bool{false, true} {
		h := newAuthWeb(t, insecure)
		_, temporary := prepareAccount(t, h.service, "alice")
		prefix := "__Host-"
		if insecure {
			prefix = ""
		}
		form := h.send(h.request(http.MethodGet, "/login", nil))
		flow := form.Result().Cookies()[0]
		assertAuthCookie(t, flow, prefix+"vela_auth_flow", !insecure, true)
		token := readCSRF(t, form)
		bad := h.send(h.request(http.MethodPost, "/login", url.Values{"username": {"alice"}, "password": {"wrong-password"}, "csrf": {token}}, flow))
		if bad.Code != 401 || !strings.Contains(bad.Body.String(), "The username or password is incorrect.") ||
			!strings.Contains(bad.Body.String(), `value="alice"`) || strings.Contains(bad.Body.String(), "wrong-password") {
			t.Fatal("failed sign-in did not preserve only the username")
		}
		signed := h.send(h.request(http.MethodPost, "/login", url.Values{"username": {"alice"}, "password": {temporary}, "csrf": {token}}, flow))
		if signed.Code != 303 || signed.Header().Get("Location") != "/setup" {
			t.Fatalf("login: %d", signed.Code)
		}
		setup := signed.Result().Cookies()[0]
		assertAuthCookie(t, setup, prefix+"vela_auth", !insecure, false)
		page := h.send(h.request(http.MethodGet, "/setup", nil, flow, setup))
		if page.Code != 200 || !strings.Contains(page.Body.String(), `value="alice"`) {
			t.Fatalf("setup form: %d", page.Code)
		}
		finished := h.send(h.request(http.MethodPost, "/setup", url.Values{"username": {"alice"}, "password": {firstPassword}, "confirm": {firstPassword}, "csrf": {token}}, flow, setup))
		if finished.Code != 303 || finished.Header().Get("Location") != "/account" {
			t.Fatalf("setup: %d", finished.Code)
		}
		full := finished.Result().Cookies()[0]
		assertAuthCookie(t, full, prefix+"vela_auth", !insecure, false)
		if full.Value == setup.Value || h.send(h.request(http.MethodGet, "/account", nil, full)).Code != 200 {
			t.Fatal("setup failed to rotate into a full session")
		}
		for _, secret := range []string{temporary, token, setup.Value, full.Value, firstPassword, "alice", "wrong-password"} {
			if strings.Contains(h.log.String(), secret) {
				t.Fatal("access log contained submitted or secret data")
			}
		}
	}
}

func assertAuthCookie(t *testing.T, c *http.Cookie, name string, secure, session bool) {
	t.Helper()
	if c.Name != name || c.Path != "/" || c.Domain != "" || !c.HttpOnly || c.Secure != secure ||
		c.SameSite != http.SameSiteLaxMode || c.MaxAge != 0 || c.Expires.IsZero() != session {
		t.Fatalf("unexpected attributes for cookie %s", name)
	}
}

func TestBrowserBindingAndForceLogin(t *testing.T) {
	h := newAuthWeb(t, false)
	create := func(binding string, force bool) account.AuthRequest {
		t.Helper()
		request, err := h.requests.Create(t.Context(), account.AuthRequest{ForceLogin: force}, binding)
		if err != nil {
			t.Fatal(err)
		}
		return request
	}
	first := h.send(h.request(http.MethodGet, "/login", nil)).Result().Cookies()[0]
	other := h.send(h.request(http.MethodGet, "/login", nil)).Result().Cookies()[0]
	expired := create(first.Value, false)
	h.now = h.now.Add(30 * time.Minute)
	pending := create(first.Value, false)
	forced := create(first.Value, true)
	_, _, sessionToken := activateAccount(t, h.service, "alice")
	full := &http.Cookie{Name: "__Host-vela_auth", Value: sessionToken}
	good := h.send(h.request(http.MethodGet, "/login?request="+pending.ID, nil, first))
	if good.Code != 200 || len(good.Result().Cookies()) != 0 {
		t.Fatal("existing browser binding was replaced")
	}
	forcedPage := h.send(h.request(http.MethodGet, "/login?request="+forced.ID, nil, first, full))
	if forcedPage.Code != 200 {
		t.Fatalf("forced sign-in was skipped: %d", forcedPage.Code)
	}
	redirect := h.send(h.request(http.MethodGet, "/login?request="+pending.ID, nil, first, full))
	if redirect.Code != 303 || redirect.Header().Get("Location") != "/authorize/callback?id="+pending.ID {
		t.Fatal("valid session did not complete the request")
	}
	for _, path := range []string{"/login", "/setup"} {
		var body string
		fresh := create(first.Value, false)
		for _, tc := range []struct {
			id     string
			cookie *http.Cookie
		}{
			{fresh.ID, other}, {expired.ID, first}, {pending.ID, first}, {"missing", first}, {fresh.ID, nil},
		} {
			cookies := []*http.Cookie{}
			if tc.cookie != nil {
				cookies = append(cookies, tc.cookie)
			}
			result := h.send(h.request(http.MethodGet, path+"?request="+tc.id, nil, cookies...))
			if result.Code != 400 || len(result.Result().Cookies()) != 0 || !strings.Contains(result.Body.String(), "This sign-in has expired") {
				t.Fatalf("unavailable request: %d", result.Code)
			}
			if body != "" && body != result.Body.String() {
				t.Fatal("unavailable requests produced different pages")
			}
			body = result.Body.String()
		}
	}
	if _, err := h.requests.ByID(t.Context(), pending.ID, first.Value); !errors.Is(err, account.ErrExpiredRequest) {
		t.Fatalf("completed request returned to forms: %v", err)
	}
}

func TestAuthRequestCompletesOnceForFullSession(t *testing.T) {
	ctx := t.Context()
	h := newAuthWeb(t, false)
	binding := account.NewBinding()
	request, err := h.requests.Create(ctx, account.AuthRequest{}, binding)
	if err != nil {
		t.Fatal(err)
	}
	_, temp := prepareAccount(t, h.service, "alice")
	setup, token := signIn(t, h.service, "alice", temp)
	if err = h.requests.Complete(ctx, request.ID, setup.ID); !errors.Is(err, account.ErrExpiredRequest) {
		t.Fatalf("setup session completed request: %v", err)
	}
	full, _, err := h.service.FinishSetup(ctx, token, account.SetupInput{Password: firstPassword, ConfirmPassword: firstPassword, IP: accountTestIP})
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- h.requests.Complete(ctx, request.ID, full.ID) }()
	}
	wins := 0
	for range 2 {
		if err = <-results; err == nil {
			wins++
		} else if !errors.Is(err, account.ErrExpiredRequest) {
			t.Fatal(err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d completions, want one", wins)
	}
}

func TestAuthFormThrottleAndSetupRejections(t *testing.T) {
	h := newAuthWeb(t, false)
	initial := h.send(h.request(http.MethodGet, "/login", nil))
	flow := initial.Result().Cookies()[0]
	token := readCSRF(t, initial)
	for i := range 11 {
		response := h.send(h.request(http.MethodPost, "/login", url.Values{"username": {"alice"}, "password": {strings.Repeat("x", 1025)}, "csrf": {token}}, flow))
		if i < 10 && response.Code != 401 {
			t.Fatalf("attempt %d: %d", i, response.Code)
		}
		if i == 10 && (response.Code != 429 || response.Header().Get("Retry-After") != "60") {
			t.Fatalf("throttle status %d, Retry-After %q", response.Code, response.Header().Get("Retry-After"))
		}
	}
	h.now = h.now.Add(time.Minute)
	_, temporary := prepareAccount(t, h.service, "alice")
	_, session := signIn(t, h.service, "alice", temporary)
	setup := &http.Cookie{Name: "__Host-vela_auth", Value: session}
	h.now = h.now.Add(10 * time.Minute)
	bad := &http.Cookie{Name: setup.Name, Value: account.NewBinding()}
	for _, cookies := range [][]*http.Cookie{{flow}, {flow, bad}, {flow, setup}} {
		result := h.send(h.request(http.MethodGet, "/setup", nil, cookies...))
		if result.Code != 303 || result.Header().Get("Location") != "/login" {
			t.Fatalf("invalid setup: %d", result.Code)
		}
	}
	pending, err := h.requests.Create(t.Context(), account.AuthRequest{}, flow.Value)
	if err != nil {
		t.Fatal(err)
	}
	path := "/login?request=" + pending.ID
	otherPage := h.send(h.request(http.MethodGet, "/login", nil))
	other := otherPage.Result().Cookies()[0]
	wrongBinding := h.send(h.request(http.MethodPost, path, url.Values{"csrf": {readCSRF(t, otherPage)}}, other))
	missing := h.send(h.request(http.MethodPost, path, nil))
	if missing.Code != 400 || wrongBinding.Code != 400 || missing.Body.String() != wrongBinding.Body.String() {
		t.Fatalf("binding refusals differed: %d and %d", missing.Code, wrongBinding.Code)
	}
}

func TestAuthWebKeepsSessionWhenRequestExpiresDuringSignIn(t *testing.T) {
	h := newAuthWeb(t, false)
	activateAccount(t, h.service, "alice")
	flowPage := h.send(h.request(http.MethodGet, "/login", nil))
	flow := flowPage.Result().Cookies()[0]
	req, err := h.requests.Create(t.Context(), account.AuthRequest{}, flow.Value)
	if err != nil {
		t.Fatal(err)
	}
	h.service = account.New(beforeSessionWrite{Store: h.db, afterVerify: func() {
		h.now = h.now.Add(30 * time.Minute)
	}}, func() time.Time { return h.now })
	h.attach(t)
	result := h.send(h.request(http.MethodPost, "/login?request="+req.ID, url.Values{
		"username": {"alice"}, "password": {firstPassword}, "csrf": {readCSRF(t, flowPage)},
	}, flow))
	cookies := result.Result().Cookies()
	if result.Code != 400 || len(cookies) != 1 || result.Header().Get("Location") != "" {
		t.Fatalf("expired after sign-in: status %d, cookies %d", result.Code, len(cookies))
	}
	if accountPage := h.send(h.request(http.MethodGet, "/account", nil, cookies[0])); accountPage.Code != 200 {
		t.Fatalf("local sign-in was lost: %d", accountPage.Code)
	}
}

func TestBoundSetupCompletesRequestAfterValidForm(t *testing.T) {
	h := newAuthWeb(t, false)
	_, temporary := prepareAccount(t, h.service, "alice")
	prepareAccount(t, h.service, "occupied")
	page := h.send(h.request(http.MethodGet, "/login", nil))
	flow := page.Result().Cookies()[0]
	token := readCSRF(t, page)
	request, err := h.requests.Create(t.Context(), account.AuthRequest{}, flow.Value)
	if err != nil {
		t.Fatal(err)
	}
	query := "?request=" + request.ID
	signed := h.send(h.request(http.MethodPost, "/login"+query, url.Values{
		"username": {"alice"}, "password": {temporary}, "csrf": {token},
	}, flow))
	if signed.Code != 303 || signed.Header().Get("Location") != "/setup"+query {
		t.Fatalf("bound temporary sign-in: %d", signed.Code)
	}
	setup := signed.Result().Cookies()[0]
	for _, tc := range []struct {
		name, password, confirm, message string
	}{
		{"invalid name", firstPassword, firstPassword, "Use letters, digits, dots, dashes and underscores."},
		{"occupied", firstPassword, firstPassword, "This username is taken."},
		{"alice", "short", "short", "Use at least 15 characters."},
		{"alice", "aaaaaaaaaaaaaaa", "aaaaaaaaaaaaaaa", "This password is too simple."},
		{"alice", firstPassword, "other confirmation", "The passwords do not match."},
		{"alice", temporary, temporary, "Choose a different password."},
	} {
		failed := h.send(h.request(http.MethodPost, "/setup"+query, url.Values{
			"username": {tc.name}, "password": {tc.password}, "confirm": {tc.confirm}, "csrf": {token},
		}, flow, setup))
		if failed.Code != 400 || !strings.Contains(failed.Body.String(), tc.message) ||
			!strings.Contains(failed.Body.String(), `value="`+tc.name+`"`) || strings.Contains(failed.Body.String(), tc.password) {
			t.Fatalf("setup error for %q: %d", tc.message, failed.Code)
		}
	}
	finished := h.send(h.request(http.MethodPost, "/setup"+query, url.Values{
		"username": {"alice"}, "password": {firstPassword}, "confirm": {firstPassword}, "csrf": {token},
	}, flow, setup))
	if finished.Code != 303 || finished.Header().Get("Location") != "/authorize/callback?id="+request.ID {
		t.Fatalf("bound setup did not complete request: %d", finished.Code)
	}
}

func TestActiveAccountPasswordSignIn(t *testing.T) {
	h := newAuthWeb(t, false)
	user, prior, _ := activateAccount(t, h.service, "alice")
	flow := h.send(h.request(http.MethodGet, "/login", nil)).Result().Cookies()[0]
	for _, name := range []string{"standalone", "bound request"} {
		t.Run(name, func(t *testing.T) {
			path, location, id := "/login", "/account", ""
			if name == "bound request" {
				request, err := h.requests.Create(t.Context(), account.AuthRequest{}, flow.Value)
				if err != nil {
					t.Fatal(err)
				}
				id = request.ID
				path += "?request=" + id
				location = "/authorize/callback?id=" + id
			}
			token := readCSRF(t, h.send(h.request(http.MethodGet, path, nil, flow)))
			result := h.send(h.request(http.MethodPost, path, url.Values{
				"username": {"alice"}, "password": {firstPassword}, "csrf": {token},
			}, flow))
			if result.Code != http.StatusSeeOther || result.Header().Get("Location") != location {
				t.Fatalf("sign-in status %d, location %q", result.Code, result.Header().Get("Location"))
			}
			cookies := result.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("expected session cookie, got %d cookies", len(cookies))
			}
			assertAuthCookie(t, cookies[0], "__Host-vela_auth", true, false)
			resolved, session, err := h.service.Resolve(t.Context(), cookies[0].Value)
			if err != nil || resolved.ID != user.ID || session.ID == prior.ID || session.Kind != "full" {
				t.Fatalf("expected a new full session: %v", err)
			}
			if id != "" {
				stored, err := h.db.AuthRequestByID(t.Context(), id)
				if err != nil || stored.SessionID == nil || *stored.SessionID != session.ID {
					t.Fatalf("request associated with wrong session: %v", err)
				}
			}
		})
	}
}

func TestAccountRestoresMissingFlowCookie(t *testing.T) {
	h := newAuthWeb(t, false)
	_, _, token := activateAccount(t, h.service, "alice")
	session := &http.Cookie{Name: "__Host-vela_auth", Value: token}
	result := h.send(h.request(http.MethodGet, "/account", nil, session))
	cookies := result.Result().Cookies()
	if result.Code != http.StatusOK || len(cookies) != 1 {
		t.Fatalf("expected restored flow cookie, status %d, cookies %d", result.Code, len(cookies))
	}
	assertAuthCookie(t, cookies[0], "__Host-vela_auth_flow", true, true)
	if !account.ValidBinding(cookies[0].Value) {
		t.Fatal("invalid restored binding")
	}
	kept := h.send(h.request(http.MethodGet, "/account", nil, session, cookies[0]))
	if kept.Code != http.StatusOK || len(kept.Result().Cookies()) != 0 {
		t.Fatal("existing binding was replaced")
	}
}

func TestDirectoryLookup(t *testing.T) {
	h := newAuthWeb(t, false)
	protocol, err := provider.New(t.Context(), provider.Options{Issuer: authOrigin, ClientID: "vela", ClientSecret: "fixture client secret",
		RedirectURI: clientOrigin + "/_vela/auth/callback", Idle: time.Hour}, h.db, func() time.Time { return h.now })
	if err != nil {
		t.Fatal(err)
	}
	h.directory = protocol.AuthorizeDirectoryClient
	h.attach(t)
	pending, _ := prepareAccount(t, h.service, "pending")
	active, _, _ := activateAccount(t, h.service, "active")
	prepareAccount(t, h.service, "disabled")
	if _, err = h.service.SetDisabled(t.Context(), "disabled", true); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		status int
		want   account.User
	}{
		{"pending", 200, pending}, {"ACTIVE", 200, active},
		{"disabled", 404, account.User{}}, {"missing", 404, account.User{}},
	} {
		request := h.request(http.MethodPost, "/directory/lookup", url.Values{"username": {tc.name}})
		request.SetBasicAuth("vela", "fixture client secret")
		result := h.send(request)
		if result.Code != tc.status {
			t.Fatalf("lookup %s: %d", tc.name, result.Code)
		}
		if tc.status == http.StatusOK {
			var got map[string]string
			err := json.Unmarshal(result.Body.Bytes(), &got)
			if err != nil || got["sub"] != tc.want.ID || got["preferred_username"] != tc.want.Username {
				t.Fatalf("lookup %s: body %q, decode error %v; want subject %q and username %q", tc.name, result.Body.String(), err, tc.want.ID, tc.want.Username)
			}
		}
	}
	if res := h.send(h.request(http.MethodGet, "/directory/lookup", nil)); res.Code != 405 {
		t.Fatalf("GET status %d", res.Code)
	}
	for i := range 11 {
		request := h.request(http.MethodPost, "/directory/lookup", url.Values{"username": {"active"}})
		request.SetBasicAuth("vela", "incorrect")
		want := 401
		if i == 10 {
			want = 429
		}
		res := h.send(request)
		if res.Code != want || i == 10 && res.Header().Get("Retry-After") == "" {
			t.Fatalf("invalid credentials attempt %d: %d", i, res.Code)
		}
	}
	page := h.send(h.request(http.MethodGet, "/login", nil))
	flow := page.Result().Cookies()[0]
	login := url.Values{"username": {"active"}, "password": {strings.Repeat("x", 1025)}, "csrf": {readCSRF(t, page)}}
	sameIP := h.send(h.request(http.MethodPost, "/login", login, flow))
	if sameIP.Code != http.StatusTooManyRequests || sameIP.Header().Get("Retry-After") == "" {
		t.Fatalf("login from throttled IP: HTTP %d, headers %v", sameIP.Code, sameIP.Header())
	}
	otherIP := h.request(http.MethodPost, "/login", login, flow)
	otherIP.RemoteAddr = "192.0.2.21:1234"
	if res := h.send(otherIP); res.Code != http.StatusUnauthorized {
		t.Fatalf("login from another IP: HTTP %d", res.Code)
	}
}
