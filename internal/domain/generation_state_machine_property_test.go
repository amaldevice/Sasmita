package domain_test

import (
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/domain"
)

// The transition tables are a total specification: every pair of declared
// states is either legal or illegal, with no unspecified holes.
func TestGenerationTransitionTableIsTotal(t *testing.T) {
	expected := map[domain.GenerationStatus]map[domain.GenerationStatus]bool{
		domain.GenerationAwaitingOutline: {domain.GenerationDrafting: true, domain.GenerationCancelled: true},
		domain.GenerationDrafting: {
			domain.GenerationPaused: true, domain.GenerationCompleted: true,
			domain.GenerationCancelled: true, domain.GenerationFailed: true,
		},
		domain.GenerationPaused: {
			domain.GenerationDrafting: true, domain.GenerationCompleted: true,
			domain.GenerationCancelled: true,
		},
		domain.GenerationFailed: {
			domain.GenerationDrafting: true, domain.GenerationCompleted: true,
			domain.GenerationCancelled: true,
		},
	}
	check := func(a, b uint8) bool {
		statuses := []domain.GenerationStatus{
			domain.GenerationAwaitingOutline, domain.GenerationDrafting, domain.GenerationPaused,
			domain.GenerationCompleted, domain.GenerationCancelled, domain.GenerationFailed,
		}
		from, to := statuses[int(a)%len(statuses)], statuses[int(b)%len(statuses)]
		return from.CanTransitionTo(to) == expected[from][to]
	}
	if err := quick.Check(check, &quick.Config{MaxCount: 200}); err != nil {
		t.Fatal(err)
	}
}

// Random sequences of lifecycle operations must never reach an inconsistent
// durable state: no drafting without an approved outline or live run, and no
// drafting section after the task settles. This is the Go counterpart of the
// verify-longform-generation TLA invariants.
func TestGenerationLifecycleInvariantsUnderRandomSequences(t *testing.T) {
	check := func(ops []uint8) bool {
		const (
			approveOutline = iota
			beginSection
			finishSection
			completeTask
			pauseTask
			cancelTask
			failTask
			resumeTask
			approveSection
			reviseSection
		)
		status := domain.GenerationAwaitingOutline
		approved := false
		runLive := false
		sections := []domain.SectionState{domain.SectionQueued, domain.SectionQueued}
		resetDrafting := func() {
			for i := range sections {
				if sections[i] == domain.SectionDrafting {
					sections[i] = domain.SectionQueued
				}
			}
		}
		allFinished := func() bool {
			for _, state := range sections {
				if state != domain.SectionDone && state != domain.SectionApproved {
					return false
				}
			}
			return true
		}
		consistent := func() bool {
			if status == domain.GenerationDrafting && !approved {
				return false
			}
			if status == domain.GenerationDrafting && !runLive {
				return false
			}
			if status != domain.GenerationDrafting && runLive {
				return false
			}
			for _, state := range sections {
				if state == domain.SectionDrafting && (status != domain.GenerationDrafting || !runLive) {
					return false
				}
				if status == domain.GenerationCompleted || status == domain.GenerationCancelled {
					if state == domain.SectionDrafting {
						return false
					}
				}
			}
			return true
		}
		for _, code := range ops {
			switch int(code) % 10 {
			case approveOutline:
				if status == domain.GenerationAwaitingOutline {
					approved, status, runLive = true, domain.GenerationDrafting, true
				}
			case beginSection:
				if status == domain.GenerationDrafting && runLive {
					for i := range sections {
						if sections[i] == domain.SectionQueued {
							sections[i] = domain.SectionDrafting
							break
						}
					}
				}
			case finishSection:
				if status == domain.GenerationDrafting && runLive {
					for i := range sections {
						if sections[i] == domain.SectionDrafting {
							sections[i] = domain.SectionDone
							break
						}
					}
				}
			case completeTask:
				if status.CanTransitionTo(domain.GenerationCompleted) && runLive && allFinished() {
					status, runLive = domain.GenerationCompleted, false
				}
			case pauseTask:
				if status.CanTransitionTo(domain.GenerationPaused) {
					status, runLive = domain.GenerationPaused, false
					resetDrafting()
				}
			case cancelTask:
				if status.CanTransitionTo(domain.GenerationCancelled) {
					status, runLive = domain.GenerationCancelled, false
					resetDrafting()
				}
			case failTask:
				if status.CanTransitionTo(domain.GenerationFailed) {
					status, runLive = domain.GenerationFailed, false
					resetDrafting()
				}
			case resumeTask:
				if (status == domain.GenerationPaused || status == domain.GenerationFailed) && approved {
					if allFinished() {
						status, runLive = domain.GenerationCompleted, false
					} else {
						status, runLive = domain.GenerationDrafting, true
					}
					resetDrafting()
				}
			case approveSection:
				if approved && status != domain.GenerationCancelled {
					for i := range sections {
						if sections[i] == domain.SectionDone {
							sections[i] = domain.SectionApproved
							break
						}
					}
				}
			case reviseSection:
				if approved && status != domain.GenerationCancelled {
					for i := range sections {
						if sections[i] == domain.SectionDone || sections[i] == domain.SectionApproved {
							sections[i] = domain.SectionDone
							break
						}
					}
				}
			}
			if !consistent() {
				return false
			}
		}
		return true
	}
	if err := quick.Check(check, &quick.Config{MaxCount: 200}); err != nil {
		t.Fatal(err)
	}
}
