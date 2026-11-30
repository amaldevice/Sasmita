//go:build darwin

package secrets

var _ Store = Keychain{}

// New returns the credential store for the current platform: the macOS
// Keychain via the `security` CLI.
func New() Store { return Keychain{} }

// NewKeychain is the historical name of New; existing call sites keep using it.
func NewKeychain() Store { return New() }
