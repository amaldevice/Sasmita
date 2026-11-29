package domain

// These labels describe one proposed tool call as it crosses the approval
// boundary. Naming them keeps free-form literals from being swapped between
// fields; their underlying strings (and therefore JSON/IPC and SQL values)
// are unchanged.
type ToolSource string

type Egress string

type CapabilityProfile string

type ToolRisk string
