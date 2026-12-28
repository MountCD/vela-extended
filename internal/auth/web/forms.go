package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
)

func (s *server) cookieName(flow bool) string {
	name := "vela_auth"
	if flow {
		name += "_flow"
	}
	if !s.options.Insecure {
		name = "__Host-" + name
	}
	return name
}

func (s *server) cookie(r *http.Request, flow bool) string {
	cookies := r.CookiesNamed(s.cookieName(flow))
	if len(cookies) == 1 && account.ValidBinding(cookies[0].Value) {
		return cookies[0].Value
	}
	return ""
}

func (s *server) setCookie(w http.ResponseWriter, flow bool, token string, expiry time.Time) {
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(flow), Value: token, Path: "/", // #nosec G124 -- explicit loopback development mode may disable Secure
		Secure: !s.options.Insecure, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: expiry})
}

func csrf(binding string) string {
	hash := sha256.Sum256([]byte("vela-auth-csrf:" + binding))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func (s *server) checkPost(w http.ResponseWriter, r *http.Request, binding string, hasRequest bool) bool {
	site := r.Header.Values("Sec-Fetch-Site")
	origin := r.Header.Values("Origin")
	sameOrigin := len(site) == 1 && site[0] == "same-origin"
	matchingOrigin := len(site) == 0 && len(origin) == 1 && origin[0] == s.options.Issuer
	if !sameOrigin && !matchingOrigin {
		s.errorPage(w, http.StatusForbidden, "Forbidden", "")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.errorPage(w, http.StatusRequestEntityTooLarge, "Request too large", "")
		} else {
			s.errorPage(w, http.StatusBadRequest, "Invalid form", "")
		}
		return false
	}
	if hasRequest && binding == "" {
		s.expired(w)
		return false
	}
	tokens := r.PostForm["csrf"]
	if binding == "" || len(tokens) != 1 || subtle.ConstantTimeCompare([]byte(tokens[0]), []byte(csrf(binding))) != 1 {
		s.errorPage(w, http.StatusForbidden, "Forbidden", "")
		return false
	}
	return true
}

func redirect(w http.ResponseWriter, location string) {
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusSeeOther)
}

func requestURL(path, key, value string) string {
	if value == "" {
		return path
	}
	return path + "?" + url.Values{key: []string{value}}.Encode()
}

func (s *server) form(w http.ResponseWriter, r *http.Request, ip netip.Addr, post bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	requests, hasRequest := query["request"]
	hasRequest = hasRequest || err != nil
	binding := s.cookie(r, true)
	if post && !s.checkPost(w, r, binding, hasRequest) {
		return
	}
	var request account.AuthRequest
	if hasRequest {
		if err != nil || len(requests) != 1 {
			s.expired(w)
			return
		}
		request, err = s.requests.ByID(r.Context(), requests[0], binding)
		if err != nil {
			s.requestError(w, err)
			return
		}
	}
	if binding == "" {
		binding = account.NewBinding()
		s.setCookie(w, true, binding, time.Time{})
	}
	data := page{Kind: r.URL.Path[1:], Action: requestURL(r.URL.Path, "request", request.ID), CSRF: csrf(binding)}
	if data.Kind == "setup" {
		s.setup(w, r, ip, post, request, data)
		return
	}
	data.Title = "Sign in"
	if !post {
		if r.Method == http.MethodGet && request.ID != "" && !request.ForceLogin {
			_, session, resolveErr := s.accounts.Resolve(r.Context(), s.cookie(r, false))
			if resolveErr == nil {
				s.complete(w, r, request.ID, session.ID)
				return
			}
			if !errors.Is(resolveErr, account.ErrNotSignedIn) {
				s.requestError(w, resolveErr)
				return
			}
		}
		s.render(w, http.StatusOK, data)
		return
	}
	data.Username = r.PostForm.Get("username")
	session, token, err := s.accounts.SignIn(r.Context(), account.SignInInput{
		Username: data.Username, Password: r.PostForm.Get("password"), UserAgent: r.UserAgent(), IP: ip,
	})
	switch {
	case errors.Is(err, account.ErrInvalidCredentials):
		var failure account.SignInFailure
		if errors.As(err, &failure) && failure.AccountID != "" {
			s.logger.Info("sign_in_failed", "account_id", failure.AccountID)
		} else {
			s.logger.Info("sign_in_failed")
		}
		data.Message, data.FirstInvalid = "The username or password is incorrect.", "username"
		s.render(w, http.StatusUnauthorized, data)
	case err != nil:
		s.formError(w, data, err)
	default:
		s.logger.Info("sign_in", "account_id", session.UserID)
		s.setCookie(w, false, token, session.ExpiresAt)
		if session.Kind == "setup" {
			redirect(w, requestURL("/setup", "request", request.ID))
		} else {
			s.complete(w, r, request.ID, session.ID)
		}
	}
}

