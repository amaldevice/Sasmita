//go:build windows

package secrets

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric       uint32 = 1
	credPersistEnterprise uint32 = 3
)

// winCredential mirrors the Win32 CREDENTIAL structure passed to CredWriteW
// and returned by CredReadW. Field order matters for the ABI.
type winCredential struct {
	Flags           uint32
	Type            uint32
	TargetName      *uint16
	UserName        *uint16
	CredentialBlob  *byte
	CredentialCount uint32
	Persist         uint32
	LastWritten     windows.Filetime
	Comment         *uint16
	TargetAlias     *uint16
	Description     *uint16
}

// wincredAPI calls the Credential Manager through x/sys/windows lazy procs:
// pure Go, no cgo. x/sys does not wrap these advapi32 functions itself.
type wincredAPI struct {
	writeProc  *windows.LazyProc
	readProc   *windows.LazyProc
	deleteProc *windows.LazyProc
	freeProc   *windows.LazyProc
}

func newWincredAPI() *wincredAPI {
	dll := windows.NewLazySystemDLL("advapi32.dll")
	return &wincredAPI{
		writeProc:  dll.NewProc("CredWriteW"),
		readProc:   dll.NewProc("CredReadW"),
		deleteProc: dll.NewProc("CredDeleteW"),
		freeProc:   dll.NewProc("CredFree"),
	}
}

func (a *wincredAPI) Write(c credentialRecord) error {
	target, err := windows.UTF16PtrFromString(c.TargetName)
	if err != nil {
		return fmt.Errorf("credential target is invalid: %w", err)
	}
	account, err := windows.UTF16PtrFromString(c.UserName)
	if err != nil {
		return fmt.Errorf("credential account is invalid: %w", err)
	}
	blob := []byte(c.Blob)
	var blobPtr *byte
	if len(blob) > 0 {
		blobPtr = &blob[0]
	}
	cred := &winCredential{
		Type:            credTypeGeneric,
		TargetName:      target,
		UserName:        account,
		CredentialBlob:  blobPtr,
		CredentialCount: uint32(len(blob)),
		Persist:         credPersistEnterprise,
	}
	r1, _, lastErr := a.writeProc.Call(uintptr(unsafe.Pointer(cred)), 0)
	runtime.KeepAlive(blob)
	runtime.KeepAlive(cred)
	if r1 == 0 {
		return fmt.Errorf("credential write failed: %w", lastErr)
	}
	return nil
}

func (a *wincredAPI) Read(targetName string) (credentialRecord, error) {
	target, err := windows.UTF16PtrFromString(targetName)
	if err != nil {
		return credentialRecord{}, fmt.Errorf("credential target is invalid: %w", err)
	}
	var cred *winCredential
	r1, _, lastErr := a.readProc.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	runtime.KeepAlive(target)
	if r1 == 0 {
		if errors.Is(lastErr, windows.ERROR_NOT_FOUND) {
			return credentialRecord{}, ErrNotFound
		}
		return credentialRecord{}, fmt.Errorf("credential read failed: %w", lastErr)
	}
	if cred == nil {
		return credentialRecord{}, ErrNotFound
	}
	defer a.freeProc.Call(uintptr(unsafe.Pointer(cred)))

	var blob string
	if cred.CredentialCount > 0 {
		blob = string(unsafe.Slice(cred.CredentialBlob, int(cred.CredentialCount)))
	}
	return credentialRecord{
		TargetName: targetName,
		UserName:   windows.UTF16PtrToString(cred.UserName),
		Blob:       blob,
	}, nil
}

func (a *wincredAPI) Delete(targetName string) error {
	target, err := windows.UTF16PtrFromString(targetName)
	if err != nil {
		return fmt.Errorf("credential target is invalid: %w", err)
	}
	r1, _, lastErr := a.deleteProc.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credTypeGeneric),
		0,
	)
	runtime.KeepAlive(target)
	if r1 == 0 {
		if errors.Is(lastErr, windows.ERROR_NOT_FOUND) {
			return ErrNotFound
		}
		return fmt.Errorf("credential delete failed: %w", lastErr)
	}
	return nil
}

// credentialStore stores generic credentials in Windows Credential Manager:
// service qualifies the target and ref is the account name.
type credentialStore struct {
	Service string
	API     credentialAPI
}

var _ Store = credentialStore{}

// New returns the credential store for the current platform: Windows
// Credential Manager generic credentials.
func New() Store { return credentialStore{} }

// NewKeychain is the historical name of New; existing call sites keep using it.
func NewKeychain() Store { return New() }

func (s credentialStore) api() credentialAPI {
	if s.API != nil {
		return s.API
	}
	return newWincredAPI()
}

func (s credentialStore) service() string {
	if s.Service != "" {
		return s.Service
	}
	return "Sasmita"
}

func (s credentialStore) Put(_ context.Context, ref, value string) error {
	err := s.api().Write(credentialRecord{
		TargetName: credentialTarget(s.service(), ref),
		UserName:   ref,
		Blob:       value,
	})
	return mapNotFound(err)
}

func (s credentialStore) Get(_ context.Context, ref string) (string, error) {
	rec, err := s.api().Read(credentialTarget(s.service(), ref))
	if err != nil {
		return "", mapNotFound(err)
	}
	// Never return a credential filed under a different account.
	if rec.UserName != ref {
		return "", ErrNotFound
	}
	return rec.Blob, nil
}

func (s credentialStore) Delete(_ context.Context, ref string) error {
	return mapNotFound(s.api().Delete(credentialTarget(s.service(), ref)))
}
