package web

import (
	"errors"
	"net/http"
	"net/netip"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
)

func (s *server) accountRoute(w http.ResponseWriter, r *http.Request, ip netip.Addr) {
	method := r.Method
	post := method == http.MethodPost
	read := method == http.MethodGet || method == http.MethodHead
	switch r.URL.Path {
	case "/", "/account":
		if !read {
			s.methodNotAllowed(w, "GET, HEAD")
			return
		}
	case "/account/sessions/revoke":
		if !post {
			s.methodNotAllowed(w, "POST")
			return
		}
	default:
		if !read && !post {
			s.methodNotAllowed(w, "GET, HEAD, POST")
			return
		}
	}
	if r.URL.Path == "/" {
		redirect(w, "/account")
		return
	}

	token, binding := s.cookie(r, false), s.cookie(r, true)
	if r.URL.Path == "/logout" {
		if post && !s.checkPost(w, r, binding, false) {
			return
		}
		s.logout(w, r, token, binding)
		return
	}
	resolve := s.accounts.Resolve
	if !read || method == http.MethodHead {
		resolve = s.accounts.InspectSession
	}
	user, session, err := resolve(r.Context(), token)
	if errors.Is(err, account.ErrNotSignedIn) {
		redirect(w, "/login")
		return
	}
	if err != nil {
		s.requestError(w, err)
		return
	}
	if post && !s.checkPost(w, r, binding, false) {
		return
	}
	binding = s.ensureFlowCookie(w, r, binding)
	data := page{SignedIn: true, Title: "Account", Username: user.Username, CSRF: csrf(binding), CurrentSession: session.ID}
	switch r.URL.Path {
	case "/account":
		s.showAccount(w, r, user.ID, data)
	case "/account/sessions/revoke":
		s.revoke(w, r, token, user, session, data)
	default:
		s.changeCredentials(w, r, ip, token, user, session, data)
	}
}

func (s *server) ensureFlowCookie(w http.ResponseWriter, r *http.Request, binding string) string {
	if binding == "" && r.Method == http.MethodGet {
		binding = account.NewBinding()
		s.setCookie(w, true, binding, time.Time{})
	}
	return binding
}

func (s *server) showAccount(w http.ResponseWriter, r *http.Request, userID string, data page) {
	sessions, err := s.accounts.Sessions(r.Context(), userID)
	if err != nil {
		s.requestError(w, err)
		return
	}
	data.Kind, data.Title, data.Sessions = "account", "Account", sessions
	s.render(w, http.StatusOK, data)
}

func (s *server) changeCredentials(w http.ResponseWriter, r *http.Request, ip netip.Addr, token string, user account.User, session account.Session, data page) {
	nameChange := r.URL.Path == "/account/username"
	data.Title, data.Kind, data.Action = "Change password", "change-password", r.URL.Path
	if nameChange {
		data.Title, data.Kind = "Change username", "change-username"
	}
	if r.Method != http.MethodPost {
		s.render(w, http.StatusOK, data)
		return
	}
	ctx := r.Context()
	var err error
	if nameChange {
		data.Username = r.PostForm.Get("username")
		err = s.accounts.ChangeUsername(ctx, token, data.Username, r.PostForm.Get("current-password"), ip)
	} else {
		var newToken string
		newToken, err = s.accounts.ChangePassword(ctx, token, account.ChangePasswordInput{
			CurrentPassword: r.PostForm.Get("current-password"), NewPassword: r.PostForm.Get("password"),
			ConfirmPassword: r.PostForm.Get("confirm"), IP: ip,
		})
		if err == nil {
			s.setCookie(w, false, newToken, session.ExpiresAt)
		}
	}
	if errors.Is(err, account.ErrNotSignedIn) {
		redirect(w, "/login")
		return
	}
	if err != nil {
		s.formError(w, data, err)
		return
	}
	if nameChange {
		s.logger.Info("username_changed", "account_id", user.ID)
		data.Notice = "Username changed."
	} else {
		s.logger.Info("password_changed", "account_id", user.ID)
		data.Notice = "Password changed. Other sessions were signed out."
	}
	s.showAccount(w, r, user.ID, data)
}

func (s *server) revoke(w http.ResponseWriter, r *http.Request, token string, user account.User, session account.Session, data page) {
	ids, others := r.PostForm["id"], r.PostForm["others"]
	var target string
	switch {
	case len(ids) == 1 && ids[0] != "" && len(others) == 0:
		target = ids[0]
		if target == session.ID {
			s.errorPage(w, http.StatusNotFound, "Session not found", "")
			return
		}
	case len(ids) == 0 && len(others) == 1 && others[0] == "1":
	default:
		s.errorPage(w, http.StatusBadRequest, "Invalid form", "")
		return
	}
	err := s.accounts.RevokeBrowserSessions(r.Context(), token, target)
	switch {
	case errors.Is(err, account.ErrNotSignedIn):
		redirect(w, "/login")
	case errors.Is(err, account.ErrUnknownSession):
		s.errorPage(w, http.StatusNotFound, "Session not found", "")
	case err != nil:
		s.requestError(w, err)
	default:
		s.logger.Info("session_revoked", "account_id", user.ID)
		data.Notice = "Session signed out."
		s.showAccount(w, r, user.ID, data)
	}
}

func (s *server) logout(w http.ResponseWriter, r *http.Request, token, binding string) {
	user, _, err := s.accounts.InspectSession(r.Context(), token)
	if err != nil && !errors.Is(err, account.ErrNotSignedIn) {
		s.requestError(w, err)
		return
	}
	if r.Method != http.MethodPost {
		binding = s.ensureFlowCookie(w, r, binding)
		s.render(w, http.StatusOK, page{Title: "Sign out of Vela?", Kind: "logout", CSRF: csrf(binding), SignedIn: err == nil})
		return
	}
	if err := s.accounts.SignOut(r.Context(), token); err != nil {
		s.requestError(w, err)
		return
	}
	if user.ID != "" {
		s.logger.Info("session_revoked", "account_id", user.ID)
	}
	s.setCookie(w, false, "", time.Unix(1, 0).UTC())
	s.render(w, http.StatusOK, page{Title: "You are signed out.", ContinueURL: s.options.ClientURL})
}
