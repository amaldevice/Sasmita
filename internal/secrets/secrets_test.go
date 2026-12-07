package secrets_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/secrets"
)

// fakeRunner observes how the Keychain implementation invokes `security`
// without touching the real macOS Keychain.
type fakeRunner struct {
	args  [][]string
	stdin []string
	out   []byte
	err   error
}

func (f *fakeRunner) Run(_ context.Context, args []string, stdin string) ([]byte, error) {
	f.args = append(f.args, args)
	f.stdin = append(f.stdin, stdin)
	return f.out, f.err
}

func TestKeychainPutKeepsSecretOutOfArguments(t *testing.T) {
	runner := &fakeRunner{out: []byte("super-secret-key\n")}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	if err := store.Put(t.Context(), "profile-1", "super-secret-key"); err != nil {
		t.Fatal(err)
	}
	if len(runner.args) != 2 {
		t.Fatalf("invocations = %d, want write then read-back", len(runner.args))
	}
	if want := []string{"-i"}; !slices.Equal(runner.args[0], want) {
		t.Fatalf("args = %v, want %v", runner.args[0], want)
	}
	if strings.Contains(fmt.Sprint(runner.args[0]), "super-secret-key") {
		t.Fatalf("secret leaked into argv: %v", runner.args[0])
	}
	want := `add-generic-password -a "profile-1" -s "Sasmita" -T "" -U -w "super-secret-key"` + "\n"
	if runner.stdin[0] != want {
		t.Fatalf("stdin = %q, want %q", runner.stdin[0], want)
	}
}

// A store that accepts the write but keeps nothing must fail loudly instead of
// leaving a profile that looks configured and answers 401.
func TestKeychainPutRejectsAnEmptyStoredSecret(t *testing.T) {
	runner := &fakeRunner{out: []byte("\n")}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	if err := store.Put(t.Context(), "profile-1", "super-secret-key"); err == nil {
		t.Fatal("Put accepted an empty stored secret")
	}
}

// The `-w` prompt truncates at 128 bytes; the whole key must reach the store.
func TestKeychainPutSendsTheWholeLongSecret(t *testing.T) {
	long := strings.Repeat("k", 566)
	runner := &fakeRunner{out: []byte(long + "\n")}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	if err := store.Put(t.Context(), "profile-1", long); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runner.stdin[0], long) {
		t.Fatalf("stdin carried %d bytes, want the full %d", len(runner.stdin[0]), len(long))
	}
}

func TestKeychainPutQuotesTheSecret(t *testing.T) {
	secret := "pa\"ss\\word" // pa"ss\word
	runner := &fakeRunner{out: []byte(secret + "\n")}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	if err := store.Put(t.Context(), "profile-1", secret); err != nil {
		t.Fatal(err)
	}
	want := `add-generic-password -a "profile-1" -s "Sasmita" -T "" -U -w "pa\"ss\\word"` + "\n"
	if runner.stdin[0] != want {
		t.Fatalf("stdin = %q, want %q", runner.stdin[0], want)
	}
}

func TestKeychainPutRejectsALineBreak(t *testing.T) {
	runner := &fakeRunner{}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	if err := store.Put(t.Context(), "profile-1", "two\ncommands"); err == nil {
		t.Fatal("Put accepted a secret with a line break")
	}
	if len(runner.args) != 0 {
		t.Fatalf("a rejected secret still reached the store: %v", runner.args)
	}
}

func TestKeychainGetReadsSecretFromStdout(t *testing.T) {
	runner := &fakeRunner{out: []byte("super-secret-key\n")}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	got, err := store.Get(t.Context(), "profile-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "super-secret-key" {
		t.Fatalf("Get = %q", got)
	}
	want := []string{"find-generic-password", "-a", "profile-1", "-s", "Sasmita", "-w"}
	if !slices.Equal(runner.args[0], want) {
		t.Fatalf("args = %v, want %v", runner.args[0], want)
	}
}

func TestKeychainGetMapsMissingItemToNotFound(t *testing.T) {
	runner := &fakeRunner{err: errors.New("SecKeychainSearchCopyNext: The specified item could not be found in the keychain.")}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	_, err := store.Get(t.Context(), "missing")
	if !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

func TestKeychainDeleteMapsMissingItemToNotFound(t *testing.T) {
	runner := &fakeRunner{err: errors.New("SecKeychainSearchCopyNext: The specified item could not be found in the keychain.")}
	store := secrets.Keychain{Service: "Sasmita", Runner: runner}
	if err := store.Delete(t.Context(), "missing"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
	want := []string{"delete-generic-password", "-a", "missing", "-s", "Sasmita"}
	if !slices.Equal(runner.args[0], want) {
		t.Fatalf("args = %v, want %v", runner.args[0], want)
	}
}

// Every platform build must select a Store from New(); call sites use both names.
var (
	_ secrets.Store = secrets.New()
	_ secrets.Store = secrets.NewKeychain()
)

func TestNewReturnsAStore(t *testing.T) {
	if secrets.New() == nil || secrets.NewKeychain() == nil {
		t.Fatal("constructor returned nil")
	}
}

// A fake Store proves the port is swappable; appservice tests use this shape.
type fakeStore struct{ values map[string]string }

func (f *fakeStore) Put(_ context.Context, ref, value string) error {
	f.values[ref] = value
	return nil
}
func (f *fakeStore) Get(_ context.Context, ref string) (string, error) {
	v, ok := f.values[ref]
	if !ok {
		return "", secrets.ErrNotFound
	}
	return v, nil
}
func (f *fakeStore) Delete(_ context.Context, ref string) error {
	delete(f.values, ref)
	return nil
}

func TestFakeSecretsStoreRoundTrip(t *testing.T) {
	var store secrets.Store = &fakeStore{values: map[string]string{}}
	if err := store.Put(t.Context(), "ref", "key"); err != nil {
		t.Fatal(err)
	}
	v, err := store.Get(t.Context(), "ref")
	if err != nil || v != "key" {
		t.Fatalf("Get = %q (err %v)", v, err)
	}
	if err := store.Delete(t.Context(), "ref"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(t.Context(), "ref"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("error after delete = %v", err)
	}
}
