//go:build !darwin && !windows && !linux

package secrets

var _ Store = unsupported{}

// New returns the fail-closed store on platforms without a credential backend.
func New() Store { return unsupported{} }

// NewKeychain is the historical name of New; existing call sites keep using it.
func NewKeychain() Store { return New() }
