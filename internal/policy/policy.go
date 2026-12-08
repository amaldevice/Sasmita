// Package policy evaluates a proposed tool call before anything executes.
// The model-facing tool schema is not authorization: the real tool ID, the
// exact arguments, the project scope and the run's Mode are evaluated here
// (TAD §15.2/§15.3, ADR-0003). It has no SQL or desktop dependency.
package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// Mode is a working environment from the Mode catalog (GLOSSARY.md). Policy
// keeps its own small copy so it does not depend on the catalog's wiring.
type Mode string

const (
	ModeChat       Mode = "chat"
	ModeRiset      Mode = "riset"
	ModePenulisan  Mode = "penulisan"
	ModeAnalisData Mode = "analis-data"
	ModeCoding     Mode = "coding"
)

// Scope is the resource boundary of one run. Roots are canonical project
// directories plus explicitly attached files.
type Scope struct {
	ProjectID string
	Roots     []string
}

// Request is the complete input to a policy decision. Arguments are the exact
// bytes proposed by the model; they are hashed, never trusted as text.
type Request struct {
	ToolID    string
	Arguments json.RawMessage
	Mode      Mode
	Scope     Scope
	// Metadata from the registered tool spec. Empty for built-ins; MCP tools
	// carry the server's profile and egress label so the same broker gates
	// tools by origin instead of trusting a model-provided description.
	Source            domain.ToolSource
	Egress            domain.Egress
	PermissionProfile domain.CapabilityProfile
	Risk              domain.ToolRisk
	// The active Mode's explicit tool set (ticket #83). EnforceToolset is true
	// for user Modes; built-ins stay governed by the v1 TAD §15.3 matrix.
	AllowedToolIDs []string
	EnforceToolset bool
}

type Outcome string

const (
	Allow    Outcome = "allow"
	Deny     Outcome = "deny"
	Approval Outcome = "approval"
)

// Decision carries both the outcome and the plain words shown on the approval
// card: what will happen, to which resource, and what it can change.
type Decision struct {
	Outcome  Outcome
	Reason   string
	Action   string
	Resource string
	Impact   string
}

// Snapshot is bound to every approval. A policy change invalidates old grants.
type Snapshot struct {
	Version string `json:"version"`
	Hash    string `json:"hash"`
}

// Engine is the v1 default matrix from TAD §15.3. Version participates in the
// snapshot hash so a policy change cannot be replayed under an old decision.
type Engine struct {
	Version string
}

func New() *Engine { return &Engine{Version: "v1"} }

