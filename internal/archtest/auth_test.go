package archtest

import (
	"os/exec"
	"strings"
	"testing"
)

func TestAuthBoundaries(t *testing.T) {
	auth := module + "/internal/auth/"
	allowed := map[string][]string{
		module + "/cmd/vela-auth": {auth + "authcmd"},
		auth + "authcmd":          {auth, "github.com/spf13/cobra", "github.com/spf13/pflag"},
		auth + "config":           {module + "/api", "github.com/spf13/pflag"},
		auth + "store":            {auth + "model", "modernc.org/sqlite"},
		auth + "model":            {},
		auth + "account":          {auth + "model", "github.com/oklog/ulid/v2", "golang.org/x/crypto", "golang.org/x/text/unicode/norm"},
		auth + "provider":         {auth + "model", auth + "account", "github.com/zitadel/oidc/v3", "github.com/go-jose/go-jose/v4", "github.com/oklog/ulid/v2"},
		auth + "web":              {auth + "account", module + "/internal/index"},
		auth + "adminsock":        {auth + "account", "golang.org/x/sys/unix"},
		auth + "adminclient":      {},
	}
	format := `{{.ImportPath}} {{join .Imports " "}}|{{join .TestImports " "}} {{join .XTestImports " "}}`
	out, err := exec.Command("go", "list", "-f", format, module+"/cmd/vela-auth", auth+"...").CombinedOutput()
	if err != nil {
		t.Fatalf("list auth imports: %v\n%s", err, out)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		production, tests, _ := strings.Cut(line, "|")
		fields := strings.Fields(production)
		pkg, imports := fields[0], fields[1:]
		for _, imp := range strings.Fields(tests) {
			if pkg == auth+"authcmd" && imp == "github.com/coreos/go-oidc/v3/oidc" {
				continue
			}
			imports = append(imports, imp)
		}
		prefixes, known := allowed[pkg]
		if !known {
			t.Errorf("auth package has no import rule: %s", pkg)
			continue
		}
		for _, imp := range imports {
			first, _, _ := strings.Cut(imp, "/")
			if !strings.Contains(first, ".") {
				if pkg == auth+"account" && imp == "database/sql" {
					t.Errorf("%s imports %s instead of using the repository interface", pkg, imp)
				}
				continue
			}
			if !matchesImport(imp, prefixes) {
				t.Errorf("%s may not import %s", pkg, imp)
			}
		}
	}
}

func matchesImport(imp string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if imp == prefix || strings.HasPrefix(imp, strings.TrimSuffix(prefix, "/")+"/") {
			return true
		}
	}
	return false
}

func TestCLIsDoNotLinkAuthServer(t *testing.T) {
	for _, cmd := range []string{"vela", "velad"} {
		t.Run(cmd, func(t *testing.T) {
			out, err := exec.Command("go", "list", "-deps", module+"/cmd/"+cmd).CombinedOutput()
			if err != nil {
				t.Fatalf("list dependencies: %v\n%s", err, out)
			}
			denied := []string{"github.com/zitadel/", "github.com/go-webauthn/", module + "/internal/auth/store"}
			if cmd == "vela" {
				denied = append(denied, "github.com/coreos/go-oidc")
			}
			for _, dep := range strings.Fields(string(out)) {
				if matchesImport(dep, denied) {
					t.Errorf("%s linked forbidden auth dependency %s", cmd, dep)
				}
			}
		})
	}
}
