// Package tools owns the built-in, bounded tools available to an agent run.
// No tool executes a shell, evaluates arbitrary code, or escapes its allowed
// roots. Risk, timeout and output caps are part of every registered schema.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

const defaultTimeout = 2 * time.Second

type Risk string

const (
	RiskCompute  Risk = "compute"
	RiskReadOnly Risk = "read_only"
	RiskWrite    Risk = "write"
)

// Source identifies where a tool came from. Built-ins leave it empty; MCP
// tools carry SourceMCP so the policy broker can gate them by origin.
const (
	SourceBuiltin = "builtin"
	SourceMCP     = "mcp"
)

// Spec is the provider-neutral registration record for one tool.
type Spec struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	Risk        Risk
	Timeout     time.Duration
	// Source, Egress and PermissionProfile are discovery/policy metadata. They
	// never enter the frozen provider tool list (ADR-0003).
	Source            string
	Egress            string
	PermissionProfile string
	MaxOutputBytes    int
}

// Tool is implemented only by built-ins in this package.
type Tool interface {
	Spec() Spec
	Execute(ctx context.Context, args json.RawMessage) (string, error)
}

// resultTool lets built-in tools populate Result metadata (such as ArtifactID
// and ArtifactRef for Tier 2 artifacts) without relying on output truncation.
type resultTool interface {
	Tool
	ExecuteResult(ctx context.Context, args json.RawMessage) (Result, error)
}

// ConversationSearcher is the repository capability the search tool needs;
// no tool talks to SQL directly.
type ConversationSearcher interface {
	SearchConversations(ctx context.Context, query string, limit int) ([]domain.SearchResult, error)
}

type Config struct {
	ArtifactsDir   string
	WorkspaceRoots []string
	AttachedFiles  []string
	Search         ConversationSearcher
	OutputCap      int // 0 means 4096 bytes
	NewID          func() string
	// Artifacts opts the registry into the Tier 2 artifact tools (#28). Nil
	// keeps #22's frozen tool set and request bytes unchanged.
	Artifacts ArtifactEditor
	// WebSearch is the application-owned chain seam. A nil value keeps the
	// websearch tool registered but returns a typed config error when called.
	WebSearch      WebSearchService
	WebSearchUsage WebSearchUsageRecorder
	// ProjectDocs is the project knowledge index seam. A nil value keeps
	// search_project_docs unregistered so existing unit tests and frozen
	// request bytes stay unchanged (ADR-0001, ADR-0003).
	ProjectDocs ProjectDocSearcher
	// Skills is the custom SKILL.md pack seam (ticket #179). A nil value
	// keeps activate_skill and read_skill_resource unregistered so existing
	// unit tests and frozen request bytes stay unchanged.
	Skills SkillLookup
}

// Result is a normalized tool outcome. Oversized output never leaves the
// registry: it becomes an artifact plus a short summary.
type Result struct {
	Output      string
	Summary     string
	ArtifactID  string
	ArtifactRef string
	Truncated   bool
	Duration    time.Duration
}

type Registry struct {
	// mu guards tools and defs: a discovery refresh may run while a
	// conversation is executing tool calls (#139).
	mu        sync.RWMutex
	tools     map[string]*boundedTool
	defs      []model.ToolDefinition
	artifacts *ArtifactStore
	outputCap int
}

// New builds the built-in toolset. Definitions are frozen at construction so
// later discovery cannot change request bytes (ADR-0001, ADR-0003).
func New(cfg Config) *Registry {
	if cfg.OutputCap <= 0 {
		cfg.OutputCap = 4096
	}
	if cfg.NewID == nil {
		cfg.NewID = randomArtifactID
	}
	r := &Registry{
		tools:     make(map[string]*boundedTool),
		artifacts: NewArtifactStore(cfg.ArtifactsDir),
		outputCap: cfg.OutputCap,
	}
	r.artifacts.NewID = cfg.NewID
	r.register(fileTool{roots: cfg.WorkspaceRoots, attached: cfg.AttachedFiles, readLimit: cfg.OutputCap * 4})
	// read_document keeps each page/chunk well below the output cap so long
	// documents page cleanly instead of becoming a single artifact summary.
	documentMax := cfg.OutputCap / 2
	if documentMax < 256 {
		documentMax = 256
	}
	r.register(documentTool{roots: cfg.WorkspaceRoots, attached: cfg.AttachedFiles, max: documentMax})
	r.register(searchTool{
		roots: cfg.WorkspaceRoots, search: cfg.Search, readLimit: cfg.OutputCap / 2,
	})
	r.register(calculator{})
	r.register(webSearchTool{svc: cfg.WebSearch, budget: newWebSearchBudget(), usage: cfg.WebSearchUsage})
	if cfg.ProjectDocs != nil {
		r.register(projectDocsTool{search: cfg.ProjectDocs})
	}
	if cfg.Skills != nil {
		r.register(activateSkillTool{lookup: cfg.Skills})
		r.register(readSkillResourceTool{lookup: cfg.Skills})
	}
	r.register(artifactTool{artifacts: r.artifacts})
	if cfg.Artifacts != nil {
		registerArtifactTools(r, cfg.Artifacts)
	}
	return r
}

