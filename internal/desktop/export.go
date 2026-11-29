package desktop

import (
	"context"
)

// ConversationExportDTO reports where an export was written. The Markdown is
// not returned over IPC: it lives in the chosen folder next to its media and
// artifact files. Paths are plain strings, never file handles.
type ConversationExportDTO struct {
	ConversationID string `json:"conversationId"`
	Path           string `json:"path"`
	MarkdownPath   string `json:"markdownPath"`
	MediaCount     int    `json:"mediaCount"`
	ArtifactCount  int    `json:"artifactCount"`
}

// ExportCommands is the conversation export slice of Bindings. The shell owns
// the folder picker and passes the chosen directory here.
type ExportCommands interface {
	ExportConversation(ctx context.Context, conversationID, destDir string) (ConversationExportDTO, error)
}

var _ ExportCommands = (*Service)(nil)

func (s *Service) ExportConversation(ctx context.Context, conversationID, destDir string) (ConversationExportDTO, error) {
	result, err := s.svc.ExportConversation(ctx, conversationID, destDir)
	if err != nil {
		return ConversationExportDTO{}, err
	}
	return ConversationExportDTO{
		ConversationID: result.ConversationID, Path: result.Path,
		MarkdownPath: result.MarkdownPath, MediaCount: result.MediaCount,
		ArtifactCount: result.ArtifactCount,
	}, nil
}
