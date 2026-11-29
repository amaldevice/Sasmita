package domain

import "time"

// MediaItem is the durable metadata of one imported image. The bytes live in
// the app-owned media store, addressed by Hash; only this record is in SQLite
// (TAD §15, ticket #66).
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

// ContentPart returns the canonical image part for this item. Active context
// derives the provider's image block from it at request time.
func (i MediaItem) ContentPart() ContentPart {
	return ContentPart{
		Type: "image", MediaID: i.ID, MIME: i.MIME, Name: i.Name,
		Width: i.Width, Height: i.Height, Size: i.Size,
	}
}
