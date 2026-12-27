package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
)

// CreateApproval stores the exact request the user is about to authorize. The
// binding columns are unique so a racing duplicate cannot create two waits.
func (s *Store) CreateApproval(ctx context.Context, a *domain.Approval) error {
	if !domain.ValidApprovalStatus(a.Status) {
		return fmt.Errorf("invalid approval status %q", a.Status)
	}
	if a.Decision != "" && !domain.ValidDecision(a.Decision) {
		return domain.ErrInvalidDecision
	}
	if a.Status == domain.ApprovalResolved && !domain.ValidDecision(a.Decision) {
		return domain.ErrInvalidDecision
	}
	var resolved any
	if a.ResolvedAt != nil {
		resolved = stamp(*a.ResolvedAt)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO approvals(id, run_id, conversation_id, call_id, tool_id, mode, project_id,
		    status, decision, arguments_json, args_hash, policy_hash, action_text, resource_text,
		    impact_text, message, created_at, resolved_at, provider_session_id, attempt_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.RunID, a.ConversationID, a.CallID, a.ToolID, a.Mode, a.ProjectID,
		a.Status, a.Decision, string(a.Arguments), a.ArgsHash, a.PolicyHash,
		a.Action, a.Resource, a.Impact, a.Message, stamp(a.CreatedAt), resolved, a.ProviderSessionID, a.AttemptID)
	return err
}

func (s *Store) GetApproval(ctx context.Context, id string) (*domain.Approval, error) {
	return s.scanApproval(ctx, `SELECT id, run_id, conversation_id, call_id, tool_id, mode, project_id,
		status, decision, arguments_json, args_hash, policy_hash, action_text, resource_text,
		impact_text, message, created_at, resolved_at, provider_session_id, attempt_id FROM approvals WHERE id = ?`, id)
}

// FindApproval returns the newest approval for one exact tool-call binding.
func (s *Store) FindApproval(ctx context.Context, runID, callID, argsHash, policyHash string) (*domain.Approval, error) {
	return s.scanApproval(ctx, `SELECT id, run_id, conversation_id, call_id, tool_id, mode, project_id,
		status, decision, arguments_json, args_hash, policy_hash, action_text, resource_text,
		impact_text, message, created_at, resolved_at, provider_session_id, attempt_id FROM approvals
		WHERE run_id = ? AND call_id = ? AND args_hash = ? AND policy_hash = ?
		ORDER BY rowid DESC LIMIT 1`, runID, callID, argsHash, policyHash)
}

// FindPendingApprovalByCall returns the newest still-pending approval for
// one call, regardless of the binding it was created under (#229). The
// coordinator supersedes it when the exact-binding lookup misses.
func (s *Store) FindPendingApprovalByCall(ctx context.Context, runID, callID string) (*domain.Approval, error) {
	return s.scanApproval(ctx, `SELECT id, run_id, conversation_id, call_id, tool_id, mode, project_id,
		status, decision, arguments_json, args_hash, policy_hash, action_text, resource_text,
		impact_text, message, created_at, resolved_at, provider_session_id, attempt_id FROM approvals
		WHERE run_id = ? AND call_id = ? AND status = ?
		ORDER BY rowid DESC LIMIT 1`, runID, callID, domain.ApprovalPending)
}

func (s *Store) scanApproval(ctx context.Context, query string, args ...any) (*domain.Approval, error) {
	var a domain.Approval
	var raw, created string
	var resolved sql.NullString
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&a.ID, &a.RunID, &a.ConversationID, &a.CallID, &a.ToolID, &a.Mode, &a.ProjectID,
		&a.Status, &a.Decision, &raw, &a.ArgsHash, &a.PolicyHash, &a.Action, &a.Resource,
		&a.Impact, &a.Message, &created, &resolved, &a.ProviderSessionID, &a.AttemptID)
	if err == sql.ErrNoRows {
		return nil, domain.ErrApprovalNotFound
	}
	if err != nil {
		return nil, err
	}
	a.Arguments = json.RawMessage(raw)
	a.CreatedAt = parseStamp(created)
	if resolved.Valid {
		t := parseStamp(resolved.String)
		a.ResolvedAt = &t
	}
	return &a, nil
}

