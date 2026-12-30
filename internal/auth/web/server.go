// Package web serves Vela Auth browser pages.
package web

import (
	"context"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"go.xchunk.org/vela/internal/auth/account"
)

// Options configures browser pages with validated origins and proxy settings.
type Options struct {
	DirectoryClient              func(context.Context, string, string) error
	Protocol                     func(http.ResponseWriter, *http.Request, func(http.ResponseWriter))
	Issuer, ClientURL, SiteTitle string
	Insecure                     bool
	TrustedProxies               []netip.Prefix
}

type server struct {
	options  Options
	accounts *account.Service
	requests *account.AuthRequests
	logger   *slog.Logger
	pages    *template.Template
	assets   map[string]asset
	ping     func(context.Context) error
}

//go:embed templates/*.html
var templates embed.FS

// New loads the built-in theme and constructs the account browser routes.
func New(opts Options, accounts *account.Service, requests *account.AuthRequests, logger *slog.Logger, ping func(context.Context) error) (http.Handler, error) {
	pages, err := template.New("").Funcs(template.FuncMap{"utc": func(value time.Time) string { return value.UTC().Format("2006-01-02 15:04 UTC") }}).ParseFS(templates, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("load account pages: %w", err)
	}
	assets, err := loadAssets()
	if err != nil {
		return nil, err
	}
	s := &server{options: opts, accounts: accounts, requests: requests, logger: logger, pages: pages, assets: assets, ping: ping}
	return http.HandlerFunc(s.serve), nil
}

type page struct {
	SignedIn                                                                      bool
	CurrentSession, ClientURL, StyleURL, IconURL, Notice                          string
	Sessions                                                                      []account.Session
	Site, Kind, Title, Message, Action, CSRF, Username, FirstInvalid, ContinueURL string
}

func (s *server) render(w http.ResponseWriter, status int, data page) {
	data.Site = s.options.SiteTitle
	data.ClientURL = s.options.ClientURL
	data.StyleURL = "/assets/style.css?v=" + s.assets["/assets/style.css"].hash
	data.IconURL = "/assets/favicon.svg?v=" + s.assets["/assets/favicon.svg"].hash
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.pages.ExecuteTemplate(w, "page.html", data); err != nil {
		s.logger.Error("account page write failed")
	}
}

func (s *server) errorPage(w http.ResponseWriter, status int, title, message string) {
	s.render(w, status, page{Title: title, Message: message, ContinueURL: s.options.ClientURL + "/_vela/auth/login"})
}

func (s *server) expired(w http.ResponseWriter) {
	s.errorPage(w, http.StatusBadRequest, "This sign-in has expired", "Start again from Vela.")
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if s.ping(r.Context()) != nil {
		s.errorPage(w, http.StatusServiceUnavailable, "Unavailable", "")
		return
	}
	w.WriteHeader(http.StatusOK)
}
