package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	var metadata struct {
		Issuer string   `json:"issuer"`
		Claims []string `json:"claims_supported"`
	}
	err := json.Unmarshal(response.Body.Bytes(), &metadata)
	expected := []string{"iss", "sub", "aud", "exp", "iat", "auth_time", "nonce", "amr", "at_hash", "azp", "preferred_username", "client_id", "c_hash"}
	if err != nil || metadata.Issuer != issuer || !reflect.DeepEqual(metadata.Claims, expected) {
		t.Fatalf("incorrect discovery claims: %+v, %v", metadata, err)
	}
}
