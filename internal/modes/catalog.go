// Package modes owns the built-in Mode catalog. A Mode is a working
// environment: instructions, tools, skills, workspace, permissions and context
// policy. A model is one field selected for a run, not the Mode itself
// (GLOSSARY.md, TAD §10.1).
package modes

import "errors"

const (
	ModeChat       = "chat"
	ModeRiset      = "riset"
	ModePenulisan  = "penulisan"
	ModeAnalisData = "analis-data"
	ModeCoding     = "coding"
)

var (
	ErrUnknownMode     = errors.New("unknown Mode")
	ErrModeUnavailable = errors.New("Mode is not available in this phase")
	ErrModeReadOnly    = errors.New("built-in Mode is read-only")
)

// VisualFirstInstructions is product instruction text shared by every Mode
// (TAD §12A.15, ticket #30). A concept or process question gets a visual before
// its explanation; a short answer stays text. It is static, so it cannot
// perturb the byte-stable prefix: it is identical on every turn.
const VisualFirstInstructions = "For concept or process questions, call render_ui or create_artifact FIRST, then write the explanation after the tool result. Simple answers stay text. Artifacts must be self-contained interactive HTML with inline SVG or HiDPI Canvas (scale by devicePixelRatio), report their size with resize(), and never import unbundled Artifact runtime stubs (bundled = false)."

// Mode is the declarative configuration of a working environment. Tool and
// skill IDs are references; their contents are never part of this catalog.
type Mode struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Instructions      string   `json:"instructions"`
	ToolsetIDs        []string `json:"toolsetIds"`
	SkillIDs          []string `json:"skillIds"`
	Workspace         string   `json:"workspace"`
	PermissionProfile string   `json:"permissionProfile"`
	ContextPolicy     string   `json:"contextPolicy"`
	// MaxTurns is this Mode's per-run Turn budget (#231), decoupled from the
	// web-search budget. Zero means DefaultMaxTurns.
	MaxTurns  int  `json:"maxTurns"`
	Available bool `json:"available"`
	Phase     int  `json:"phase"`
	// BuiltIn marks the read-only catalog entries. User Modes are editable.
	BuiltIn bool `json:"builtIn"`
}

// DefaultMaxTurns is inherited by custom Modes that do not override the
// Turn budget (#231).
const DefaultMaxTurns = 8

// Analis Data ships with query_table in Phase 4. Coding stays listed but not
// selectable until its shell exists (Phase 5).
var builtins = []Mode{
	{
		ID: ModeChat, Name: "Chat",
		Instructions: "", ToolsetIDs: []string{}, SkillIDs: []string{},
		Workspace: "none", PermissionProfile: "read-only", ContextPolicy: "full-history",
		MaxTurns: 8, Available: true, Phase: 1, BuiltIn: true,
	},
	{
		ID: ModeRiset, Name: "Riset",
		Instructions: "Research the question carefully. Prefer verifiable sources and cite them with the answer.",
		ToolsetIDs:   []string{}, SkillIDs: []string{},
		Workspace: "none", PermissionProfile: "read-only", ContextPolicy: "full-history",
		MaxTurns: 16, Available: true, Phase: 2, BuiltIn: true,
	},
	{
		ID: ModePenulisan, Name: "Penulisan",
		Instructions: "Draft and revise text with a clear outline. Keep sections distinct and avoid repetition.",
		ToolsetIDs:   []string{}, SkillIDs: []string{},
		Workspace: "none", PermissionProfile: "read-only", ContextPolicy: "full-history",
		MaxTurns: 8, Available: true, Phase: 3, BuiltIn: true,
	},
	{
		ID: ModeAnalisData, Name: "Analis Data",
		Instructions: "Load attached CSV, TSV, JSON or XLSX data with query_table (one table per workbook sheet) and answer with one read-only SELECT; show the method used. No Python and no shell.",
		// query_table, read_document (#73), the calculator and the visual
		// tools are available in Phase 4.
		ToolsetIDs: []string{"query_table", "read_document", "calculator", "render_ui", "load_skill"}, SkillIDs: []string{},
		Workspace: "attached", PermissionProfile: "data-worker", ContextPolicy: "full-history",
		MaxTurns: 12, Available: true, Phase: 4, BuiltIn: true,
	},
	{
		ID: ModeCoding, Name: "Coding",
		Instructions: "Work in the project workspace. Run tests and explain changes before editing files.",
		ToolsetIDs:   []string{"file_read", "shell"}, SkillIDs: []string{},
		Workspace: "project", PermissionProfile: "sandboxed-shell", ContextPolicy: "full-history",
		MaxTurns: 12, Available: false, Phase: 5, BuiltIn: true,
	},
}

// List returns a copy of the built-in catalog, including unavailable Modes so
// the UI can show them as "coming later".
func List() []Mode {
	return append([]Mode(nil), builtins...)
}

// Select resolves an ID (empty means Chat) and rejects Modes that are not
// available in v1.
func Select(id string) (Mode, error) {
	if id == "" {
		id = ModeChat
	}
	for _, mode := range builtins {
		if mode.ID == id {
			if !mode.Available {
				return Mode{}, ErrModeUnavailable
			}
			return mode, nil
		}
	}
	return Mode{}, ErrUnknownMode
}
