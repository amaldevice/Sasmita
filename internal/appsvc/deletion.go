package appsvc

import "context"

// DeleteConversation is the explicit, user-requested deletion of a conversation
// and everything it owns (ticket #76). Nothing calls this automatically. The
// repository removes the rows in one transaction and returns only the bytes
// that no other conversation references; this layer removes those files after
// the transaction commits.
func (s *Service) DeleteConversation(ctx context.Context, id string) error {
	cleanup, err := s.store.DeleteConversation(ctx, id)
	if err != nil {
		return err
	}
	if s.cfg.Artifacts != nil && s.cfg.Artifacts.Store != nil {
		for _, artifactID := range cleanup.ArtifactIDs {
			if err := s.cfg.Artifacts.Store.Remove(artifactID); err != nil {
				return err
			}
		}
	}
	if s.cfg.Media != nil {
		for _, mediaID := range cleanup.MediaIDs {
			if err := s.cfg.Media.Remove(mediaID); err != nil {
				return err
			}
		}
	}
	// A process-local allowance must not outlive the conversation it belongs to.
	if s.approvals != nil {
		s.approvals.ClearConversationAllowance(id)
	}
	return nil
}
