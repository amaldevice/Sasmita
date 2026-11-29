package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// MediaItem is the durable metadata of one imported media item. The bytes live
// in the app-owned media store, addressed by Hash; only this record is in SQLite
// (TAD §15, ticket #66). Kind is "image", "audio" or "video".
type MediaItem struct {
	ID             string
	Hash           string
	Kind           string
	MIME           string
	Size           int64
	Width          int
	Height         int
	Name           string
	ConversationID string
	CreatedAt      time.Time
}

// ContentPart returns the canonical media part for this item. Active context
// derives the provider's block from it at request time. An empty Kind keeps
// the original image behaviour.
func (i MediaItem) ContentPart() ContentPart {
	kind := i.Kind
	if kind == "" {
		kind = "image"
	}
	return ContentPart{
		Type: kind, MediaID: i.ID, MIME: i.MIME, Name: i.Name,
		Width: i.Width, Height: i.Height, Size: i.Size,
	}
}

// ErrUnsupportedMedia is the typed send-gate refusal. It is returned before a
// run or user message is stored and before any provider request (ticket #68).
var ErrUnsupportedMedia = errors.New("media_unsupported")

// UnsupportedMediaError names every modality the selected model cannot read.
// Modalities contains "image", "audio" and/or "video"; the UI turns it into
// plain ID/EN copy with a one-click switch to a capable model.
type UnsupportedMediaError struct {
	ModelRef   string
	Modalities []string
}

func (e *UnsupportedMediaError) Error() string {
	return fmt.Sprintf("%s model=%s modalities=%s", ErrUnsupportedMedia, e.ModelRef, strings.Join(e.Modalities, ","))
}

func (e *UnsupportedMediaError) Is(target error) bool { return target == ErrUnsupportedMedia }