// Register adds an additional built-in after New. Definitions are re-sorted so
// the provider request layout stays deterministic (ADR-0001).
func (r *Registry) Register(t Tool) { r.register(t) }

// RegisterDiscovery makes a tool executable through call_tool without adding
// its schema to the frozen provider tool list (ADR-0003). It is promoted to a
// native definition only at compaction.
func (r *Registry) RegisterDiscovery(t Tool) {
	spec := t.Spec()
	if spec.Timeout <= 0 {
		spec.Timeout = defaultTimeout
	}
	if spec.MaxOutputBytes <= 0 || spec.MaxOutputBytes > r.outputCap {
		spec.MaxOutputBytes = r.outputCap
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[spec.Name] = &boundedTool{tool: t, spec: spec}
}

// ClearDiscovery removes every discovery-only tool with the given source. It
// never touches the frozen provider list (ADR-0003); callers use it before
// re-registering a changed set so stale entries cannot linger.
func (r *Registry) ClearDiscovery(source string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, bt := range r.tools {
		if bt.spec.Source == source {
			delete(r.tools, name)
		}
	}
}

// EnabledSpecs returns every executable tool in deterministic name order,
// including discovery-only tools that are not in the frozen Definitions.
func (r *Registry) EnabledSpecs() []Spec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	specs := make([]Spec, 0, len(names))
	for _, name := range names {
		specs = append(specs, r.tools[name].spec)
	}
	return specs
}

func (r *Registry) register(t Tool) {
	spec := t.Spec()
	if spec.Timeout <= 0 {
		spec.Timeout = defaultTimeout
	}
	if spec.MaxOutputBytes <= 0 || spec.MaxOutputBytes > r.outputCap {
		spec.MaxOutputBytes = r.outputCap
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[spec.Name] = &boundedTool{tool: t, spec: spec}
	r.defs = append(r.defs, model.ToolDefinition{
		Name: spec.Name, Description: spec.Description, InputSchema: append(json.RawMessage(nil), spec.InputSchema...),
	})
	sort.Slice(r.defs, func(i, j int) bool { return r.defs[i].Name < r.defs[j].Name })
}

// Definitions returns a frozen copy of the tool schemas sent to the provider.
func (r *Registry) Definitions() []model.ToolDefinition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]model.ToolDefinition(nil), r.defs...)
}

func (r *Registry) Spec(name string) (Spec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	bt, ok := r.tools[name]
	if !ok {
		return Spec{}, false
	}
	return bt.spec, true
}

// Execute dispatches one call under its timeout and output cap.
func (r *Registry) Execute(ctx context.Context, call model.ToolCall) (Result, error) {
	r.mu.RLock()
	bt, ok := r.tools[call.Name]
	r.mu.RUnlock()
	if !ok {
		return Result{}, fmt.Errorf("unknown tool %q", call.Name)
	}
	start := time.Now()
	runCtx, cancel := context.WithTimeout(ctx, bt.spec.Timeout)
	defer cancel()
	result, err := bt.ExecuteResult(runCtx, call.Input)
	result.Duration = time.Since(start)
	if err != nil {
		return Result{Duration: result.Duration}, err
	}
	if len(result.Output) > bt.spec.MaxOutputBytes {
		art, err := r.artifacts.Write(call.Name, result.Output)
		if err != nil {
			return result, err
		}
		summary := summarize(result.Output, 256)
		result.Output, result.Summary = summary, summary
		result.ArtifactID, result.ArtifactRef, result.Truncated = art.ID, art.Ref, true
		return result, nil
	}
	result.Summary = summarize(result.Output, 256)
	return result, nil
}

func summarize(out string, max int) string {
	runes := []rune(out)
	if len(runes) <= max {
		return out
	}
	return string(runes[:max]) + " … [diringkas]"
}

// boundedTool fixes the registered limits so a tool cannot raise its own cap.
type boundedTool struct {
	tool Tool
	spec Spec
}

func (b *boundedTool) Spec() Spec { return b.spec }
func (b *boundedTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return b.tool.Execute(ctx, args)
}
func (b *boundedTool) ExecuteResult(ctx context.Context, args json.RawMessage) (Result, error) {
	if rt, ok := b.tool.(resultTool); ok {
		return rt.ExecuteResult(ctx, args)
	}
	out, err := b.tool.Execute(ctx, args)
	if err != nil {
		return Result{}, err
	}
	return Result{Output: out}, nil
}
