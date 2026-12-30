// Package config loads the Vela Auth flags and environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/pflag"

	"go.xchunk.org/vela/api"
)

// Config holds the validated identity server settings.
type Config struct {
	Listen, Issuer, ClientURL, ClientID, ClientSecret string
	RedirectURI, DB, Socket, SiteTitle, LogFormat     string
	TrustedProxies                                    []netip.Prefix
	SessionIdle, SessionMax                           time.Duration
	Insecure                                          bool
	LogLevel                                          slog.Level
}

type setting struct {
	env, flag, defaultValue, help string
}

var settings = []setting{
	{"LISTEN", "listen", ":9090", "HTTP listen address"},
	{"ISSUER", "issuer", "", "public identity server origin"},
	{"CLIENT_URL", "client-url", "", "public file server origin"},
	{"CLIENT_ID", "client-id", "vela", "OIDC client ID"},
	{"CLIENT_SECRET_FILE", "client-secret-file", "", "path to the OIDC client secret"},
	{"DB", "db", "/data/auth.sqlite", "identity database file"},
	{"SOCKET", "socket", "/socket/admin.sock", "local administration socket"},
	{"TRUSTED_PROXIES", "trusted-proxies", "127.0.0.0/8,::1/128", "trusted proxy addresses or CIDRs"},
	{"SESSION_IDLE", "session-idle", "7d", "session idle timeout"},
	{"SESSION_MAX", "session-max", "30d", "session absolute lifetime"},
	{"INSECURE", "insecure", "off", "enable local plain HTTP development (on or off)"},
	{"SITE_TITLE", "site-title", "Vela", "site title"},
	{"LOG_LEVEL", "log-level", "info", "log level: debug, info, warn or error"},
	{"LOG_FORMAT", "log-format", "json", "log format: json or text"},
}

// RegisterFlags adds the server settings to a flag set.
func RegisterFlags(fs *pflag.FlagSet) {
	for _, s := range settings {
		fs.String(s.flag, s.defaultValue, s.help)
	}
}

// Load checks all settings after applying flag, environment and default precedence.
func Load(fs *pflag.FlagSet, lookup func(string) (string, bool)) (*Config, error) {
	values := make(map[string]string, len(settings))
	var problems []error
	add := func(name, message string) {
		problems = append(problems, fmt.Errorf("VELA_AUTH_%s: %s", name, message))
	}
	for _, s := range settings {
		value := s.defaultValue
		if fromEnv, ok := lookup("VELA_AUTH_" + s.env); ok {
			value = fromEnv
		}
		if fs != nil && fs.Changed(s.flag) {
			fromFlag, err := fs.GetString(s.flag)
			if err != nil {
				add(s.env, "expected a string flag")
			} else {
				value = fromFlag
			}
		}
		values[s.env] = value
	}
	c := &Config{
		Listen: values["LISTEN"], ClientID: values["CLIENT_ID"], DB: values["DB"],
		Socket: values["SOCKET"], SiteTitle: values["SITE_TITLE"],
		LogFormat: strings.ToLower(strings.TrimSpace(values["LOG_FORMAT"])),
	}
	for _, name := range []string{"LISTEN", "CLIENT_ID", "DB", "SOCKET", "SITE_TITLE"} {
		if strings.TrimSpace(values[name]) == "" {
			add(name, "must not be empty")
		}
	}
	if c.Listen != "" {
		_, port, err := net.SplitHostPort(c.Listen)
		if _, parseErr := strconv.ParseUint(port, 10, 16); err != nil || parseErr != nil {
			add("LISTEN", "must be a host and numeric port")
		}
	}
	switch strings.ToLower(strings.TrimSpace(values["INSECURE"])) {
	case "on":
		c.Insecure = true
	case "off":
	default:
		add("INSECURE", "must be on or off")
	}
	issuer, err := parseOrigin(values["ISSUER"], c.Insecure)
	if err != nil {
		add("ISSUER", err.Error())
	}
	client, err := parseOrigin(values["CLIENT_URL"], c.Insecure)
	if err != nil {
		add("CLIENT_URL", err.Error())
	}
	if issuer != nil && client != nil {
		c.Issuer, c.ClientURL = issuer.String(), client.String()
		if canonicalHost(issuer.Hostname()) == canonicalHost(client.Hostname()) {
			add("CLIENT_URL", "must use a different host from the issuer")
		}
		c.RedirectURI = c.ClientURL + "/_vela/auth/callback"
	}
	secretPath := values["CLIENT_SECRET_FILE"]
	if secretPath == "" {
		add("CLIENT_SECRET_FILE", "is required")
	} else if secret, err := os.ReadFile(secretPath); err != nil { // #nosec G304 -- operator-configured secret file
		add("CLIENT_SECRET_FILE", "cannot read secret file")
	} else {
		c.ClientSecret = strings.TrimSpace(string(secret))
		if !utf8.ValidString(c.ClientSecret) || utf8.RuneCountInString(c.ClientSecret) < 32 {
			add("CLIENT_SECRET_FILE", "must contain at least 32 characters after trimming")
		}
	}
	c.TrustedProxies, err = parseProxies(values["TRUSTED_PROXIES"])
	if err != nil {
		add("TRUSTED_PROXIES", err.Error())
	}
	c.SessionIdle, err = api.ParseDuration(values["SESSION_IDLE"])
	if err != nil || c.SessionIdle <= 0 {
		add("SESSION_IDLE", "must be a positive duration")
	}
	c.SessionMax, err = api.ParseDuration(values["SESSION_MAX"])
	if err != nil || c.SessionMax <= 0 {
		add("SESSION_MAX", "must be a positive duration")
	}
	if c.SessionMax > 0 && c.SessionIdle > c.SessionMax {
		add("SESSION_IDLE", "must not exceed VELA_AUTH_SESSION_MAX")
	}
	if err := c.LogLevel.UnmarshalText([]byte(strings.TrimSpace(values["LOG_LEVEL"]))); err != nil {
		add("LOG_LEVEL", "must be a valid log level")
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		add("LOG_FORMAT", "must be json or text")
	}
	if err := errors.Join(problems...); err != nil {
		return nil, err
	}
	return c, nil
}