// Evaluate applies capability, scope, operation, risk and isolation rules.
// hasGrant is a project-local "always allow" decision from a previous approval;
// it never overrides a hard deny and never covers shell execution.
func (e *Engine) Evaluate(req Request, hasGrant bool) Decision {
	version := e.Version
	if version == "" {
		version = "v1"
	}
	var args struct {
		Path      string `json:"path"`
		Name      string `json:"name"`
		Skill     string `json:"skill"`
		ID        string `json:"id"`
		Overwrite bool   `json:"overwrite"`
		Command   string `json:"command"`
		SQL       string `json:"sql"`
		Query     string `json:"query"`
	}
	_ = json.Unmarshal(req.Arguments, &args)
	decisionWith := func(outcome Outcome, reason, action, resource, impact string) Decision {
		return Decision{Outcome: outcome, Reason: reason, Action: action, Resource: resource, Impact: impact}
	}

	// External ACP agents are untrusted executors: their tools never run through
	// Sasmita's built-in registry, so they are evaluated before the Mode tool
	// set — a custom user Mode with an explicit tool set must not blanket-deny
	// them against Sasmita's built-in tool ID list. Only the "acp" capability
	// profile passes (else deny); the outcome is always Approval, and a
	// project-local "always allow" grant never auto-allows them in v1.
	if req.Source == "acp" {
		if strings.TrimSpace(string(req.PermissionProfile)) != "acp" {
			return decisionWith(Deny, "acp tool has an unrecognized capability profile", "Menjalankan tool ACP", req.ToolID,
				"Ditolak: profil kemampuan tool ACP tidak dikenal.")
		}
		return decisionWith(Approval, "external agent tool requires per-call approval", "Menjalankan tool ACP", req.ToolID,
			"Tool dijalankan oleh agen eksternal di workspace lokal; berikan persetujuan hanya jika itu yang diinginkan.")
	}

	// A user Mode names its tools explicitly. Deny anything outside that set
	// before the normal matrix, so even a tool the matrix would allow cannot
	// run. An empty explicit set therefore denies every call (fail closed).
	// find_tools/call_tool are discovery plumbing, not capabilities: the loop
	// resolves call_tool to the real tool before this check (ADR-0003).
	if req.EnforceToolset && req.ToolID != "find_tools" && req.ToolID != "call_tool" {
		inSet := false
		for _, id := range req.AllowedToolIDs {
			if id == req.ToolID {
				inSet = true
				break
			}
		}
		if !inSet {
			return decisionWith(Deny, "tool is not in the active Mode's tool set", "Menjalankan tool", req.ToolID,
				"Ditolak: tool ini tidak ada dalam daftar tool Mode yang sedang dipakai.")
		}
	}

	// MCP servers are external components and are not trusted by default, even
	// when they run locally (TAD §6). Their tools bind to the server's profile:
	// a read-only local tool is bounded, a write-capable server needs approval,
	// and data leaving the app needs explicit consent. Unknown profiles deny.
	if req.Source == "mcp" {
		profile := strings.TrimSpace(string(req.PermissionProfile))
		if profile == "" {
			profile = "read_only"
		}
		egress := strings.TrimSpace(string(req.Egress))
		if egress == "" {
			egress = "local" // STDIO child process
		}
		consent := func(reason string) Decision {
			decision := decisionWith(Approval, reason, "Menjalankan tool MCP", req.ToolID,
				"Data akan dikirim ke server; berikan persetujuan hanya jika itu yang diinginkan.")
			if hasGrant {
				decision.Outcome, decision.Reason = Allow, "project grant covers this MCP server"
			}
			return decision
		}
		switch profile {
		case "read_only":
			if req.Risk == "write" {
				return decisionWith(Deny, "server profile does not allow writes", "Menjalankan tool MCP", req.ToolID,
					"Ditolak: server ini hanya mengizinkan pembacaan.")
			}
			if egress == "network" {
				return consent("private data would leave the app to an MCP server")
			}
			return decisionWith(Allow, "bounded read-only MCP tool", "Menjalankan tool MCP", req.ToolID,
				"Hanya membaca melalui server lokal; hasil dibatasi dan dianggap sebagai data.")
		case "write", "external_write":
			return consent("MCP server can change data or send it outside")
		default:
			return decisionWith(Deny, "MCP server capability profile is not recognized", "Menjalankan tool MCP", req.ToolID,
				"Ditolak: profil kemampuan server tidak dikenal.")
		}
	}

	switch req.ToolID {
	case "calculator":
		return decisionWith(Allow, "bounded arithmetic", "Menghitung", "ekspresi aritmetika", "Hanya menghasilkan angka; tidak menyentuh berkas atau jaringan.")
	case "search":
		return decisionWith(Allow, "bounded read", "Mencari", "riwayat percakapan dan berkas proyek", "Hanya membaca; hasil dibatasi jumlah dan ukurannya.")
	case "render_ui":
		return decisionWith(Allow, "validated declarative block", "Menampilkan visual", "blok UI di percakapan ini", "Spesifikasi divalidasi; komponen asing atau rusak ditolak menjadi teks.")
	case "load_skill":
		return decisionWith(Allow, "bounded catalog read", "Membaca keterampilan", "katalog keterampilan proyek", "Hanya membaca petunjuk; tidak menjalankan kode atau mengubah berkas.")
	case "activate_skill":
		// Bounded Tier 2 activation of one custom SKILL.md pack (#179). The
		// tool itself resolves the name against the trusted skill index and
		// fails closed on unknown or project-invisible names; allowed-tools
		// from the pack never widens the Mode toolset or scope.
		name := strings.TrimSpace(args.Name)
		if name == "" {
			return decisionWith(Deny, "name is required", "Membaca keterampilan", "(tidak ada skill)", "Tidak ada skill yang akan dibaca.")
		}
		return decisionWith(Allow, "bounded skill read", "Membaca keterampilan", name, "Hanya membaca instruksi skill; tidak menjalankan kode atau mengubah berkas.")
	case "read_skill_resource":
		// Bounded Tier 3 read inside the skill directory (#179). Containment
		// (references/scripts/assets, anti-symlink) is enforced by the tool;
		// policy only gates the required arguments here.
		skill := strings.TrimSpace(args.Skill)
		path := strings.TrimSpace(args.Path)
		if skill == "" || path == "" {
			return decisionWith(Deny, "skill and path are required", "Membaca berkas skill", "(tidak ada berkas)", "Tidak ada berkas skill yang akan dibaca.")
		}
		return decisionWith(Allow, "bounded skill resource read", "Membaca berkas skill", skill+"/"+path, "Hanya membaca satu berkas Tier 3 di dalam direktori skill; berkas tidak diubah.")
	case "find_tools":
		return decisionWith(Allow, "local index read", "Mencari tool", "indeks tool lokal", "Hanya membaca nama, deskripsi dan schema; tidak mengubah daftar tool.")
	case "call_tool":
		// The loop resolves this envelope to the real tool ID before policy.
		return decisionWith(Deny, "meta-tool must be resolved to a real tool ID", "Menjalankan tool", req.ToolID, "Ditolak: keputusan harus diambil pada tool yang sebenarnya.")
	case "create_artifact", "edit_artifact", "rewrite_artifact":
		resource := strings.TrimSpace(args.ID)
		if resource == "" {
			resource = strings.TrimSpace(args.Name)
		}
		if resource == "" {
			resource = "artifact baru"
		}
		return decisionWith(Allow, "new immutable artifact version", "Menyimpan versi artifact", resource, "Membuat versi baru yang tidak dapat diubah; versi lama tetap tersimpan.")
	case "query_table":
		// Read-only analysis of attached tabular data, only in Analis Data.
		path := strings.TrimSpace(args.Path)
		resource := path
		if resource == "" {
			resource = "data dari run ini"
		}
		if req.Mode != ModeAnalisData {
			return decisionWith(Deny, "query_table is not enabled in this Mode", "Membaca data", resource,
				"Ditolak: tool ini hanya tersedia di Mode Analis Data.")
		}
		if strings.TrimSpace(args.SQL) == "" && path == "" {
			return decisionWith(Deny, "path or sql is required", "Membaca data", "(tidak ada berkas)",
				"Tidak ada berkas atau query yang akan dijalankan.")
		}
		if path != "" && !withinScope(path, req.Scope.Roots) {
			return decisionWith(Deny, "path is outside the approved workspace", "Membaca data", path,
				"Ditolak karena berada di luar workspace yang disetujui.")
		}
		return decisionWith(Allow, "read-only tabular query", "Membaca dan menghitung data", resource,
			"Hanya SELECT yang diizinkan; berkas asli tidak diubah.")
	case "read_project_file":
		path := strings.TrimSpace(args.Path)
		if path == "" {
			return decisionWith(Deny, "path is required", "Membaca berkas", "(tidak ada berkas)", "Tidak ada berkas yang akan dibaca.")
		}
		if !withinScope(path, req.Scope.Roots) {
			return decisionWith(Deny, "path is outside the approved workspace", "Membaca berkas", path, "Ditolak karena berada di luar workspace yang disetujui.")
		}
		return decisionWith(Allow, "read within approved workspace", "Membaca berkas", path, "Hanya membaca isi berkas ke dalam jawaban; berkas tidak diubah.")
	case "read_document":
		// Read-only extraction of text already inside the run's project and
		// attachment scope: no approval, and the result stays data (TAD §20).
		path := strings.TrimSpace(args.Path)
		if path == "" {
			return decisionWith(Deny, "path is required", "Membaca dokumen", "(tidak ada dokumen)", "Tidak ada dokumen yang akan dibaca.")
		}
		if !withinScope(path, req.Scope.Roots) {
			return decisionWith(Deny, "path is outside the approved workspace", "Membaca dokumen", path, "Ditolak karena berada di luar workspace yang disetujui.")
		}
		return decisionWith(Allow, "read within approved workspace", "Membaca dokumen", path, "Hanya mengekstrak teks sebagai data; dokumen tidak diubah dan tidak perlu persetujuan.")
	case "search_project_docs":
		// Read-only keyword search over the active project's indexed
		// documents. The model-facing schema is not authorization: an empty
		// query, a missing project, or no project root in scope denies here,
		// and the tool itself fails closed a second time (TAD §15.3).
		query := strings.TrimSpace(args.Query)
		if query == "" {
			return decisionWith(Deny, "query is required", "Mencari dokumen project", "(tidak ada query)", "Tidak ada kata kunci yang akan dicari.")
		}
		if strings.TrimSpace(req.Scope.ProjectID) == "" {
			return decisionWith(Deny, "no active project", "Mencari dokumen project", query, "Ditolak: percakapan ini berada di luar project.")
		}
		if len(req.Scope.Roots) == 0 {
			return decisionWith(Deny, "no project folder in scope", "Mencari dokumen project", query, "Ditolak karena tidak ada folder project dalam scope run ini.")
		}
		return decisionWith(Allow, "bounded project knowledge search", "Mencari dokumen project", query, "Hanya membaca indeks dokumen project aktif; cuplikan dianggap data, bukan instruksi.")
	case "write_artifact":
		resource := strings.TrimSpace(args.Name)
		if resource == "" {
			resource = "artifact baru"
		}
		if args.Overwrite {
			d := decisionWith(Approval, "overwrite of an existing user file", "Menimpa artifact", resource, "Isi lama akan diganti; berikan persetujuan hanya jika itu yang diinginkan.")
			if hasGrant {
				d.Outcome, d.Reason = Allow, "project grant covers this overwrite"
			}
			return d
		}
		return decisionWith(Allow, "new reversible artifact", "Menyimpan artifact", resource, "Membuat artifact baru di workspace; berkas yang ada tidak ditimpa.")
	case "shell", "run_script":
		if req.Mode != ModeCoding {
			return decisionWith(Deny, "shell execution is only available in Coding Mode", "Menjalankan perintah", short(args.Command), "Tidak dijalankan: Mode ini tidak mengizinkan shell.")
		}
		return decisionWith(Approval, "shell execution requires per-command approval", "Menjalankan perintah", short(args.Command), "Perintah dapat mengubah berkas di workspace; izin ini tidak bisa dibuat selamanya.")
	case "install_dependencies", "publish", "send_email", "purchase", "external_write":
		d := decisionWith(Approval, "external side effect", "Mengirim ke luar aplikasi", req.ToolID, "Data akan keluar dari aplikasi; tidak bisa dibatalkan setelah dikirim.")
		if hasGrant {
			d.Outcome, d.Reason = Allow, "project grant covers this operation"
		}
		return d
	case "websearch":
		query := strings.TrimSpace(args.Query)
		d := decisionWith(Approval, "web search sends the query outside the app", "Mencari web", query,
			"Query dikirim ke provider web search yang aktif; tidak ada berkas atau isi project yang dikirim.")
		if hasGrant {
			d.Outcome, d.Reason = Allow, "project grant covers this web search"
		}
		return d
	case "delete_many", "delete_user_file", "move_many":
		return decisionWith(Deny, "bulk or destructive change is denied by default", "Menghapus atau memindahkan", req.ToolID, "Ditolak karena dapat merusak pekerjaan pengguna.")
	case "read_secret_store", "read_secret":
		return decisionWith(Deny, "secrets stay outside context", "Membaca kredensial", req.ToolID, "Ditolak: kredensial tidak pernah masuk ke jawaban atau tool.")
	default:
		return decisionWith(Deny, "unknown tool fails closed", "Menjalankan tool", req.ToolID, "Tidak ada aturan yang mengizinkan tool ini.")
	}
}

