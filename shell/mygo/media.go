package main

import (
	"context"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/egoist/mygo"
)

// PickAttachments opens the native picker and imports picked files into the
// media store. Only typed descriptors (IDs, names, preview URLs) cross IPC;
// image bytes stay in the app-owned store.
func (s *shellService) PickAttachments(ctx context.Context, conversationID string) ([]desktop.AttachmentDTO, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "Attach files", Multiple: true,
	})
	if err != nil {
		return nil, err
	}
	return s.bindings.ImportAttachments(ctx, conversationID, paths)
}

// AttachMedia takes clipboard/drop bytes from the renderer and routes them
// through the same app-owned media import as the native picker.
func (s *shellService) AttachMedia(ctx context.Context, req desktop.PasteMediaRequestDTO) ([]desktop.AttachmentDTO, error) {
	return s.bindings.AttachMedia(ctx, req)
}
