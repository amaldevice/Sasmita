package domain_test

import (
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
)

// TAD §12: a task only starts drafting after outline approval, only a settled
// task can be resumed, and completed/cancelled are terminal. These tables are
// the contract enforced by the repository boundary.
func TestGenerationStatusTransitions(t *testing.T) {
	legal := []struct{ from, to domain.GenerationStatus }{
		{domain.GenerationAwaitingOutline, domain.GenerationDrafting},
		{domain.GenerationAwaitingOutline, domain.GenerationCancelled},
		{domain.GenerationDrafting, domain.GenerationPaused},
		{domain.GenerationDrafting, domain.GenerationCompleted},
		{domain.GenerationDrafting, domain.GenerationCancelled},
		{domain.GenerationDrafting, domain.GenerationFailed},
		{domain.GenerationPaused, domain.GenerationDrafting},
		{domain.GenerationPaused, domain.GenerationCompleted},
		{domain.GenerationPaused, domain.GenerationCancelled},
		{domain.GenerationFailed, domain.GenerationDrafting},
		{domain.GenerationFailed, domain.GenerationCompleted},
		{domain.GenerationFailed, domain.GenerationCancelled},
	}
	for _, tc := range legal {
		if !tc.from.CanTransitionTo(tc.to) {
			t.Errorf("%q -> %q must be legal", tc.from, tc.to)
		}
	}
	illegal := []struct{ from, to domain.GenerationStatus }{
		{domain.GenerationAwaitingOutline, domain.GenerationPaused},
		{domain.GenerationAwaitingOutline, domain.GenerationCompleted},
		{domain.GenerationAwaitingOutline, domain.GenerationFailed},
		{domain.GenerationDrafting, domain.GenerationAwaitingOutline},
		{domain.GenerationDrafting, domain.GenerationDrafting},
		{domain.GenerationPaused, domain.GenerationAwaitingOutline},
		{domain.GenerationPaused, domain.GenerationFailed},
		{domain.GenerationCompleted, domain.GenerationDrafting},
		{domain.GenerationCompleted, domain.GenerationPaused},
		{domain.GenerationCancelled, domain.GenerationPaused},
		{domain.GenerationCancelled, domain.GenerationDrafting},
		{domain.GenerationFailed, domain.GenerationPaused},
	}
	for _, tc := range illegal {
		if tc.from.CanTransitionTo(tc.to) {
			t.Errorf("%q -> %q must be rejected", tc.from, tc.to)
		}
	}
}

// A section is drafted once, committed once, then approved or revised. A
// drafting section can only go back to queued on pause/cancel/failure/recovery.
func TestSectionStateTransitions(t *testing.T) {
	legal := []struct{ from, to domain.SectionState }{
		{domain.SectionQueued, domain.SectionDrafting},
		{domain.SectionDrafting, domain.SectionQueued},
		{domain.SectionDrafting, domain.SectionDone},
		{domain.SectionDone, domain.SectionDone},
		{domain.SectionDone, domain.SectionApproved},
		{domain.SectionApproved, domain.SectionApproved},
		{domain.SectionApproved, domain.SectionDone},
	}
	for _, tc := range legal {
		if !tc.from.CanTransitionTo(tc.to) {
			t.Errorf("%q -> %q must be legal", tc.from, tc.to)
		}
	}
	illegal := []struct{ from, to domain.SectionState }{
		{domain.SectionQueued, domain.SectionDone},
		{domain.SectionQueued, domain.SectionApproved},
		{domain.SectionQueued, domain.SectionQueued},
		{domain.SectionDrafting, domain.SectionApproved},
		{domain.SectionDrafting, domain.SectionDrafting},
		{domain.SectionDone, domain.SectionQueued},
		{domain.SectionDone, domain.SectionDrafting},
		{domain.SectionApproved, domain.SectionQueued},
		{domain.SectionApproved, domain.SectionDrafting},
	}
	for _, tc := range illegal {
		if tc.from.CanTransitionTo(tc.to) {
			t.Errorf("%q -> %q must be rejected", tc.from, tc.to)
		}
	}
}