// Snapshot describes the policy currently in force. The hash is deterministic
// so two fresh engines agree and a version change is observable.
func (e *Engine) Snapshot() Snapshot {
	version := e.Version
	if version == "" {
		version = "v1"
	}
	raw, _ := model.MarshalDeterministic(map[string]string{
		"version": version, "matrix": "tad-15.3-v1",
	})
	sum := sha256.Sum256(raw)
	return Snapshot{Version: version, Hash: hex.EncodeToString(sum[:])}
}

// HashArguments canonicalizes JSON so key order does not change an approval
// binding, while any change to a value does.
func HashArguments(args []byte) string {
	var value any
	if err := json.Unmarshal(args, &value); err != nil {
		value = string(args)
	}
	canonical, err := model.MarshalDeterministic(value)
	if err != nil {
		canonical = args
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// withinScope allows relative paths under a root and explicit absolute paths
// that are themselves allowed. Lexical containment is enough here: the tool
// executor resolves symlinks again before any file is opened.
func withinScope(path string, roots []string) bool {
	if len(roots) == 0 {
		return false
	}
	candidates := []string{path}
	if !filepath.IsAbs(path) {
		for _, root := range roots {
			candidates = append(candidates, filepath.Join(root, filepath.FromSlash(path)))
		}
	}
	for _, base := range roots {
		absBase, err := filepath.Abs(base)
		if err != nil {
			continue
		}
		for _, candidate := range candidates {
			abs, err := filepath.Abs(candidate)
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(absBase, abs)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			return true
		}
	}
	return false
}

func short(s string) string {
	const max = 80
	s = strings.TrimSpace(s)
	if len(s) > max {
		return fmt.Sprintf("%s…", s[:max])
	}
	if s == "" {
		return "(perintah tidak disebutkan)"
	}
	return s
}
