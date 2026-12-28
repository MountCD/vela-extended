package web

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func (s *server) trusted(ip netip.Addr) bool {
	for _, prefix := range s.options.TrustedProxies {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *server) clientIP(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, _ := netip.ParseAddr(host)
	peer = peer.Unmap()
	if !s.trusted(peer) {
		return peer, false
	}
	if ip, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
		return ip.Unmap(), true
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		if ip = ip.Unmap(); !s.trusted(ip) {
			return ip, true
		}
	}
	return peer, true
}

type response struct {
	http.ResponseWriter
	status int
}

func (w *response) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *response) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (s *server) serve(raw http.ResponseWriter, r *http.Request) {
	start := time.Now()
	w := &response{ResponseWriter: raw}
	ip, trusted := s.clientIP(r)
	id := r.Header.Get("X-Request-ID")
	if !trusted || !requestIDPattern.MatchString(id) {
		var random [16]byte
		rand.Read(random[:])
		id = hex.EncodeToString(random[:])
	}
	route := "unknown"
	method := "other"
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost:
		method = r.Method
	}
	h := w.Header()
	h.Set("X-Request-ID", id)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'self' "+s.options.ClientURL+"; frame-ancestors 'none'")
	defer func() {
		if recover() != nil && w.status == 0 {
			s.errorPage(w, http.StatusInternalServerError, "Something went wrong", "")
		}
		s.logger.Info("request", "method", method, "route", route, "status", w.status,
			"duration", time.Since(start), "ip", ip.String(), "request_id", id)
	}()
	switch r.URL.Path {
	case "/login", "/setup":
		route = r.URL.Path
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			s.form(w, r, ip, false)
		case http.MethodPost:
			s.form(w, r, ip, true)
		default:
			s.methodNotAllowed(w, "GET, HEAD, POST")
		}
	case "/directory/lookup":
		route = r.URL.Path
		s.directory(w, r, ip)
	case "/", "/account", "/account/username", "/account/password", "/account/sessions/revoke", "/logout":
		route = r.URL.Path
		s.accountRoute(w, r, ip)
	case "/healthz", "/assets/style.css", "/assets/favicon.svg":
		route = r.URL.Path
		if method != http.MethodGet && method != http.MethodHead {
			s.methodNotAllowed(w, "GET, HEAD")
			return
		}
		switch route {
		case "/healthz":
			s.health(w, r)
		default:
			s.serveAsset(w, r)
		}
	case "/authorize", "/authorize/callback", "/token", "/userinfo", "/revoke", "/jwks", "/.well-known/openid-configuration":
		if s.options.Protocol != nil {
			route = r.URL.Path
			s.options.Protocol(w, r, s.expired)
			return
		}
		s.errorPage(w, http.StatusNotFound, "Page not found", "")
	default:
		s.errorPage(w, http.StatusNotFound, "Page not found", "")
	}
}

func (s *server) methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	s.errorPage(w, http.StatusMethodNotAllowed, "Method not allowed", "")
}
