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
	ID     string
	Hash   string
	Kind   string
	MIME   string
	Size   int64
	Width  int
	Height int
	// DurationSeconds is recorded for audio (ticket #71) and reused by video.
	// It is zero for images and documents, and NULL for pre-#71 rows.
	// It is the container-reported duration of audio/video and is never
	// derived by decoding frames (ticket #72).
	DurationSeconds float64
	Name            string
	ConversationID  string
	CreatedAt       time.Time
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
		DurationSeconds: i.DurationSeconds,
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

// IsMedia reports whether a part references stored media rather than text.
func IsMedia(p ContentPart) bool { return p.MediaID != "" }

// MediaDescription is the one-line stand-in used when active context or a
// compaction summary represents stored media. It names the kind and the
// original file name; canonical history keeps the full part (ticket #67).
func (p ContentPart) MediaDescription() string {
	name := p.Name
	if name == "" {
		name = p.MediaID
	}
	return "[" + p.Type + ": " + name + "]"
}
