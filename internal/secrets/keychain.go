package secrets

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Keychain stores credentials in the macOS Keychain via the `security` CLI.
// The secret travels on stdin, never in argv where it would be visible in the
// process list.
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

// escapeArg quotes a value for the `security -i` command parser.
func escapeArg(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return `"` + value + `"`
}

func (k Keychain) Put(ctx context.Context, ref, value string) error {
	// `add-generic-password -w` prompts for the password and reads it through
	// the getpass buffer, which truncates anything past 128 bytes; a longer key
	// was stored silently truncated and every request answered 401. The
	// interactive `security -i` reads the whole command from stdin, so the
	// secret still stays out of argv without the prompt's length limit.
	if strings.ContainsAny(value, "\r\n") {
		return errors.New("keychain: secret contains a line break")
	}
	command := fmt.Sprintf("add-generic-password -a %s -s %s -T %s -U -w %s\n",
		escapeArg(ref), escapeArg(k.service()), escapeArg(""), escapeArg(value))
	if _, err := k.runner().Run(ctx, []string{"-i"}, command); err != nil {
		return err
	}
	// `security -i` exits 0 even when a command inside it fails, so the write is
	// only trusted once the stored value reads back intact.
	stored, err := k.Get(ctx, ref)
	if err != nil {
		return err
	}
	if stored != value {
		return fmt.Errorf("keychain did not store the full secret for %s", ref)
	}
	return nil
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
