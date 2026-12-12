package repositories

import (
	"context"
	"database/sql"
	"sort"
	"strings"

	"github.com/amaldevice/sasmita/internal/domain"
)

const userModeColumns = `id, name, instructions, tool_ids_json, skill_ids_json,
	workspace, permission_profile, context_policy, max_turns, created_at, updated_at`

// normalizeModeIDs makes the persisted tool set deterministic: blank entries
// and duplicates go away, and the remaining IDs are sorted. The same JSON is
// written for two equivalent sets, so approval snapshots never churn.
func normalizeModeIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (s *Store) CreateUserMode(ctx context.Context, mode *domain.UserMode) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO user_modes(`+userModeColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		mode.ID, mode.Name, mode.Instructions,
		encodeJSON(normalizeModeIDs(mode.ToolIDs)), encodeJSON(normalizeModeIDs(mode.SkillIDs)),
		mode.Workspace, mode.PermissionProfile, mode.ContextPolicy, mode.MaxTurns,
		stamp(mode.CreatedAt), stamp(mode.UpdatedAt))
	return err
}

func scanUserMode(row rowScanner) (*domain.UserMode, error) {
	var mode domain.UserMode
	var tools, skills, created, updated string
	if err := row.Scan(&mode.ID, &mode.Name, &mode.Instructions, &tools, &skills,
		&mode.Workspace, &mode.PermissionProfile, &mode.ContextPolicy, &mode.MaxTurns, &created, &updated); err != nil {
		return nil, err
	}
	mode.ToolIDs = decodeStrings(tools)
	mode.SkillIDs = decodeStrings(skills)
	mode.CreatedAt, mode.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &mode, nil
}

func (s *Store) GetUserMode(ctx context.Context, id string) (*domain.UserMode, error) {
	mode, err := scanUserMode(s.db.QueryRowContext(ctx,
		`SELECT `+userModeColumns+` FROM user_modes WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	return mode, err
}

func (s *Store) ListUserModes(ctx context.Context) ([]domain.UserMode, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userModeColumns+` FROM user_modes ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.UserMode
	for rows.Next() {
		mode, err := scanUserMode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *mode)
	}
	return out, rows.Err()
}

func (s *Store) UpdateUserMode(ctx context.Context, mode *domain.UserMode) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE user_modes SET name = ?, instructions = ?, tool_ids_json = ?, skill_ids_json = ?,
		 workspace = ?, permission_profile = ?, context_policy = ?, max_turns = ?, updated_at = ? WHERE id = ?`,
		mode.Name, mode.Instructions,
		encodeJSON(normalizeModeIDs(mode.ToolIDs)), encodeJSON(normalizeModeIDs(mode.SkillIDs)),
		mode.Workspace, mode.PermissionProfile, mode.ContextPolicy, mode.MaxTurns,
		stamp(mode.UpdatedAt), mode.ID)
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

func (s *Store) DeleteUserMode(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM user_modes WHERE id = ?`, id)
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
