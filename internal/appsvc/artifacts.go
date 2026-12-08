package appsvc

import (
	"context"
	"errors"

	"github.com/amaldevice/sasmita/internal/artifacts"
)

// Tier 2 artifact commands (TAD §14.1). They are thin pass-throughs: the edit
// protocol, limits, storage and serving rules live in internal/artifacts.

func (s *Service) artifactService() (*artifacts.Service, error) {
	if s.cfg.Artifacts == nil {
		return nil, errors.New("artifacts are not enabled for this service")
	}
	return s.cfg.Artifacts, nil
}

func (s *Service) CreateArtifact(ctx context.Context, in artifacts.CreateInput) (*artifacts.Artifact, error) {
	svc, err := s.artifactService()
	if err != nil {
		return nil, err
	}
	a, err := svc.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Service) EditArtifact(ctx context.Context, id string, edits []artifacts.Edit) (*artifacts.Artifact, error) {
	svc, err := s.artifactService()
	if err != nil {
		return nil, err
	}
	a, err := svc.Edit(ctx, id, edits)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Service) RewriteArtifact(ctx context.Context, id string, in artifacts.RewriteInput) (*artifacts.Artifact, error) {
	svc, err := s.artifactService()
	if err != nil {
		return nil, err
	}
	a, err := svc.Rewrite(ctx, id, in)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Service) ListArtifacts(ctx context.Context) ([]artifacts.Artifact, error) {
	svc, err := s.artifactService()
	if err != nil {
		return nil, err
	}
	items, err := svc.List(ctx)
	if err != nil {
		return nil, err
	}
	// Report section bodies are internals, not library items: drop the
	// version artifacts owned by generation_sections. Export artifacts stay
	// listed (they live in the task row, never in sections). A filter-query
	// failure degrades to the old unfiltered list (R-13).
	hidden, err := s.store.GenerationSectionArtifactIDs(ctx)
	if err != nil || len(hidden) == 0 {
		return items, nil
	}
	out := items[:0]
	for _, a := range items {
		if !hidden[a.ID] {
			out = append(out, a)
		}
	}
	return out, nil
}

func (s *Service) OpenArtifact(ctx context.Context, id string) (*artifacts.Artifact, error) {
	svc, err := s.artifactService()
	if err != nil {
		return nil, err
	}
	a, err := svc.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Service) MarkArtifactFroze(ctx context.Context, id string) error {
	svc, err := s.artifactService()
	if err != nil {
		return err
	}
	return svc.MarkFroze(ctx, id)
}

// RecoverArtifact is the explicit user "Run" after a watchdog freeze.
func (s *Service) RecoverArtifact(ctx context.Context, id string) error {
	svc, err := s.artifactService()
	if err != nil {
		return err
	}
	return svc.Recover(ctx, id)
}
