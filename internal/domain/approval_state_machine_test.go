package domain_test

import (
	"errors"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
)

// The approval machine mirrors RunStatus: only a pending card can move, and
// both resolved and superseded are terminal. A resumed allow_conversation card
// is left intact; the coordinator opens a fresh card instead of overwriting it.
func TestApprovalStatusLegalTransitions(t *testing.T) {
	tests := []struct {
		from, to domain.ApprovalStatus
		want     bool
	}{
		{domain.ApprovalStatusPending, domain.ApprovalStatusResolved, true},
		{domain.ApprovalStatusPending, domain.ApprovalStatusSuperseded, true},
		{domain.ApprovalStatusPending, domain.ApprovalStatusPending, false},
		{domain.ApprovalStatusResolved, domain.ApprovalStatusSuperseded, false},
		{domain.ApprovalStatusResolved, domain.ApprovalStatusResolved, false},
		{domain.ApprovalStatusResolved, domain.ApprovalStatusPending, false},
		{domain.ApprovalStatusSuperseded, domain.ApprovalStatusPending, false},
		{domain.ApprovalStatusSuperseded, domain.ApprovalStatusResolved, false},
		{domain.ApprovalStatusSuperseded, domain.ApprovalStatusSuperseded, false},
		{domain.ApprovalStatus(""), domain.ApprovalStatusPending, false},
	}
	for _, tt := range tests {
		if got := tt.from.CanTransitionTo(tt.to); got != tt.want {
			t.Errorf("%s -> %s = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestApprovalStatusesAndDecisionsAreClosedSets(t *testing.T) {
	for _, s := range []string{"pending", "resolved", "superseded"} {
		if !domain.ValidApprovalStatus(s) {
			t.Errorf("status %q should be valid", s)
		}
	}
	for _, s := range []string{"", "unknown", "PENDING"} {
		if domain.ValidApprovalStatus(s) {
			t.Errorf("status %q should be invalid", s)
		}
	}
	for _, d := range []string{
		domain.ApprovalAllowOnce, domain.ApprovalAllowConversation,
		domain.ApprovalAlways, domain.ApprovalDeny,
	} {
		if !domain.ValidDecision(d) {
			t.Errorf("decision %q should be valid", d)
		}
	}
	for _, d := range []string{"", "allow_forever", "AllowOnce"} {
		if domain.ValidDecision(d) {
			t.Errorf("decision %q should be invalid", d)
		}
	}
}

func TestIllegalApprovalTransitionIsAnIllegalTransition(t *testing.T) {
	if !errors.Is(domain.ErrIllegalApprovalTransition, domain.ErrIllegalTransition) {
		t.Fatalf("ErrIllegalApprovalTransition does not wrap ErrIllegalTransition")
	}
}