func (s *server) setup(w http.ResponseWriter, r *http.Request, ip netip.Addr, post bool, request account.AuthRequest, data page) {
	token := s.cookie(r, false)
	user, _, err := s.accounts.ResolveSetup(r.Context(), token)
	switch {
	case errors.Is(err, account.ErrNotSignedIn):
		redirect(w, requestURL("/login", "request", request.ID))
		return
	case err != nil:
		s.requestError(w, err)
		return
	}
	data.Title, data.Username = "Set up your account", user.Username
	if !post {
		s.render(w, http.StatusOK, data)
		return
	}
	data.Username = r.PostForm.Get("username")
	session, newToken, err := s.accounts.FinishSetup(r.Context(), token, account.SetupInput{
		Username: data.Username, Password: r.PostForm.Get("password"), ConfirmPassword: r.PostForm.Get("confirm"), IP: ip,
	})
	switch {
	case errors.Is(err, account.ErrNotSignedIn):
		redirect(w, requestURL("/login", "request", request.ID))
	case err != nil:
		s.formError(w, data, err)
	default:
		s.logger.Info("setup_done", "account_id", session.UserID)
		s.setCookie(w, false, newToken, session.ExpiresAt)
		s.complete(w, r, request.ID, session.ID)
	}
}

func setRetryAfter(w http.ResponseWriter, wait time.Duration) {
	seconds := (wait + time.Second - 1) / time.Second
	w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
}

func (s *server) formError(w http.ResponseWriter, data page, err error) {
	var throttle account.ErrThrottled
	var weak account.ErrWeakPassword
	switch {
	case errors.As(err, &throttle):
		setRetryAfter(w, throttle.RetryAfter)
		data.Message, data.FirstInvalid = throttle.Error(), "password"
		s.render(w, http.StatusTooManyRequests, data)
	case errors.Is(err, account.ErrInvalidUsername):
		data.Message, data.FirstInvalid = "Use letters, digits, dots, dashes and underscores.", "username"
		s.render(w, http.StatusBadRequest, data)
	case errors.Is(err, account.ErrUsernameTaken):
		data.Message, data.FirstInvalid = "This username is taken.", "username"
		s.render(w, http.StatusBadRequest, data)
	case errors.As(err, &weak):
		data.Message, data.FirstInvalid = weak.Reason, "password"
		if weak.Reason == "The passwords do not match." {
			data.FirstInvalid = "confirm"
		}
		s.render(w, http.StatusBadRequest, data)
	default:
		s.requestError(w, err)
	}
}

func (s *server) requestError(w http.ResponseWriter, err error) {
	if errors.Is(err, account.ErrExpiredRequest) {
		s.expired(w)
	} else {
		s.errorPage(w, http.StatusInternalServerError, "Something went wrong", "")
	}
}

func (s *server) complete(w http.ResponseWriter, r *http.Request, requestID, sessionID string) {
	if requestID == "" {
		redirect(w, "/account")
		return
	}
	if err := s.requests.Complete(r.Context(), requestID, sessionID); err != nil {
		s.requestError(w, err)
		return
	}
	redirect(w, requestURL("/authorize/callback", "id", requestID))
}

func (s *server) account(w http.ResponseWriter, r *http.Request) {
	user, _, err := s.accounts.Resolve(r.Context(), s.cookie(r, false))
	switch {
	case errors.Is(err, account.ErrNotSignedIn):
		redirect(w, "/login")
	case err != nil:
		s.requestError(w, err)
	default:
		if r.Method == http.MethodGet && s.cookie(r, true) == "" {
			s.setCookie(w, true, account.NewBinding(), time.Time{})
		}
		s.render(w, http.StatusOK, page{Title: "Account", Message: user.Username})
	}
}