// TransitionApproval is the single write path for approval state. It reads the
// persisted status inside a transaction and applies the domain guard before
// updating, so no caller can overwrite a decision by naming a different from
// state. An empty decision and a nil timestamp leave those columns untouched.
func (s *Store) TransitionApproval(ctx context.Context, id string, to domain.ApprovalStatus, decision domain.ApprovalDecision, at *time.Time) error {
	if !domain.ValidApprovalStatus(string(to)) {
		return domain.ErrIllegalApprovalTransition
	}
	if decision != "" && !domain.ValidDecision(string(decision)) {
		return domain.ErrInvalidDecision
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var current string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM approvals WHERE id = ?`, id).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrApprovalNotFound
		}
		return err
	}
	from := domain.ApprovalStatus(current)
	if !from.CanTransitionTo(to) {
		return domain.ErrIllegalApprovalTransition
	}
	var resolved any
	if at != nil {
		resolved = stamp(*at)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE approvals SET status = ?,
		     decision = CASE WHEN ? = '' THEN decision ELSE ? END,
		     resolved_at = COALESCE(?, resolved_at)
		 WHERE id = ? AND status = ?`,
		string(to), string(decision), string(decision), resolved, id, current)
	if err != nil {
		return err
	}
	if err := changed(res); err != nil {
		return domain.ErrIllegalApprovalTransition
	}
	return tx.Commit()
}

// ResolveApproval persists a first decision only. A second resolution cannot
// overwrite it, even if a stale UI still shows the card.
func (s *Store) ResolveApproval(ctx context.Context, id, status, decision string, at time.Time) error {
	if domain.ApprovalStatus(status) != domain.ApprovalStatusResolved {
		return domain.ErrIllegalApprovalTransition
	}
	return s.TransitionApproval(ctx, id, domain.ApprovalStatusResolved, domain.ApprovalDecision(decision), &at)
}

