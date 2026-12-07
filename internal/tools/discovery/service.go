package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/tools"
)

const maxResultBytes = 8192

// Service owns the meta-tools, the local index and per-conversation promotion
// state. It is created before the provider tool list is frozen (ADR-0003).
type Service struct {
	registry   *tools.Registry
	index      *Index
	dispatcher *Dispatcher
	base       []model.ToolDefinition

	mu     sync.RWMutex
	stages map[string]map[string]Stage // conversation -> tool -> stage
}

// New registers the meta-tools, then freezes the native definition list that
// every new conversation starts with. query_table is the first discovery-only
// tool (ticket #74): executable through call_tool, absent from the wire list.
func New(registry *tools.Registry, cfg DispatcherConfig) *Service {
	s := &Service{
		registry:   registry,
		dispatcher: NewDispatcher(registry, cfg),
		stages:     make(map[string]map[string]Stage),
	}
	registry.Register(&findToolsTool{service: s})
	registry.Register(&callToolTool{service: s})
	s.index = NewIndex(registry.EnabledSpecs())
	s.base = registry.Definitions()
	return s
}

// RefreshIndex rebuilds the local index from the registry's currently enabled
// tools. Only discovery grows: the frozen native definitions and every
// conversation's promotion stage stay untouched, so an active conversation
// keeps the tool list it was frozen with (ADR-0001, ADR-0003).
func (s *Service) RefreshIndex() {
	index := NewIndex(s.registry.EnabledSpecs())
	s.mu.Lock()
	s.index = index
	s.mu.Unlock()
}

// Definitions returns the frozen base list plus tools promoted at a previous
// compaction of this conversation. It is identical on every turn until then.
func (s *Service) Definitions(conversationID string) []model.ToolDefinition {
	s.mu.RLock()
	promoted := make([]string, 0, len(s.stages[conversationID]))
	for name, stage := range s.stages[conversationID] {
		if stage == StagePromoted {
			promoted = append(promoted, name)
		}
	}
	s.mu.RUnlock()
	sort.Strings(promoted)
	out := append([]model.ToolDefinition(nil), s.base...)
	seen := make(map[string]bool, len(out))
	for _, def := range out {
		seen[def.Name] = true
	}
	for _, name := range promoted {
		if seen[name] {
			continue
		}
		spec, ok := s.registry.Spec(name)
		if !ok {
			continue
		}
		out = append(out, model.ToolDefinition{
			Name: spec.Name, Description: spec.Description,
			InputSchema: append(json.RawMessage(nil), spec.InputSchema...),
		})
		seen[name] = true
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Note records a tool used through call_tool. It keeps the older caller shape
// on the same guarded path as Discover.
func (s *Service) Note(conversationID, name string) {
	s.Discover(conversationID, name, false)
}

// StageOf reports a tool's stage for one conversation. A tool never used stays
// indexed, including before the conversation has any recorded state.
func (s *Service) StageOf(conversationID, name string) Stage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if stage, ok := s.stages[conversationID][name]; ok {
		return stage
	}
	return StageIndexed
}

// Discover advances a tool from index to discovered. A limited-support run has
// no meta-tools, so its fallback gate refuses the transition outright (S3).
func (s *Service) Discover(conversationID, name string, limitedSupport bool) bool {
	if limitedSupport || conversationID == "" || name == "" {
		return false
	}
	return s.advance(conversationID, name, StageDiscovered)
}

// advance applies a stage transition only when the guard allows it. An
// already-promoted tool stays promoted; an indexed tool cannot be promoted
// without first being discovered.
func (s *Service) advance(conversationID, name string, to Stage) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	from := StageIndexed
	if stage, ok := s.stages[conversationID][name]; ok {
		from = stage
	}
	if !from.CanTransitionTo(to) {
		return false
	}
	if s.stages[conversationID] == nil {
		s.stages[conversationID] = make(map[string]Stage)
	}
	s.stages[conversationID][name] = to
	return true
}

