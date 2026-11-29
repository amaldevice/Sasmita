package repositories

import (
	"context"
	"database/sql"

	"github.com/amaldevice/sasmita/internal/domain"
)

// Duration for both audio and video lives in media_items.duration_seconds,
// added by migration 020 (ticket #71). Keeping the SQL here leaves the image
// columns and the shared media repository untouched (ticket #72).

func (s *Store) SetMediaDuration(ctx context.Context, id string, seconds float64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE media_items SET duration_seconds = ? WHERE id = ?`, seconds, id)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) GetMediaDuration(ctx context.Context, id string) (float64, error) {
	var value sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `SELECT duration_seconds FROM media_items WHERE id = ?`, id).Scan(&value)
	if err == sql.ErrNoRows {
		return 0, domain.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return value.Float64, nil
}
