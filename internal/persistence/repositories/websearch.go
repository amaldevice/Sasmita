package repositories

import (
	"context"
	"database/sql"

	"github.com/amaldevice/sasmita/internal/domain"
)

const webSearchColumns = `id, position, enabled, secret_ref, api_key_env, base_url, created_at, updated_at`

func (s *Store) CreateWebSearchProvider(ctx context.Context, p *domain.WebSearchProvider) error {
	enabled := 0
	if p.Enabled {
		enabled = 1
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO websearch_providers(`+webSearchColumns+`) VALUES(?,?,?,?,?,?,?,?)`,
		p.ID, p.Position, enabled, p.SecretRef, p.APIKeyEnv, p.BaseURL,
		stamp(p.CreatedAt), stamp(p.UpdatedAt))
	return err
}

func scanWebSearch(row rowScanner) (*domain.WebSearchProvider, error) {
	var p domain.WebSearchProvider
	var enabled int
	var created, updated string
	if err := row.Scan(&p.ID, &p.Position, &enabled, &p.SecretRef, &p.APIKeyEnv, &p.BaseURL, &created, &updated); err != nil {
		return nil, err
	}
	p.Enabled = enabled != 0
	p.CreatedAt, p.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &p, nil
}

func (s *Store) GetWebSearchProvider(ctx context.Context, id string) (*domain.WebSearchProvider, error) {
	p, err := scanWebSearch(s.db.QueryRowContext(ctx,
		`SELECT `+webSearchColumns+` FROM websearch_providers WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, domain.ErrWebSearchProviderNotFound
	}
	return p, err
}

func (s *Store) ListWebSearchProviders(ctx context.Context) ([]domain.WebSearchProvider, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+webSearchColumns+` FROM websearch_providers ORDER BY position ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.WebSearchProvider
	for rows.Next() {
		p, err := scanWebSearch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) UpdateWebSearchProvider(ctx context.Context, p *domain.WebSearchProvider) error {
	enabled := 0
	if p.Enabled {
		enabled = 1
	}
	return changedRow(s.db.ExecContext(ctx,
		`UPDATE websearch_providers SET position = ?, enabled = ?, secret_ref = ?, api_key_env = ?,
		 base_url = ?, updated_at = ? WHERE id = ?`,
		p.Position, enabled, p.SecretRef, p.APIKeyEnv, p.BaseURL, stamp(p.UpdatedAt), p.ID))
}

func changedRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	return changed(res)
}
