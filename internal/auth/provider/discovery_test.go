package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

func TestDiscoveryIDTokenClaims(t *testing.T) {
	const issuer = "https://auth.example.com"
	handler := Discovery(issuer)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, issuer+"/.well-known/openid-configuration", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("discovery status %d", response.Code)
	}
	fixture, err := os.ReadFile("testdata/discovery.json")
	if err != nil {
		t.Fatal(err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(fixture, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("discovery differs from fixture: %s", response.Body.String())
	}
}
