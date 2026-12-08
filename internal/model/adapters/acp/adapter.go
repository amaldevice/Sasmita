// Package acp wraps an Omniflow-ACP agent as an application-owned
// model.ModelProvider (ADR-0011). The adapter owns one ephemeral ACP session
// per Stream call; it never spawns processes in tests (use the injected
// acp.Adapter double), and production resolution goes through the default
// Omniflow registry or a generic stdio wrapper for custom commands.
package acp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	omniflowacp "github.com/Omniflow-id/Omniflow-ACP/pkg/acp"
	"github.com/Omniflow-id/Omniflow-ACP/pkg/adapters"

	"github.com/amaldevice/sasmita/internal/model"
)

var (
	ErrACPAdapterUnknown = errors.New("acp adapter is not registered")
	ErrACPMissingBinary  = errors.New("acp binary missing")
	ErrACPNotReady       = errors.New("acp adapter not ready")
	ErrACPStreamPending  = errors.New("acp streaming lands in #197")
)

// Adapter is the application-owned ModelProvider for kind "acp". It holds an
// already-resolved omniflow acp.Adapter so tests inject doubles without
// spawning subprocesses.
type Adapter struct {
	Inner   omniflowacp.Adapter
	ModelID string
}

var _ model.ModelProvider = Adapter{}
var _ model.ModelLister = Adapter{}

// ProviderKindAware lets the application service detect the wire format.
func (a Adapter) ProviderKind() string { return model.ProviderACP }

func (a Adapter) adapterName() string {
	if a.Inner == nil {
		return ""
	}
	return a.Inner.Name()
}

// Name identifies the adapter in diagnostics and the run timeline.
func (a Adapter) Name() string {
	name := a.adapterName()
	if name == "" {
		return "acp:unknown"
	}
	return "acp:" + name
}

// Capabilities exposes the underlying transport and feature flags so Settings
// can distinguish acp-stdio (interactive approval, images, usage) from cli
// (headless, no images, no usage) adapters.
func (a Adapter) Capabilities() omniflowacp.Capabilities {
	if a.Inner == nil {
		return omniflowacp.Capabilities{}
	}
	return a.Inner.Capabilities()
}

// Doctor runs the adapter readiness probe: binary on PATH plus the
// initialization handshake. It returns a typed error for missing binaries so
// Settings can surface a clear localized message.
func (a Adapter) Doctor(ctx context.Context) error {
	if a.Inner == nil {
		return fmt.Errorf("%w: no adapter resolved", ErrACPAdapterUnknown)
	}
	ensureLoginPATH()
	status := a.Inner.Doctor(ctx)
	if status.Available {
		return nil
	}
	msg := strings.TrimSpace(status.Message)
	if msg == "" {
		msg = fmt.Sprintf("adapter %q is not ready", a.adapterName())
	}
	if status.Error != nil && msg != "" {
		msg = fmt.Sprintf("%s: %s", msg, strings.TrimSpace(status.Error.Error()))
	}
	if strings.Contains(strings.ToLower(msg), "not found in path") ||
		strings.Contains(strings.ToLower(msg), "not found") && strings.Contains(strings.ToLower(msg), "binary") {
		return fmt.Errorf("%w: %s", ErrACPMissingBinary, msg)
	}
	return fmt.Errorf("%w: %s", ErrACPNotReady, msg)
}

// ListModels delegates to acp.ModelLister when the underlying adapter supports
// it (acp-stdio, mock). CLI-style adapters have no listing endpoint, so a
// single fallback entry is returned: the profile model when configured, else a
// safe "default" sentinel with all capabilities unknown. Placeholder IDs such
// as gpt-test are never forwarded.
func (a Adapter) ListModels(ctx context.Context) ([]model.ModelInfo, error) {
	if a.Inner == nil {
		return nil, ErrACPAdapterUnknown
	}
	if lister, ok := a.Inner.(omniflowacp.ModelLister); ok {
		infos, err := lister.ListModels(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]model.ModelInfo, 0, len(infos))
		for _, info := range infos {
			id := strings.TrimSpace(info.ID)
			if id == "" {
				continue
			}
			out = append(out, model.ModelInfo{ID: id})
		}
		return out, nil
	}
	id := strings.TrimSpace(a.ModelID)
	if id == "" || id == "gpt-test" {
		id = "default"
	}
	return []model.ModelInfo{{ID: id}}, nil
}

// Stream is implemented in ticket #197 (ephemeral session, transcript mapping,
// cancellation, usage). It fails closed until then so no path silently uses a
// half-built adapter.
func (a Adapter) Stream(_ context.Context, _ model.StreamRequest, _ func(model.StreamEvent)) error {
	return ErrACPStreamPending
}

// Resolve returns the omniflow adapter for a profile: a generic stdio wrapper
// around acpCommand when supplied, else the named adapter from the default
// registry. Names are matched case-insensitively by the registry.
func Resolve(acpAdapter, acpCommand string) (omniflowacp.Adapter, string, error) {
	if cmd := strings.TrimSpace(acpCommand); cmd != "" {
		fields := strings.Fields(cmd)
		binary := fields[0]
		var args []string
		if len(fields) > 1 {
			args = fields[1:]
		}
		name := strings.TrimSpace(acpAdapter)
		if name == "" {
			name = "custom"
		}
		ensureLoginPATH()
		return adapters.NewGenericACPAdapter(name, binary, args...), name, nil
	}
	name := strings.TrimSpace(acpAdapter)
	if name == "" {
		return nil, "", fmt.Errorf("%w: set an adapter name or a custom command", ErrACPAdapterUnknown)
	}
	ensureLoginPATH()
	got, err := adapters.DefaultRegistry().Get(name)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %q", ErrACPAdapterUnknown, name)
	}
	return got, got.Name(), nil
}

// New builds the application adapter from profile fields.
func New(acpAdapter, acpCommand, acpModel string) (Adapter, error) {
	inner, _, err := Resolve(acpAdapter, acpCommand)
	if err != nil {
		return Adapter{}, err
	}
	return Adapter{Inner: inner, ModelID: strings.TrimSpace(acpModel)}, nil
}

// NewWithInner injects an already-constructed omniflow adapter (tests).
func NewWithInner(inner omniflowacp.Adapter, acpModel string) Adapter {
	return Adapter{Inner: inner, ModelID: strings.TrimSpace(acpModel)}
}

var loginPATHOnce sync.Once

// ensureLoginPATH augments exec PATH with the user's login-shell PATH on macOS
// GUI launches, where Homebrew/npm/mise/user-local bins are otherwise missing.
// It runs at most once per process and never fails the adapter: PATH is left
// untouched when the shell probe fails.
func ensureLoginPATH() {
	if runtime.GOOS != "darwin" {
		return
	}
	loginPATHOnce.Do(func() {
		probe := exec.Command("zsh", "-lic", "echo -n $PATH")
		out, err := probe.Output()
		if err != nil || len(out) == 0 {
			probe = exec.Command("bash", "-lc", "echo -n $PATH")
			out, err = probe.Output()
			if err != nil || len(out) == 0 {
				return
			}
		}
		shellPATH := strings.TrimSpace(string(out))
		if shellPATH == "" {
			return
		}
		current := os.Getenv("PATH")
		augmented := shellPATH
		if current != "" {
			seen := make(map[string]bool)
			for _, p := range strings.Split(shellPATH, ":") {
				seen[p] = true
			}
			for _, p := range strings.Split(current, ":") {
				if p == "" || seen[p] {
					continue
				}
				augmented += ":" + p
				seen[p] = true
			}
		}
		_ = os.Setenv("PATH", augmented)
	})
}
