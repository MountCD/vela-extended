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
