package secrets

import (
	"context"
	"strings"
)

// Keychain stores credentials in the macOS Keychain via the `security` CLI.
// The secret is supplied on stdin, never in argv where it would be visible in
// the process list.
type Keychain struct {
	Service string
	Runner  Runner
}

func (k Keychain) runner() Runner {
	if k.Runner != nil {
		return k.Runner
	}
	return execRunner{Binary: "/usr/bin/security"}
}

func (k Keychain) service() string {
	if k.Service != "" {
		return k.Service
	}
	return "Sasmita"
}

func (k Keychain) Put(ctx context.Context, ref, value string) error {
	_, err := k.runner().Run(ctx, []string{
		"add-generic-password", "-a", ref, "-s", k.service(), "-T", "", "-U", "-w",
	}, value)
	return err
}

func (k Keychain) Get(ctx context.Context, ref string) (string, error) {
	out, err := k.runner().Run(ctx, []string{
		"find-generic-password", "-a", ref, "-s", k.service(), "-w",
	}, "")
	if err != nil {
		return "", mapNotFound(err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func (k Keychain) Delete(ctx context.Context, ref string) error {
	_, err := k.runner().Run(ctx, []string{
		"delete-generic-password", "-a", ref, "-s", k.service(),
	}, "")
	return mapNotFound(err)
}
