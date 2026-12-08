package repositories

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

const profileColumns = `id, provider_id, display_name, base_url, secret_ref, auth, headers_json, acp_adapter, acp_command, acp_model, created_at, updated_at`

func (s *Store) CreateProviderProfile(ctx context.Context, p *domain.ProviderProfile) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO provider_profiles(`+profileColumns+`)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, string(p.Kind), p.DisplayName, p.BaseURL, p.SecretRef, string(p.Auth), encodeHeaders(p.Headers),
		p.ACPAdapter, p.ACPCommand, p.ACPModel,
		stamp(p.CreatedAt), stamp(p.UpdatedAt))
	return err
}

type rowScanner interface{ Scan(dest ...any) error }

func scanProfile(row rowScanner) (*domain.ProviderProfile, error) {
	var p domain.ProviderProfile
	var kind, auth, headers, created, updated string
	if err := row.Scan(&p.ID, &kind, &p.DisplayName, &p.BaseURL, &p.SecretRef, &auth, &headers, &p.ACPAdapter, &p.ACPCommand, &p.ACPModel, &created, &updated); err != nil {
		return nil, err
	}
	p.Kind, p.Auth, p.Headers = domain.ProviderKind(kind), domain.AuthScheme(auth), decodeHeaders(headers)
	p.CreatedAt, p.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &p, nil
}

func (s *Store) GetProviderProfile(ctx context.Context, id string) (*domain.ProviderProfile, error) {
	p, err := scanProfile(s.db.QueryRowContext(ctx,
		`SELECT `+profileColumns+` FROM provider_profiles WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return p, err
}

func (s *Store) ListProviderProfiles(ctx context.Context) ([]domain.ProviderProfile, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+profileColumns+` FROM provider_profiles ORDER BY rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ProviderProfile
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) UpdateProviderProfile(ctx context.Context, p *domain.ProviderProfile) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE provider_profiles SET provider_id = ?, display_name = ?, base_url = ?, secret_ref = ?,
		 auth = ?, headers_json = ?, acp_adapter = ?, acp_command = ?, acp_model = ?, updated_at = ?
		 WHERE id = ?`,
		string(p.Kind), p.DisplayName, p.BaseURL, p.SecretRef, string(p.Auth), encodeHeaders(p.Headers),
		p.ACPAdapter, p.ACPCommand, p.ACPModel,
		stamp(p.UpdatedAt), p.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteProviderProfile(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM provider_profiles WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func encodeHeaders(headers map[string]string) string {
	if len(headers) == 0 {
		return "{}"
	}
	raw, _ := model.MarshalDeterministic(headers)
	return string(raw)
}

func decodeHeaders(raw string) map[string]string {
	var headers map[string]string
	_ = json.Unmarshal([]byte(raw), &headers)
	if len(headers) == 0 {
		return nil
	}
	return headers
}
