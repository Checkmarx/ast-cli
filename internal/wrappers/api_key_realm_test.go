package wrappers

import (
	"net/url"
	"testing"
)

func TestIsSecureRealmScheme(t *testing.T) {
	tests := []struct {
		realm string
		want  bool
	}{
		{"https://iam.example.com/auth/realms/org", true},
		{"https://127.0.0.1:8443/auth/realms/org", true},
		{"http://127.0.0.1:8080/auth/realms/org", true},
		{"http://localhost:8080/auth/realms/org", true},
		{"http://[::1]:8080/auth/realms/org", true},
		{"http://iam.example.com/auth/realms/org", false},
		{"http://10.0.0.5/auth/realms/org", false},
		{"ftp://iam.example.com/auth/realms/org", false},
	}
	for _, tt := range tests {
		parsed, err := url.Parse(tt.realm)
		if err != nil {
			t.Fatalf("parse %q: %v", tt.realm, err)
		}
		if got := isSecureRealmScheme(parsed); got != tt.want {
			t.Errorf("isSecureRealmScheme(%q) = %v, want %v", tt.realm, got, tt.want)
		}
	}
}

func TestExchangeLoginAPIKey_RejectsPlainHTTPRealm(t *testing.T) {
	apiKey := unsignedJWT(map[string]interface{}{audienceClaimKey: "http://iam.example.com/auth/realms/organization"})
	token, err := ExchangeLoginAPIKey(apiKey)
	if err == nil || token != "" {
		t.Fatal("a non-loopback http realm must be rejected before any request is made")
	}
	if err.Error() != "API key has an invalid IAM realm URL" {
		t.Fatalf("unexpected error: %v", err)
	}
}
