// Package agent is the application-owned agent runtime (ADR-0012): Engine
// invokes the Sasmita-owned loop directly, cancellation flows through the
// run's Go context, and the app checkpoint store is the sole recovery source.
// The model wire format stays in app-owned adapters (ADR-0002).
package agent

import (
	"context"
	"encoding/json"

	ctxlayout "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/genui"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/tools/discovery"
)

// Engine is the only surface appsvc sees. Its inputs and outputs are domain
// and app-owned model types. Cancelling ctx cancels the run.
type Engine interface {
	Run(ctx context.Context, req Request, emit func(domain.AgentSignal)) (Result, error)
}

type Request struct {
	ConversationID string
	RunID          string
	CheckpointID   string // stable across a retry, so an approval survives restart
	Mode           string
	ProjectID      string
	ScopeRoots     []string
	// AllowedToolIDs is the active Mode's explicit set; EnforceToolset is true
	// only for user Modes (ticket #83).
	AllowedToolIDs []string
	EnforceToolset bool
	ModelRef       string
	// MaxTurns overrides the engine default for this run (Mode Riset gets more).
	MaxTurns int
	// LimitedSupport comes from the S3 gate: this model loses meta-tools and
	// the visual-first instruction for this run.
	LimitedSupport bool
	History        []domain.Message
	// Provider selects the adapter for this run. Nil keeps the engine's
	// configured adapter (profile-based shells resolve one adapter per run).
	Provider model.ModelProvider
	// ProviderKind is "acp" for ACP runs (#232); ACPContinuation is set only
	// when appsvc proved a native continuation (guarantee + ACP checkpoint).
	ProviderKind    string
	ACPContinuation *model.ACPContinuationRequest
}

type Result struct {
	Text string
	// Reasoning is the accumulated display-only reasoning across every turn of
	// this run. It is never part of the answer or the active context.
	Reasoning string
	Blocks    []json.RawMessage
	Usage     *model.Usage
	// LastTurnUsage is the final (no-tool-call) Turn's own usage (#228), so
	// the caller can record usage once per Turn instead of re-recording the
	// aggregate already persisted with each tool turn. Nil when the final
	// turn emitted no usage.
	LastTurnUsage *model.Usage
	// TTFTMS is the first provider turn's request start to its first delta.
	// GenerationMS sums every provider turn's streaming span; time spent in
	// tool execution or waiting on an Approval sits between turns and is
	// deliberately excluded (ticket #140).
	TTFTMS       int64
	GenerationMS int64
}

// CheckpointStore is the app-owned Get/Set([]byte) checkpoint store. It is
// the sole recovery source for a paused run (see States).
type CheckpointStore interface {
	Get(ctx context.Context, checkPointID string) ([]byte, bool, error)
	Set(ctx context.Context, checkPointID string, checkPoint []byte) error
}

type Config struct {
	Provider  model.ModelProvider
	Media     model.MediaSource
	Tools     *tools.Registry
	GenUI     *genui.Store
	MaxTurns  int
	States    CheckpointStore // app-owned pause state, under its own key prefix
	Approvals ApprovalGate
	Discovery *discovery.Service
	NewID     func() string
}

func New(cfg Config) Engine {
	if cfg.MaxTurns <= 0 {
		cfg.MaxTurns = 4
	}
	definitions := []model.ToolDefinition(nil)
	if cfg.Tools != nil {
		definitions = cfg.Tools.Definitions()
	}
	return &engine{
		cfg:     cfg,
		builder: ctxlayout.Builder{Tools: definitions, Media: cfg.Media},
	}
}

type engine struct {
	cfg     Config
	builder ctxlayout.Builder
}

// limitedSupportDefinitions removes the S3-gated features for a model that
// failed the gate: discovery meta-tools and the visual-first tool set. Other
// built-ins (calculator, search, read_project_file, write_artifact) stay.
func limitedSupportDefinitions(defs []model.ToolDefinition) []model.ToolDefinition {
	gated := map[string]bool{
		"find_tools": true, "call_tool": true,
		"render_ui": true, "load_skill": true,
		"create_artifact": true, "edit_artifact": true, "rewrite_artifact": true,
	}
	out := make([]model.ToolDefinition, 0, len(defs))
	for _, def := range defs {
		if gated[def.Name] {
			continue
		}
		out = append(out, def)
	}
	return out
}

func isACPRequest(req Request, fallback model.ModelProvider) bool {
	if req.ProviderKind == model.ProviderACP {
		return true
	}
	provider := req.Provider
	if provider == nil {
		provider = fallback
	}
	if aware, ok := provider.(model.ProviderKindAware); ok {
		return aware.ProviderKind() == model.ProviderACP
	}
	return false
}

func (e *engine) Run(ctx context.Context, req Request, emit func(domain.AgentSignal)) (Result, error) {
	definitions := e.builder.Tools
	systemPrompt := ""
	if req.LimitedSupport {
		// S3 fallback: no meta-tools, no visual-first instruction, and no
		// OpenUI Lang instructions (#253).
		definitions = limitedSupportDefinitions(definitions)
		systemPrompt = ctxlayout.BasicSystemPrompt
	} else {
		if e.cfg.Discovery != nil {
			definitions = e.cfg.Discovery.Definitions(req.ConversationID)
		}
		if isACPRequest(req, e.cfg.Provider) {
			if prompt := genui.OpenUIInlinePrompt(); prompt != "" {
				systemPrompt = ctxlayout.BasicSystemPrompt + "\n\n" + prompt
			}
		}
	}
	loop := &loopAgent{
		engine: e, req: req, emit: emit,
		working:        append([]domain.Message(nil), req.History...),
		builder:        ctxlayout.Builder{Tools: definitions, Media: e.cfg.Media, SystemPrompt: systemPrompt},
		limitedSupport: req.LimitedSupport,
	}
	result, err := loop.execute(ctx, emit)
	if err != nil {
		// Normalize a cancelled run to the context error the run state
		// machine (#21) already understands; a failed run yields no result.
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, err
	}
	return result, nil
}
