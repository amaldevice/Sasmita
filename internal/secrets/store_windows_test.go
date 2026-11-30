//go:build windows

package secrets

import (
	"context"
	"errors"
	"testing"
)

type fakeCredentialAPI struct {
	writes  []credentialRecord
	deletes []string
	read    credentialRecord
	err     error
}

func (f *fakeCredentialAPI) Write(c credentialRecord) error {
	f.writes = append(f.writes, c)
	return f.err
}

func (f *fakeCredentialAPI) Read(targetName string) (credentialRecord, error) {
	if f.err != nil {
		return credentialRecord{}, f.err
	}
	c := f.read
	c.TargetName = targetName
	return c, nil
}

func (f *fakeCredentialAPI) Delete(targetName string) error {
	f.deletes = append(f.deletes, targetName)
	return f.err
}

func TestWindowsPutUsesServiceAsTargetAndRefAsAccount(t *testing.T) {
	f := &fakeCredentialAPI{}
	store := credentialStore{API: f}
	if err := store.Put(t.Context(), "profile-1", "super-secret-key"); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 {
		t.Fatalf("writes = %d", len(f.writes))
	}
	want := credentialRecord{TargetName: "Sasmita:profile-1", UserName: "profile-1", Blob: "super-secret-key"}
	if f.writes[0] != want {
		t.Fatalf("write = %+v, want %+v", f.writes[0], want)
	}
}

func TestWindowsGetReturnsSecretForMatchingAccount(t *testing.T) {
	f := &fakeCredentialAPI{read: credentialRecord{UserName: "profile-1", Blob: "super-secret-key"}}
	store := credentialStore{API: f}
	got, err := store.Get(t.Context(), "profile-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "super-secret-key" {
		t.Fatalf("Get = %q", got)
	}
}

func TestWindowsGetRejectsMismatchedAccount(t *testing.T) {
	f := &fakeCredentialAPI{read: credentialRecord{UserName: "other-ref", Blob: "super-secret-key"}}
	store := credentialStore{API: f}
	if _, err := store.Get(t.Context(), "profile-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

func TestWindowsMapsMissingCredentialToNotFound(t *testing.T) {
	f := &fakeCredentialAPI{err: ErrNotFound}
	store := credentialStore{API: f}
	if _, err := store.Get(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get error = %v, want ErrNotFound", err)
	}
	if err := store.Delete(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete error = %v, want ErrNotFound", err)
	}
}

func TestWindowsDeleteTargetsQualifiedCredential(t *testing.T) {
	f := &fakeCredentialAPI{}
	store := credentialStore{API: f}
	if err := store.Delete(t.Context(), "profile-1"); err != nil {
		t.Fatal(err)
	}
	if len(f.deletes) != 1 || f.deletes[0] != "Sasmita:profile-1" {
		t.Fatalf("deletes = %v, want [Sasmita:profile-1]", f.deletes)
	}
}

func TestNewSelectsCredentialStore(t *testing.T) {
	if _, ok := New().(credentialStore); !ok {
		t.Fatalf("New returned %T, want credentialStore", New())
	}
}
