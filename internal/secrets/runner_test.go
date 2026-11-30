package secrets

import (
	"errors"
	"testing"
)

func TestCredentialTargetSeparatesServiceAndRef(t *testing.T) {
	if got, want := credentialTarget("Sasmita", "profile-1"), "Sasmita:profile-1"; got != want {
		t.Fatalf("credentialTarget = %q, want %q", got, want)
	}
}

func TestMapNotFound(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"nil", nil, nil},
		{"keychain missing", errors.New("SecKeychainSearchCopyNext: The specified item could not be found in the keychain."), ErrNotFound},
		{"secret-tool missing", errors.New("secret-tool: No matching secret found."), ErrNotFound},
		{"wrapped", errors.New("lookup: No matching secret found"), ErrNotFound},
		{"other failure", errors.New("permission denied"), errors.New("permission denied")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mapNotFound(tc.err)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("mapNotFound = %v, want nil", got)
				}
				return
			}
			if tc.want == ErrNotFound {
				if !errors.Is(got, ErrNotFound) {
					t.Fatalf("mapNotFound = %v, want ErrNotFound", got)
				}
				return
			}
			if got == nil || got.Error() != tc.want.Error() {
				t.Fatalf("mapNotFound = %v, want %v", got, tc.want)
			}
		})
	}
}

// Compile-time proof that the constructors and the interface agree on every
// platform build; New() is further exercised in secrets_test.go.
var (
	_ Store = New()
	_ Store = NewKeychain()
)
