package domain

import "time"

// UserMode is a Mode the user created in Settings. Built-in Modes stay in the
// read-only catalog in internal/modes; only these records are persisted.
// ToolIDs are explicit references to built-in or MCP tool IDs. A Mode's tool
// set is enforced at call time by policy (TAD §15, ticket #83).
type UserMode struct {
	ID                string
	Name              string
	Instructions      string
	ToolIDs           []string
	SkillIDs          []string
	Workspace         string // none | attached | project
	PermissionProfile string
	ContextPolicy     string
	// MaxTurns is this Mode's per-run Turn budget (#231); zero inherits the
	// default (8).
	MaxTurns  int
	CreatedAt time.Time
	UpdatedAt time.Time
}
