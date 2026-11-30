package secrets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Runner is the narrow seam around the CLI used by a platform store. Tests
// inject a fake so no real OS credential store is ever touched.
type Runner interface {
	Run(ctx context.Context, args []string, stdin string) ([]byte, error)
}

// execRunner runs a CLI with the secret supplied on stdin, never in argv where
// it would be visible in the process list.
type execRunner struct {
	Binary string
}

func (r execRunner) Run(ctx context.Context, args []string, stdin string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, r.Binary, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w", strings.TrimSpace(errOut.String()), err)
	}
	return out.Bytes(), nil
}

// mapNotFound maps the "credential absent" errors of the platform stores onto
// ErrNotFound. It never inspects or returns secret material.
func mapNotFound(err error) error {
	if err == nil || errors.Is(err, ErrNotFound) {
		return err
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "could not be found") || strings.Contains(msg, "no matching secret found") {
		return ErrNotFound
	}
	return err
}

// credentialTarget qualifies a ref with its service so different services and
// refs cannot collide in a store keyed only by target name.
func credentialTarget(service, ref string) string {
	return service + ":" + ref
}

// credentialRecord is the platform-neutral payload passed to a native
// credential store (Windows Credential Manager).
type credentialRecord struct {
	TargetName string
	UserName   string
	Blob       string
}

// credentialAPI is the seam around a native credential store.
type credentialAPI interface {
	Write(credentialRecord) error
	Read(targetName string) (credentialRecord, error)
	Delete(targetName string) error
}
