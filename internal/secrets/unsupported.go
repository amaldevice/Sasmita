package secrets

import "context"

// unsupported is the fail-closed store for platforms without a credential
// backend. It never persists a secret in plaintext.
type unsupported struct{}

func (unsupported) Put(context.Context, string, string) error { return ErrUnsupported }
func (unsupported) Get(context.Context, string) (string, error) {
	return "", ErrUnsupported
}
func (unsupported) Delete(context.Context, string) error { return ErrUnsupported }
