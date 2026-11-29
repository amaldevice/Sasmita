package desktop

import (
	"context"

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
	out := make([]AttachmentDTO, 0, len(items))
	for _, item := range items {
		out = append(out, AttachmentDTO{
			ID: item.ID, Kind: item.Kind, MIME: item.MIME, Name: item.Name,
			Size: item.Size, Width: item.Width, Height: item.Height,
			PreviewURL: item.MediaRef, Path: item.Path,
		})
	}
	return out, nil
}
