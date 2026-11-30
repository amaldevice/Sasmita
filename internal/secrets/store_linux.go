//go:build linux

package secrets

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

const secretToolBinary = "secret-tool"

// SecretTool stores credentials in libsecret via the `secret-tool` CLI. The
// secret is supplied on stdin; only the service and account appear in argv.
type SecretTool struct {
	Service  string
	Runner   Runner
	LookPath func(string) (string, error)
}

var _ Store = SecretTool{}

// New returns the credential store for the current platform: libsecret via
// `secret-tool`. If the binary is absent, operations fail closed with
// ErrUnsupported; there is no plaintext fallback.
func New() Store { return SecretTool{} }

// NewKeychain is the historical name of New; existing call sites keep using it.
func NewKeychain() Store { return New() }

func (s SecretTool) service() string {
	if s.Service != "" {
		return s.Service
	}
	return "Sasmita"
}

func (s SecretTool) runner() (Runner, error) {
	if s.Runner != nil {
		return s.Runner, nil
	}
	lookPath := s.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if _, err := lookPath(secretToolBinary); err != nil {
		return nil, fmt.Errorf("secret-tool is not installed: %w", ErrUnsupported)
	}
	return execRunner{Binary: secretToolBinary}, nil
}

func (s SecretTool) selectors(ref string) []string {
	return []string{"service", s.service(), "account", ref}
}

func (s SecretTool) Put(ctx context.Context, ref, value string) error {
	runner, err := s.runner()
	if err != nil {
		return err
	}
	args := append([]string{"store", "--label=" + s.service()}, s.selectors(ref)...)
	_, err = runner.Run(ctx, args, value)
	return mapNotFound(err)
}

func (s SecretTool) Get(ctx context.Context, ref string) (string, error) {
	runner, err := s.runner()
	if err != nil {
		return "", err
	}
	out, err := runner.Run(ctx, append([]string{"lookup"}, s.selectors(ref)...), "")
	if err != nil {
		return "", mapNotFound(err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func (s SecretTool) Delete(ctx context.Context, ref string) error {
	runner, err := s.runner()
	if err != nil {
		return err
	}
	_, err = runner.Run(ctx, append([]string{"clear"}, s.selectors(ref)...), "")
	return mapNotFound(err)
}
