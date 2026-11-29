package media

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// Attachment is the store-neutral result of importing a picked file. Images
// carry an opaque media ID; documents keep their path and existing tool flow.
type Attachment struct {
	ID       string
	Kind     string
	MIME     string
	Name     string
	Size     int64
	Width    int
	Height   int
	Path     string
	MediaRef string // media://<id> for images, empty for documents
}

// Service classifies picked files by content and imports only media.
type Service struct {
	Store *Store
}

func NewService(store *Store) *Service { return &Service{Store: store} }

// ImportPaths returns typed attachments in picker order. HEIC and oversized
// images are rejected with a plain-language code; other non-media files stay
// path-only attachments for the document tools.
func (s *Service) ImportPaths(ctx context.Context, conversationID string, paths []string) ([]Attachment, error) {
	out := make([]Attachment, 0, len(paths))
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		var header [512]byte
		n, readErr := io.ReadFull(file, header[:])
		_ = file.Close()
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			return nil, readErr
		}
		mime, sniffErr := Sniff(header[:n])
		if sniffErr != nil {
			var rejection *Rejection
			if errors.As(sniffErr, &rejection) && rejection.Code == CodeHEIC {
				return nil, sniffErr
			}
			out = append(out, Attachment{
				ID: path, Kind: "document", MIME: http.DetectContentType(header[:n]),
				Name: filepath.Base(path), Size: info.Size(), Path: path,
			})
			continue
		}
		item, err := s.Store.Import(ctx, path, conversationID)
		if err != nil {
			return nil, err
		}
		out = append(out, Attachment{
			ID: item.ID, Kind: "image", MIME: item.MIME, Name: item.Name,
			Size: item.Size, Width: item.Width, Height: item.Height,
			MediaRef: Scheme + "://" + item.ID,
		})
	}
	return out, nil
}
