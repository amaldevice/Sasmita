//go:build darwin

package secrets

import "testing"

func TestNewSelectsKeychain(t *testing.T) {
	if _, ok := New().(Keychain); !ok {
		t.Fatalf("New returned %T, want Keychain", New())
	}
	if _, ok := NewKeychain().(Keychain); !ok {
		t.Fatalf("NewKeychain returned %T, want Keychain", NewKeychain())
	}
}
