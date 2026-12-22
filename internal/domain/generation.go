package domain

import (
	"errors"
	"time"
)

// SectionState is the per-section state machine of a long-form task (TAD §12).
// A finished section is committed before the next one is queued, so an
// interrupted task never loses work.
type SectionState string

const (
	SectionQueued   SectionState = "queued"
	SectionDrafting SectionState = "drafting"
	SectionDone     SectionState = "done"
	SectionApproved SectionState = "approved"
)

// sectionTransitions is the TAD §12 graph. A section is drafted once after
// being queued, committed once, then approved or revised; pausing, cancelling,
// failing or recovering returns an in-flight draft to queued. A revision keeps
// the section "done" because the new text has not been approved yet.
var sectionTransitions = map[SectionState]map[SectionState]bool{
	SectionQueued:   {SectionDrafting: true},
	SectionDrafting: {SectionQueued: true, SectionDone: true},
	SectionDone:     {SectionDone: true, SectionApproved: true},
	SectionApproved: {SectionApproved: true, SectionDone: true},
}

// CanTransitionTo reports whether to is an allowed successor of s.
func (s SectionState) CanTransitionTo(to SectionState) bool {
	return sectionTransitions[s][to]
}

// GenerationStatus is the task-level lifecycle. It is independent of the run
// statuses in status.go: a paused task has no active run, and a recovered run
// pauses its task rather than resuming automatically.
type GenerationStatus string

const (
	GenerationAwaitingOutline GenerationStatus = "awaiting_outline"
	GenerationDrafting        GenerationStatus = "drafting"
	GenerationPaused          GenerationStatus = "paused"
	GenerationCompleted       GenerationStatus = "completed"
	GenerationCancelled       GenerationStatus = "cancelled"
	GenerationFailed          GenerationStatus = "failed"
)

// generationTransitions is the task-level graph: drafting starts only after
// outline approval, only a settled task can be resumed, and completed/cancelled
// are terminal. Awaiting outline has no run to pause and cannot complete.
var generationTransitions = map[GenerationStatus]map[GenerationStatus]bool{
	GenerationAwaitingOutline: {GenerationDrafting: true, GenerationCancelled: true},
	GenerationDrafting: {
		GenerationPaused: true, GenerationCompleted: true,
		GenerationCancelled: true, GenerationFailed: true,
	},
	GenerationPaused: {
		GenerationDrafting: true, GenerationCompleted: true,
		GenerationCancelled: true,
	},
	GenerationFailed: {
		GenerationDrafting: true, GenerationCompleted: true,
		GenerationCancelled: true,
	},
}

// CanTransitionTo reports whether to is an allowed successor of s.
func (s GenerationStatus) CanTransitionTo(to GenerationStatus) bool {
	return generationTransitions[s][to]
}

// OutlineItem is one approved entry in the report plan. Requirements are the
// local acceptance criteria used when that section is drafted.
type OutlineItem struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Requirements string `json:"requirements,omitempty"`
}

// ReportSection is a durable, bounded unit of a long-form report. A section's
// content is written when it completes; ArtifactID is the stable reference used
// by later versioning and export work (#87).
type ReportSection struct {
	ID           string       `json:"id"`
	TaskID       string       `json:"taskId"`
	OutlineID    string       `json:"outlineId"`
	Position     int          `json:"position"`
	Title        string       `json:"title"`
	Requirements string       `json:"requirements"`
	State        SectionState `json:"state"`
	Content      string       `json:"content"`
	ArtifactID   string       `json:"artifactId,omitempty"`
	Version      int          `json:"version"`
	// Revision is the section's own optimistic-concurrency counter (#276):
	// every committed change to the section's content or state bumps it by
	// one. It is deliberately separate from Version, which is the artifact
	// version number and can move non-monotonically (a missing artifact
	// re-creates at version 1). Edits and approvals carry the Revision they
	// read; a write whose Revision is no longer current is rejected with
	// ErrSectionConflict.
	Revision  int       `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// GenerationTask owns the plan and the budget of one long-form job. An empty
// ConversationID means a standalone Report: it is not tied to a chat and
// survives chat deletion. ProjectID is an optional Project link (empty = none).
type GenerationTask struct {
	ID                string           `json:"id"`
	ConversationID    string           `json:"conversationId,omitempty"`
	ProjectID         string           `json:"projectId,omitempty"`
	Title             string           `json:"title"`
	Prompt            string           `json:"prompt,omitempty"`
	ModelRef          string           `json:"modelRef"`
	ProviderID        string           `json:"providerId,omitempty"`
	ModeID            string           `json:"modeId,omitempty"`
	Status            GenerationStatus `json:"status"`
	Outline           []OutlineItem    `json:"outline"`
	OutlineApproved   bool             `json:"outlineApproved"`
	Sections          []ReportSection  `json:"sections"`
	BudgetTokens      int64            `json:"budgetTokens"`
	UsedTokens        int64            `json:"usedTokens"`
	ContinuitySummary string           `json:"continuitySummary,omitempty"`
	References        []string         `json:"references,omitempty"`
	ArtifactIDs       []string         `json:"artifactIds,omitempty"`
	CurrentRunID      string           `json:"currentRunId,omitempty"`
	CreatedAt         time.Time        `json:"createdAt"`
	UpdatedAt         time.Time        `json:"updatedAt"`
}

// StartGenerationRequest is the typed command that creates a task. A caller may
// provide the outline (from a planning step); when it is empty the service asks
// the model for one. An empty ConversationID creates a standalone Report;
// ProjectID optionally links it to a Project.
type StartGenerationRequest struct {
	ConversationID string
	ProjectID      string
	Title          string
	Prompt         string
	Outline        []OutlineItem
	BudgetTokens   int64
	ModelRef       string
	ModeID         string
	ProviderID     string
}

// ErrOutlineRequired is returned when a report cannot be planned.
var ErrOutlineRequired = errors.New("generation task needs an outline")

// ErrUnsupportedProviderForReports rejects ACP profiles for long-form report
// drafting in v1: stateless JSON pipelines cannot be driven by autonomous
// agent loops. The localized copy lives in frontend i18n (reportUnsupportedProvider).
var ErrUnsupportedProviderForReports = errors.New("unsupported_provider_for_reports")