func parseOrigin(value string, insecure bool) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" ||
		u.ForceQuery || strings.ContainsAny(value, "?#") || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("must be a bare origin without credentials, path, query or fragment")
	}
	if port := u.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return nil, errors.New("origin port must be between 1 and 65535")
		}
	}
	if !validOriginHost(u) {
		return nil, errors.New("origin host must be an ASCII DNS name or a standard IP literal")
	}
	if !insecure {
		if u.Scheme != "https" {
			return nil, errors.New("must use https")
		}
		return u, nil
	}
	host := strings.ToLower(u.Hostname())
	address, err := netip.ParseAddr(host)
	loopback := host == "localhost" || strings.HasSuffix(host, ".localhost") || (err == nil && address.Unmap().IsLoopback())
	if u.Scheme != "http" || !loopback {
		return nil, errors.New("in insecure mode must use http on a loopback host")
	}
	return u, nil
}

var (
	dnsLabel      = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	numericSuffix = regexp.MustCompile(`^(?:[0-9]+|0[xX][0-9A-Fa-f]*)$`)
)

func validOriginHost(u *url.URL) bool {
	host := u.Hostname()
	bracketed := strings.HasPrefix(u.Host, "[")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && bracketed == ip.Is6()
	}
	host = strings.TrimSuffix(host, ".")
	labels := strings.Split(host, ".")
	// Browsers interpret numeric final labels as IPv4, including obsolete forms.
	if bracketed || len(host) > 253 || numericSuffix.MatchString(labels[len(labels)-1]) {
		return false
	}
	for _, label := range labels {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func canonicalHost(host string) string {
	if address, err := netip.ParseAddr(host); err == nil {
		return address.Unmap().String()
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// Keep address and CIDR handling consistent with the file server.
func parseProxies(value string) ([]netip.Prefix, error) {
	var proxies []netip.Prefix
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var prefix netip.Prefix
		var err error
		if strings.Contains(part, "/") {
			prefix, err = netip.ParsePrefix(part)
		} else {
			var address netip.Addr
			address, err = netip.ParseAddr(part)
			prefix = netip.PrefixFrom(address, address.BitLen())
		}
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", part, err)
		}
		proxies = append(proxies, prefix.Masked())
	}
	return proxies, nil
}
