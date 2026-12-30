package web

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/netip"

	"go.xchunk.org/vela/internal/auth/account"
)

func directoryError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func (s *server) directory(w http.ResponseWriter, r *http.Request, ip netip.Addr) {
	if s.options.DirectoryClient == nil {
		directoryError(w, http.StatusNotFound, "not_found")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		directoryError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	finish, err := s.accounts.ReserveDirectoryLookup(ip)
	if err != nil {
		var throttle account.ErrThrottled
		if errors.As(err, &throttle) {
			setRetryAfter(w, throttle.RetryAfter)
		}
		directoryError(w, http.StatusTooManyRequests, "too_many_requests")
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok || len(r.Header.Values("Authorization")) != 1 || s.options.DirectoryClient(r.Context(), id, secret) != nil {
		finish(true)
		w.Header().Set("WWW-Authenticate", `Basic realm="vela-auth"`)
		directoryError(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	finish(false)
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err != nil || kind != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" || r.ParseForm() != nil ||
		len(r.PostForm) != 1 || len(r.PostForm["username"]) != 1 {
		directoryError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	user, err := s.accounts.Info(r.Context(), r.PostForm.Get("username"))
	if errors.Is(err, account.ErrUnknownUser) || user.Disabled {
		directoryError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		directoryError(w, http.StatusInternalServerError, "internal")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"sub": user.ID, "preferred_username": user.Username})
}