// ResolveApprovalWithGrant persists a first decision and, when grant is
// non-nil (an "always" decision), its project grant in ONE transaction
// (#274). The grant row exists only if the decision committed: a lost race
// (card already resolved/superseded) or a failing grant INSERT rolls the
// decision back with it, so no orphan grant can outlive a rejected decision.
func (s *Store) ResolveApprovalWithGrant(ctx context.Context, id, decision string, at time.Time, grant *domain.PolicyGrant) error {
	if !domain.ValidDecision(decision) {
		return domain.ErrInvalidDecision
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var current string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM approvals WHERE id = ?`, id).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrApprovalNotFound
		}
		return err
	}
	if !domain.ApprovalStatus(current).CanTransitionTo(domain.ApprovalStatusResolved) {
		return domain.ErrIllegalApprovalTransition
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE approvals SET status = ?, decision = ?, resolved_at = ?
		 WHERE id = ? AND status = ?`,
		string(domain.ApprovalStatusResolved), decision, stamp(at), id, current)
	if err != nil {
		return err
	}
	if err := changed(res); err != nil {
		return domain.ErrIllegalApprovalTransition
	}
	if grant != nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO policy_grants(id, project_id, tool_id, resource_hash, policy_hash, created_at)
			VALUES(?,?,?,?,?,?)`, grant.ID, grant.ProjectID, grant.ToolID, grant.ResourceHash, grant.PolicyHash, stamp(grant.CreatedAt)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SupersedeApproval marks a pending approval unusable when its request changed.
// A resolved card is terminal; the runtime opens a fresh card for a resumed
// allow_conversation call instead of overwriting the persisted decision.
func (s *Store) SupersedeApproval(ctx context.Context, id string) error {
	return s.TransitionApproval(ctx, id, domain.ApprovalStatusSuperseded, "", nil)
}

func (s *Store) ListApprovals(ctx context.Context, conversationID string) ([]domain.Approval, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, run_id, conversation_id, call_id, tool_id, mode, project_id,
		status, decision, arguments_json, args_hash, policy_hash, action_text, resource_text,
		impact_text, message, created_at, resolved_at, provider_session_id, attempt_id FROM approvals
		WHERE conversation_id = ? ORDER BY rowid ASC`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Approval
	for rows.Next() {
		var a domain.Approval
		var raw, created string
		var resolved sql.NullString
		if err := rows.Scan(
			&a.ID, &a.RunID, &a.ConversationID, &a.CallID, &a.ToolID, &a.Mode, &a.ProjectID,
			&a.Status, &a.Decision, &raw, &a.ArgsHash, &a.PolicyHash, &a.Action, &a.Resource,
			&a.Impact, &a.Message, &created, &resolved, &a.ProviderSessionID, &a.AttemptID); err != nil {
			return nil, err
		}
		a.Arguments = json.RawMessage(raw)
		a.CreatedAt = parseStamp(created)
		if resolved.Valid {
			t := parseStamp(resolved.String)
			a.ResolvedAt = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) AddGrant(ctx context.Context, g *domain.PolicyGrant) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO policy_grants(id, project_id, tool_id, resource_hash, policy_hash, created_at)
		VALUES(?,?,?,?,?,?)`, g.ID, g.ProjectID, g.ToolID, g.ResourceHash, g.PolicyHash, stamp(g.CreatedAt))
	return err
}

func (s *Store) HasGrant(ctx context.Context, projectID, toolID, resourceHash, policyHash string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `
		SELECT 1 FROM policy_grants
		WHERE project_id = ? AND tool_id = ? AND resource_hash = ? AND policy_hash = ? LIMIT 1`,
		projectID, toolID, resourceHash, policyHash).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) ListGrants(ctx context.Context, projectID string) ([]domain.PolicyGrant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, project_id, tool_id, resource_hash, policy_hash, created_at
		FROM policy_grants WHERE project_id = ? ORDER BY rowid ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PolicyGrant
	for rows.Next() {
		var g domain.PolicyGrant
		var created string
		if err := rows.Scan(&g.ID, &g.ProjectID, &g.ToolID, &g.ResourceHash, &g.PolicyHash, &created); err != nil {
			return nil, err
		}
		g.CreatedAt = parseStamp(created)
		out = append(out, g)
	}
	return out, rows.Err()
}

// SaveCheckpoint/LoadCheckpoint implement the app-owned Get/Set([]byte)
// checkpoint store. Agent pause state lives under its own key prefix.
func (s *Store) SaveCheckpoint(ctx context.Context, id string, data []byte) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO checkpoints(id, state_blob, updated_at) VALUES(?,?,?)
		 ON CONFLICT(id) DO UPDATE SET state_blob = excluded.state_blob, updated_at = excluded.updated_at`,
		id, data, stamp(time.Now().UTC()))
	return err
}

func (s *Store) LoadCheckpoint(ctx context.Context, id string) ([]byte, bool, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT state_blob FROM checkpoints WHERE id = ?`, id).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	return data, err == nil, err
}

// DeleteCheckpoint removes a checkpoint. Deleting an absent id is a no-op,
// so terminal cleanup can run unconditionally (#228).
func (s *Store) DeleteCheckpoint(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM checkpoints WHERE id = ?`, id)
	return err
}

func (s *Store) Get(ctx context.Context, checkPointID string) ([]byte, bool, error) {
	return s.LoadCheckpoint(ctx, checkPointID)
}

func (s *Store) Set(ctx context.Context, checkPointID string, data []byte) error {
	return s.SaveCheckpoint(ctx, checkPointID, data)
}
