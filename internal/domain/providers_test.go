package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestAuthSchemeValid(t *testing.T) {
	for _, ok := range []AuthScheme{AuthDefault, AuthBearer, AuthXAPIKey, AuthAPIKey} {
		if !ok.Valid() {
			t.Errorf("%q should be valid", ok)
		}
	}
	if AuthScheme("basic").Valid() {
		t.Error("unknown scheme accepted")
	}
}

func TestValidateProviderHeaders(t *testing.T) {
	ok := map[string]string{"HTTP-Referer": "https://sasmita.app", "X-Title": "Sasmita", "anthropic-beta": "tools-2024"}
	if err := ValidateProviderHeaders(ok); err != nil {
		t.Fatalf("valid headers rejected: %v", err)
	}
	if err := ValidateProviderHeaders(nil); err != nil {
		t.Fatalf("nil headers rejected: %v", err)
	}

	many := map[string]string{}
	for i := range MaxProviderHeaders + 1 {
		many["X-H"+strings.Repeat("a", i+1)] = "v"
	}
	bad := map[string]map[string]string{
		"credential in Authorization": {"Authorization": "Bearer sk-1"},
		"credential any case":         {"x-API-key": "sk-1"},
		"azure key header":            {"Api-Key": "sk-1"},
		"cookie":                      {"Cookie": "a=b"},
		"reserved content type":       {"Content-Type": "text/plain"},
		"name with space":             {"X Title": "v"},
		"header injection":            {"X-Title": "v\r\nAuthorization: Bearer x"},
		"too many":                    many,
	}
	for name, headers := range bad {
		if err := ValidateProviderHeaders(headers); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%s: error = %v, want ErrInvalidArgument", name, err)
		}
	}
}