// Promote is called only at compaction, the one allowed prefix reset point.
// It moves discovered tools to promoted and leaves indexed tools untouched.
func (s *Service) Promote(conversationID string) []string {
	s.mu.RLock()
	names := make([]string, 0, len(s.stages[conversationID]))
	for name, stage := range s.stages[conversationID] {
		if stage == StageDiscovered {
			names = append(names, name)
		}
	}
	s.mu.RUnlock()
	sort.Strings(names)
	for _, name := range names {
		s.advance(conversationID, name, StagePromoted)
	}
	return names
}

// Find returns the ranked result as a compact, bounded tool-result string.
// Mode-scoped tools stay hidden from Modes that do not own them.
func (s *Service) Find(query, mode string) (string, error) {
	s.mu.RLock()
	index := s.index
	s.mu.RUnlock()
	hits := index.Search(query, 5)
	if mode != modes.ModeAnalisData {
		visible := hits[:0]
		for _, hit := range hits {
			if hit.Name == "query_table" {
				continue
			}
			visible = append(visible, hit)
		}
		hits = visible
	}
	for {
		encoded, err := model.MarshalDeterministic(struct {
			Count int   `json:"count"`
			Tools []hit `json:"tools"`
		}{Count: len(hits), Tools: hits})
		if err != nil {
			return "", err
		}
		if len(encoded) <= maxResultBytes || len(hits) == 0 {
			return string(encoded), nil
		}
		hits = hits[:len(hits)-1]
	}
}

// Resolve turns a call_tool envelope into the real call used for policy,
// approval and execution. The assistant tool_use block stays the original
// envelope in canonical history (ADR-0003).
func (s *Service) Resolve(ctx context.Context, call model.ToolCall) (model.ToolCall, error) {
	var in struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return model.ToolCall{}, fmt.Errorf("call_tool: invalid arguments: %w", err)
	}
	if in.Name == "" {
		return model.ToolCall{}, fmt.Errorf("call_tool: name is required")
	}
	if in.Name == "query_table" && modeFromContext(ctx) != modes.ModeAnalisData {
		return model.ToolCall{}, fmt.Errorf("call_tool: tool %q is not enabled in this Mode", in.Name)
	}
	if _, ok := s.registry.Spec(in.Name); !ok {
		return model.ToolCall{}, fmt.Errorf("call_tool: tool %q is not enabled", in.Name)
	}
	if len(in.Args) == 0 {
		in.Args = json.RawMessage(`{}`)
	}
	return model.ToolCall{ID: call.ID, Name: in.Name, Input: in.Args}, nil
}

// Call dispatches one resolved tool call through the bounded dispatcher.
func (s *Service) Call(ctx context.Context, call model.ToolCall) (tools.Result, error) {
	return s.dispatcher.Call(ctx, call.Name, call.Input)
}

func modeFromContext(ctx context.Context) string {
	if scope, ok := tools.ScopeFrom(ctx); ok {
		return scope.Mode
	}
	return ""
}

var _ tools.Tool = (*findToolsTool)(nil)

type findToolsTool struct{ service *Service }

func (t *findToolsTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "find_tools",
		Description: "Find enabled tools by keyword using the local index. Returns up to five tools with their full schemas as a tool result; does not change the tool list.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["query"],` +
			`"properties":{"query":{"type":"string"}}}`),
		Risk: tools.RiskReadOnly,
	}
}

func (t *findToolsTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(args, &in); err != nil || in.Query == "" {
		return `{"count":0,"tools":[]}`, nil
	}
	return t.service.Find(in.Query, modeFromContext(ctx))
}

var _ tools.Tool = (*callToolTool)(nil)

type callToolTool struct{ service *Service }

func (t *callToolTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "call_tool",
		Description: "Call any enabled tool by name with its arguments. The target schema is validated in Go; policy and approval apply to the target tool.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name","args"],` +
			`"properties":{"name":{"type":"string"},"args":{"type":"object"}}}`),
		Risk: tools.RiskCompute,
	}
}

func (t *callToolTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	call, err := t.service.Resolve(ctx, model.ToolCall{Input: args})
	if err != nil {
		return "", err
	}
	result, err := t.service.Call(ctx, call)
	if err != nil {
		return "", err
	}
	return result.Output, nil
}
