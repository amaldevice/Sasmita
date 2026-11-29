package domain

// Artifact-revision events extend the versioned RunEvent stream. The canonical
// history is never rewritten: revisions are separate tool pairs and this event
// only carries the plain-language reason the user needs to ask for a fix.
const EventArtifactRejected = "artifact.rejected"

// ArtifactRejectionPayload is emitted when the bounded revision loop is
// exhausted. Ref is empty when no artifact could be stored at all.
type ArtifactRejectionPayload struct {
	Envelope
	ArtifactRef string `json:"artifactRef,omitempty"`
	Reason      string `json:"reason"`
	Attempts    int    `json:"attempts"`
}

// AgentArtifactRejected is the normalized signal behind EventArtifactRejected.
const AgentArtifactRejected AgentSignalKind = "artifact_rejected"

// ArtifactRejectionSignal carries the final rejection out of the agent loop.
type ArtifactRejectionSignal struct {
	Ref      string
	Reason   string
	Attempts int
}
