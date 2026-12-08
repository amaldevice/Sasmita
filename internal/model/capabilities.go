package model

import "context"

// Provider kinds select the wire format of an adapter. Each profile carries
// its own base URL and its own credential.
const (
	ProviderOpenAICompatible    = "openai-compatible"
	ProviderAnthropicCompatible = "anthropic-compatible"
	ProviderACP                 = "acp"
)

// CapabilityState keeps "unknown" distinct from "not supported". Capabilities
// are never inferred from a model's marketing name (TAD §9.1).
type CapabilityState string

const (
	CapabilityUnknown     CapabilityState = "unknown"
	CapabilitySupported   CapabilityState = "supported"
	CapabilityUnsupported CapabilityState = "unsupported"
)

// ModelCapabilities is the capability profile shown in the model list. A nil
// ContextWindow means the provider did not report one.
type ModelCapabilities struct {
	Tools  CapabilityState `json:"tools"`
	Vision CapabilityState `json:"vision"`
	// AudioInput and VideoInput are native input modalities. Vision covers
	// images. All three come from provider metadata or config, never a name.
	AudioInput    CapabilityState `json:"audioInput"`
	VideoInput    CapabilityState `json:"videoInput"`
	ContextWindow *int64          `json:"contextWindow"`
}

type ModelInfo struct {
	ID           string            `json:"id"`
	Capabilities ModelCapabilities `json:"capabilities"`
	// LimitedSupport marks a model that failed the S3 gate: it loses the
	// find_tools/call_tool meta-tools and the visual-first instruction. It is
	// reported by config or provider metadata, never inferred from the name.
	LimitedSupport bool `json:"limitedSupport"`
}

// ModelLister is an optional provider capability used by the profile UI.
type ModelLister interface {
	ListModels(ctx context.Context) ([]ModelInfo, error)
}

func BoolCapability(v *bool) CapabilityState {
	if v == nil {
		return CapabilityUnknown
	}
	if *v {
		return CapabilitySupported
	}
	return CapabilityUnsupported
}
