package config

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"
)

func validEnvironment(t *testing.T) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("  "+strings.Repeat("s", 32)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"VELA_AUTH_ISSUER": "https://auth.example.com", "VELA_AUTH_CLIENT_URL": "https://store.example.com",
		"VELA_AUTH_CLIENT_SECRET_FILE": path,
	}
}

func lookup(env map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
}

func TestLoadOriginsAndSecret(t *testing.T) {
	valid := validEnvironment(t)
	short := filepath.Join(t.TempDir(), "short")
	if err := os.WriteFile(short, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name      string
		overrides map[string]string
		wantError string
	}{
		{"valid", nil, ""},
		{"issuer path", map[string]string{"ISSUER": "https://auth.example.com/oidc"}, "VELA_AUTH_ISSUER"},
		{"issuer slash", map[string]string{"ISSUER": "https://auth.example.com/"}, "VELA_AUTH_ISSUER"},
		{"issuer query", map[string]string{"ISSUER": "https://auth.example.com?"}, "VELA_AUTH_ISSUER"},
		{"client fragment", map[string]string{"CLIENT_URL": "https://store.example.com#"}, "VELA_AUTH_CLIENT_URL"},
		{"credentials", map[string]string{"ISSUER": "https://user:password@auth.example.com"}, "VELA_AUTH_ISSUER"},
		{"secure mode http", map[string]string{"ISSUER": "http://auth.example.com"}, "VELA_AUTH_ISSUER"},
		{"insecure mode public", map[string]string{"INSECURE": "on", "ISSUER": "http://auth.example.com", "CLIENT_URL": "http://localhost"}, "VELA_AUTH_ISSUER"},
		{"insecure mode https", map[string]string{"INSECURE": "on", "ISSUER": "https://auth.localhost", "CLIENT_URL": "http://localhost"}, "VELA_AUTH_ISSUER"},
		{"insecure loopback", map[string]string{"INSECURE": "on", "ISSUER": "http://auth.localhost", "CLIENT_URL": "http://[::1]:8080"}, ""},
		{"same host different ports", map[string]string{"CLIENT_URL": "https://AUTH.example.com:8080"}, "VELA_AUTH_CLIENT_URL"},
		{"Unicode DNS name", map[string]string{"ISSUER": "https://bücher.example", "CLIENT_URL": "https://xn--bcher-kva.example"}, "VELA_AUTH_ISSUER"},
		{"Unicode DNS case fold", map[string]string{"ISSUER": "https://K.example"}, "VELA_AUTH_ISSUER"},
		{"ASCII IDNA name", map[string]string{"ISSUER": "https://xn--bcher-kva.example"}, ""},
		{"legacy IPv4 spelling", map[string]string{"ISSUER": "https://127.1", "CLIENT_URL": "https://127.0.0.1"}, "VELA_AUTH_ISSUER"},
		{"same IPv6 host", map[string]string{"INSECURE": "on", "ISSUER": "http://[::1]", "CLIENT_URL": "http://[0:0:0:0:0:0:0:1]:8080"}, "VELA_AUTH_CLIENT_URL"},
		{"IPv4-mapped loopback", map[string]string{"INSECURE": "on", "ISSUER": "http://127.0.0.1", "CLIENT_URL": "http://[::ffff:127.0.0.1]:8080"}, "VELA_AUTH_CLIENT_URL"},
		{"origin port above range", map[string]string{"ISSUER": "https://auth.example.com:65536"}, "VELA_AUTH_ISSUER"},
		{"zero origin port", map[string]string{"CLIENT_URL": "https://store.example.com:0"}, "VELA_AUTH_CLIENT_URL"},
		{"short secret", map[string]string{"CLIENT_SECRET_FILE": short}, "at least 32"},
		{"missing secret file", map[string]string{"CLIENT_SECRET_FILE": short + "-missing"}, "cannot read secret file"},
		{"missing setting", map[string]string{"CLIENT_SECRET_FILE": ""}, "is required"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := maps.Clone(valid)
			for key, value := range tt.overrides {
				env["VELA_AUTH_"+key] = value
			}
			cfg, err := Load(nil, lookup(env))
			if tt.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				if cfg.RedirectURI != cfg.ClientURL+"/_vela/auth/callback" || cfg.ClientSecret != strings.Repeat("s", 32) {
					t.Fatal("invalid redirect or trimmed secret")
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected error containing %q, got %v", tt.wantError, err)
			}
		})
	}
}

func TestLoadPrecedenceAndAllErrors(t *testing.T) {
	env := validEnvironment(t)
	env["VELA_AUTH_LISTEN"] = ":7777"
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	RegisterFlags(flags)
	if err := flags.Parse([]string{"--listen=:7788"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(flags, lookup(env))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":7788" || cfg.ClientID != "vela" || cfg.SessionIdle != 7*24*time.Hour || cfg.SessionMax != 30*24*time.Hour {
		t.Fatal("wrong precedence or defaults")
	}
	env["VELA_AUTH_ISSUER"] = "http://auth.example.com/path"
	env["VELA_AUTH_CLIENT_URL"] = "invalid"
	env["VELA_AUTH_CLIENT_SECRET_FILE"] = ""
	env["VELA_AUTH_TRUSTED_PROXIES"] = "invalid"
	env["VELA_AUTH_SESSION_IDLE"] = "0"
	env["VELA_AUTH_LOG_FORMAT"] = "invalid"
	_, err = Load(flags, lookup(env))
	if err == nil {
		t.Fatal("invalid configuration accepted")
	}
	for _, name := range []string{"ISSUER", "CLIENT_URL", "CLIENT_SECRET_FILE", "TRUSTED_PROXIES", "SESSION_IDLE", "LOG_FORMAT"} {
		if !strings.Contains(err.Error(), "VELA_AUTH_"+name) {
			t.Errorf("missing error for %s", name)
		}
	}
}
