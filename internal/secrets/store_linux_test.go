//go:build linux

package secrets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

type fakeRunner struct {
	args  [][]string
	stdin []string
	out   []byte
	err   error
}

func (f *fakeRunner) Run(_ context.Context, args []string, stdin string) ([]byte, error) {
	f.args = append(f.args, slices.Clone(args))
	f.stdin = append(f.stdin, stdin)
	return f.out, f.err
}

func TestLinuxPutBuildsSecretToolStoreCommand(t *testing.T) {
	f := &fakeRunner{}
	store := SecretTool{Runner: f}
	if err := store.Put(t.Context(), "profile-1", "super-secret-key"); err != nil {
		t.Fatal(err)
	}
	want := []string{"store", "--label=Sasmita", "service", "Sasmita", "account", "profile-1"}
	if len(f.args) != 1 || !slices.Equal(f.args[0], want) {
		t.Fatalf("args = %v, want %v", f.args, want)
	}
	if strings.Contains(fmt.Sprint(f.args[0]), "super-secret-key") {
		t.Fatalf("secret leaked into argv: %v", f.args[0])
	}
	if f.stdin[0] != "super-secret-key" {
		t.Fatalf("secret was not supplied on stdin: %q", f.stdin[0])
	}
}

func TestLinuxGetBuildsSecretToolLookupCommand(t *testing.T) {
	f := &fakeRunner{out: []byte("super-secret-key\r\n")}
	store := SecretTool{Runner: f}
	got, err := store.Get(t.Context(), "profile-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "super-secret-key" {
		t.Fatalf("Get = %q", got)
	}
	want := []string{"lookup", "service", "Sasmita", "account", "profile-1"}
	if len(f.args) != 1 || !slices.Equal(f.args[0], want) {
		t.Fatalf("args = %v, want %v", f.args, want)
	}
	if f.stdin[0] != "" {
		t.Fatalf("lookup stdin = %q, want empty", f.stdin[0])
	}
}

func TestLinuxDeleteBuildsSecretToolClearCommand(t *testing.T) {
	f := &fakeRunner{}
	store := SecretTool{Runner: f}
	if err := store.Delete(t.Context(), "profile-1"); err != nil {
		t.Fatal(err)
	}
	want := []string{"clear", "service", "Sasmita", "account", "profile-1"}
	if len(f.args) != 1 || !slices.Equal(f.args[0], want) {
		t.Fatalf("args = %v, want %v", f.args, want)
	}
}

func TestLinuxMapsMissingSecretToNotFound(t *testing.T) {
	f := &fakeRunner{err: errors.New("secret-tool: No matching secret found.")}
	store := SecretTool{Runner: f}
	if _, err := store.Get(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get error = %v, want ErrNotFound", err)
	}
	if err := store.Delete(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete error = %v, want ErrNotFound", err)
	}
}

func TestLinuxMissingBinaryFailsClosed(t *testing.T) {
	store := SecretTool{LookPath: func(string) (string, error) {
		return "", errors.New("executable file not found in $PATH")
	}}
	if err := store.Put(t.Context(), "ref", "super-secret-key"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Put error = %v, want ErrUnsupported", err)
	} else if strings.Contains(err.Error(), "super-secret-key") {
		t.Fatalf("error leaked secret: %v", err)
	}
	if _, err := store.Get(t.Context(), "ref"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Get error = %v, want ErrUnsupported", err)
	}
	if err := store.Delete(t.Context(), "ref"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Delete error = %v, want ErrUnsupported", err)
	}
}

func TestNewSelectsSecretTool(t *testing.T) {
	if _, ok := New().(SecretTool); !ok {
		t.Fatalf("New returned %T, want SecretTool", New())
	}
}
