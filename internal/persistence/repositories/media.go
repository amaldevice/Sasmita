package repositories

import (
	"context"
	"database/sql"

	"github.com/amaldevice/sasmita/internal/domain"
)

// mediaColumns includes the nullable duration_seconds added by migration 020
// (ticket #71). Old rows read back as zero duration.
const mediaColumns = `id, hash, kind, mime_type, size_bytes, width, height, original_name, conversation_id, created_at, duration_seconds`

// CreateMediaItem stores only metadata. The imported bytes are written to the
// media store by internal/media before this call (ticket #66).
func (s *Store) CreateMediaItem(ctx context.Context, item *domain.MediaItem) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO media_items(`+mediaColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		item.ID, item.Hash, item.Kind, item.MIME, item.Size, item.Width, item.Height,
		item.Name, item.ConversationID, stamp(item.CreatedAt), item.DurationSeconds)
	return err
}

func scanMedia(row rowScanner) (*domain.MediaItem, error) {
	var item domain.MediaItem
	var created string
	var duration sql.NullFloat64
	if err := row.Scan(&item.ID, &item.Hash, &item.Kind, &item.MIME, &item.Size,
		&item.Width, &item.Height, &item.Name, &item.ConversationID, &created, &duration); err != nil {
		return nil, err
	}
	item.CreatedAt = parseStamp(created)
	item.DurationSeconds = duration.Float64
	return &item, nil
}

func (s *Store) GetMediaItem(ctx context.Context, id string) (*domain.MediaItem, error) {
	item, err := scanMedia(s.db.QueryRowContext(ctx,
		`SELECT `+mediaColumns+` FROM media_items WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return item, err
}

func (s *Store) GetMediaItemByHash(ctx context.Context, hash string) (*domain.MediaItem, error) {
	item, err := scanMedia(s.db.QueryRowContext(ctx,
		`SELECT `+mediaColumns+` FROM media_items WHERE hash = ?`, hash))
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return item, err
}

func (s *Store) ListMediaItems(ctx context.Context, conversationID string) ([]domain.MediaItem, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+mediaColumns+` FROM media_items WHERE conversation_id = ? ORDER BY rowid ASC`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MediaItem
	for rows.Next() {
		item, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}
