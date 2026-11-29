package desktop

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"

	"github.com/amaldevice/sasmita/internal/media"
)

// AttachmentDTO is the typed result of the attach command. Images carry an
// opaque ID and a preview URL; documents carry their path for the tool flow.
// Raw bytes and full-size base64 never cross this boundary.
type AttachmentDTO struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	MIME       string `json:"mime"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	PreviewURL string `json:"previewUrl,omitempty"`
	Path       string `json:"path,omitempty"`
	// DurationSeconds is set for video (ticket #72) and audio attachments.
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
}

// MaxPasteBytes bounds a clipboard/drop byte payload before it is decoded or
// written to disk. It matches the picker's per-image import limit.
const MaxPasteBytes = media.MaxImageBytes

// PasteMediaRequestDTO is the bounded byte payload for a pasted or dropped
// image. Data is base64 so it crosses the JSON IPC bridge safely; the raw
// bytes are written to a temp file and imported through the picker's path.
type PasteMediaRequestDTO struct {
	ConversationID string `json:"conversationId"`
	Name           string `json:"name"`
	Data           string `json:"data"`
}

// SetMedia wires the app-owned media store into the bindings adapter.
func (s *Service) SetMedia(service *media.Service) { s.media = service }

func (s *Service) ImportAttachments(ctx context.Context, conversationID string, paths []string) ([]AttachmentDTO, error) {
	if s.media == nil {
		return nil, media.ErrNoStore
	}
	items, err := s.media.ImportPaths(ctx, conversationID, paths)
	if err != nil {
		return nil, err
	}
	return attachmentDTOs(items), nil
}

// AttachMedia imports clipboard/drop bytes using the same media import path as
// the native picker. Nothing from Data is kept in a DTO, SQLite, or history;
// only the resulting opaque media ID and preview URL come back.
func (s *Service) AttachMedia(ctx context.Context, req PasteMediaRequestDTO) ([]AttachmentDTO, error) {
	if s.media == nil {
		return nil, media.ErrNoStore
	}
	if len(req.Data) > base64.StdEncoding.EncodedLen(MaxPasteBytes) {
		return nil, &media.Rejection{Code: media.CodeTooLarge}
	}
	raw, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		return nil, &media.Rejection{Code: media.CodeUnsupported}
	}
	if len(raw) > MaxPasteBytes {
		return nil, &media.Rejection{Code: media.CodeTooLarge}
	}
	dir, err := os.MkdirTemp("", "sasmita-paste-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, pasteFileName(req.Name))
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return nil, err
	}
	items, err := s.media.ImportPaths(ctx, req.ConversationID, []string{path})
	if err != nil {
		return nil, err
	}
	return attachmentDTOs(items), nil
}

func attachmentDTOs(items []media.Attachment) []AttachmentDTO {
	out := make([]AttachmentDTO, 0, len(items))
	for _, item := range items {
		out = append(out, AttachmentDTO{
			ID: item.ID, Kind: item.Kind, MIME: item.MIME, Name: item.Name,
			Size: item.Size, Width: item.Width, Height: item.Height,
			PreviewURL: item.MediaRef, Path: item.Path,
			DurationSeconds: item.DurationSeconds,
		})
	}
	return out
}

// pasteFileName keeps a clipboard name to one safe base component. The import
// sniffs content rather than the extension, so only the metadata name uses it.
func pasteFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == ".." {
		return "clipboard.png"
	}
	if len(name) > 120 {
		name = name[:120]
	}
	return name
}
