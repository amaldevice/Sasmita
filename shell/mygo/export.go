package main

import (
	"context"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/egoist/mygo"
)

// ExportConversation asks for a destination folder, then writes the Markdown,
// media and artifact files through the desktop binding. A cancelled picker
// returns an empty result so the renderer can stay silent; no file is written.
func (s *shellService) ExportConversation(ctx context.Context, conversationID string) (desktop.ConversationExportDTO, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "Choose export folder",
		Directory: true, CreateDirectories: true,
	})
	if err != nil {
		return desktop.ConversationExportDTO{}, err
	}
	if len(paths) == 0 || paths[0] == "" {
		return desktop.ConversationExportDTO{}, nil
	}
	return s.bindings.ExportConversation(ctx, conversationID, paths[0])
}
