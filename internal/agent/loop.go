package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/artifacts"
	ctxlayout "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/genui"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

// loopAgent runs the app-owned provider port and tool dispatcher. Engine
// invokes it directly with the run context; our adapters own the wire bytes
// (ADR-0002).
type loopAgent struct {
	engine         *engine
	req            Request
	emit           func(domain.AgentSignal)
	working        []domain.Message
	builder        ctxlayout.Builder
	limitedSupport bool
	// revisions counts rejected artifact attempts per artifact within this run.
	// The cap is deliberately per-run: disk Attempts are append-only history,
	// not a budget, and a new run starts with a fresh loop. The map is
	// checkpointed at an approval pause so a resume keeps the same budget. A
	// successful revision is an immutable version; a rejected one overwrites
	// nothing.
	revisions map[string]*artifactRevision
	// inFlight is the native Turn between its model stream and its atomic
	// commit (#228); turnsUsed counts model turns already streamed, so a
	// resumed attempt does not silently reset either (#229 uses both).
	inFlight  *inFlightTurn
	turnsUsed int
	// budgetNoted is checkpointed (#231) so a resumed attempt does not
	// append the final-turn note or re-emit the budget event.
	budgetNoted bool
	// ACP separate checkpoint (#232); nil for native runs.
	isACP      bool
	acp        *domain.ACPCheckpoint
	provenance *genui.Provenance
	searchURLs map[string]bool
}

type artifactRevision struct {
	Attempts int    `json:"attempts"`
	Reason   string `json:"reason,omitempty"`
	Ref      string `json:"ref,omitempty"`
}

func (l *loopAgent) execute(ctx context.Context, emit func(domain.AgentSignal)) (Result, error) {
	var result Result
	maxTurns := l.engine.cfg.MaxTurns
	if l.req.MaxTurns > 0 {
		maxTurns = l.req.MaxTurns
	}
	if l.req.CheckpointID != "" {
		// A resumed attempt continues from the state saved at the approval
		// wait, not from a fresh active context.
		l.restoreCheckpoint(ctx)
	}
	provider := l.req.Provider
	if provider == nil {
		provider = l.engine.cfg.Provider
	}
	if err := l.initACP(ctx, provider); err != nil {
		return result, err
	}
	var allText strings.Builder
	var allReasoning strings.Builder
	ttftRecorded := false
	// A restored in-flight Turn resumes without calling the model again
	// (#229): dispatchCalls skips done calls, converts executing calls to an
	// explicit unknown result, and routes pending calls through the normal
	// approval path. The turn was already counted when it first streamed, so
	// the loop below continues from turnsUsed — the same counter the Turn
	// budget (#231) is measured against, so a resumed attempt does not reset
	// it. A restored final Turn (turnsUsed at the limit) is the exception:
	// its calls were suppressed, never executed, so replay answers them
	// with budget-exhausted results instead of dispatching (#231).
	if l.inFlight != nil && len(l.inFlight.Calls) > 0 {
		if l.turnsUsed < 1 {
			l.turnsUsed = 1
		}
		resumed := make([]model.ToolCall, 0, len(l.inFlight.Calls))
		for _, c := range l.inFlight.Calls {
			resumed = append(resumed, model.ToolCall{
				ID: c.CallID, Name: c.Name,
				Input: append(json.RawMessage(nil), c.Input...),
			})
		}
		if l.budgetNoted && l.turnsUsed >= maxTurns {
			if err := l.suppressBudgetCalls(ctx, resumed, l.inFlight.AssistantBlocks, l.inFlight.Usage, emit); err != nil {
				result.Reasoning = allReasoning.String()
				return result, err
			}
		} else if err := l.dispatchCalls(ctx, resumed, nil, emit); err != nil {
			result.Reasoning = allReasoning.String()
			return result, err
		}
	}
	// Unbounded below: the final turn and the one extra request both return
	// or fail from inside the loop (#231), so turn never runs away.
	for turn := l.turnsUsed; ; turn++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		isFinal := turn == maxTurns-1
		isExtra := turn >= maxTurns
		if isFinal && !l.budgetNoted {
			// Append-only budget note on a new user turn (#231): it joins
			// canonical history and only ever extends the request prefix,
			// so prompt caches stay valid (no tool_choice forcing).
			noteID := l.newID()
			if id := l.checkpointID(); id != "" {
				// Deterministic across replay (finding 2): a crash between
				// the persisted note and the checkpoint clear re-emits the
				// same ID, which the canonical store holds as a no-op.
				noteID = id + "-turn-budget-note"
			}
			note := domain.Message{
				ID: noteID, ConversationID: l.req.ConversationID, Role: domain.RoleUser,
				Content: []domain.ContentPart{{Type: "context_note", Text: fmt.Sprintf(
					"[Turn budget: this is the final turn (%d of %d). Answer with the results available now, do not request more tools, and clearly identify any unfinished work.]",
					turn+1, maxTurns)}},
				CreatedAt: time.Now(),
			}
			l.working = append(l.working, note)
			l.budgetNoted = true
			emit(domain.AgentSignal{Kind: domain.AgentContextNote, Message: &note})
			emit(domain.AgentSignal{Kind: domain.AgentTurnBudgetReached, MaxTurns: maxTurns})
			if err := l.saveCheckpoint(ctx); err != nil {
				result.Reasoning = allReasoning.String()
				return result, err
			}
		}
		request := l.builder.Build(l.req.ConversationID, l.req.ModelRef, l.req.RunID, l.working)
		request.WorkDir = agentWorkDir(l.req.ScopeRoots)
		if l.isACP && l.req.ACPContinuation != nil {
			request.Continuation = l.req.ACPContinuation
		}
		// Bridge synchronous external-agent permission requests to the same
		// approval coordinator that gates built-in tools. The broker captures
		// this run's context, so a cancel unblocks the transport readLoop.
		request.ApprovalBroker = &acpApprovalBroker{
			gate:           l.engine.cfg.Approvals,
			runCtx:         ctx,
			runID:          l.req.RunID,
			checkpointID:   l.checkpointID(),
			conversationID: l.req.ConversationID,
			mode:           l.req.Mode,
			projectID:      l.req.ProjectID,
			scopeRoots:     l.req.ScopeRoots,
			allowedToolIDs: l.req.AllowedToolIDs,
			enforceToolset: l.req.EnforceToolset,
			saveACP: func(ctx context.Context, a *domain.Approval) error {
				return l.recordACPPendingApproval(ctx, a)
			},
			emit: emit,
		}
		var calls []model.ToolCall
		var blocks []json.RawMessage
		var turnUsage *model.Usage
		var text strings.Builder
		var obsErr error
		// The generation span starts at the provider request, not at the run.
		// Tool execution and Approval waits happen between turns and are
		// therefore outside every measured span (ticket #140).
		turnStarted := time.Now()
		firstDelta := false
		err := provider.Stream(ctx, request, func(ev model.StreamEvent) {
			if !firstDelta {
				firstDelta = true
				if !ttftRecorded {
					ttftRecorded = true
					result.TTFTMS = time.Since(turnStarted).Milliseconds()
				}
			}
			switch ev.Kind {
			case model.EventTextDelta:
				text.WriteString(ev.Text)
				emit(domain.AgentSignal{Kind: domain.AgentTextDelta, Text: ev.Text})
			case model.EventReasoningDelta:
				allReasoning.WriteString(ev.Text)
				emit(domain.AgentSignal{Kind: domain.AgentReasoningDelta, Text: ev.Text})
			case model.EventUsage:
				if ev.Usage != nil {
					addUsage(&result.Usage, ev.Usage)
					addUsage(&turnUsage, ev.Usage)
				}
			case model.EventToolUse:
				if ev.ToolCall != nil {
					calls = append(calls, *ev.ToolCall)
				}
			case model.EventToolObserved:
				// An external agent acted on its own side: surface the step on
				// the timeline without adding to calls or invoking Sasmita's
				// built-in tool registry (dispatchCalls).
				if ev.ToolCall != nil {
					obs, oerr := l.acpObservationFor(ctx, ev, ev.ToolCall)
					if oerr != nil {
						if obsErr == nil {
							obsErr = oerr
						}
						return
					}
					emit(domain.AgentSignal{
						Kind: domain.AgentToolExecuted,
						Tool: obs,
					})
				}
			case model.EventContentBlocks:
				blocks = append(blocks, ev.ContentBlocks...)
			}
		})
		result.GenerationMS += time.Since(turnStarted).Milliseconds()
		if obsErr != nil && err == nil {
			err = obsErr
		}
		if l.acp != nil && err != nil {
			_ = l.finishACP(ctx, domain.ACPStreamInterrupted)
		}
		if err != nil {
			return result, err
		}
		if l.acp != nil && len(calls) == 0 {
			if ferr := l.finishACP(ctx, domain.ACPStreamCompleted); ferr != nil {
				return result, ferr
			}
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		allText.WriteString(text.String())
		if len(calls) == 0 {
			// Finding 10: after the budget-exhausted extra request, only
			// text produced BY that request counts — cumulative
			// intermediate text from earlier turns does not rescue it.
			if isExtra && strings.TrimSpace(text.String()) == "" {
				result.Reasoning = allReasoning.String()
				return result, fmt.Errorf("agent exceeded %d tool turns without producing an answer", maxTurns)
			}
			result.Text = allText.String()
			result.Reasoning = allReasoning.String()
			result.Blocks = blocks
			result.LastTurnUsage = turnUsage
			return result, nil
		}
		if isExtra {
			// The one extra request still asked for tools: never execute
			// past the budget. Complete only with text produced BY this
			// extra request (finding 10); otherwise this is the failure
			// case (#231).
			if strings.TrimSpace(text.String()) != "" {
				result.Text = allText.String()
				result.Reasoning = allReasoning.String()
				result.Blocks = blocks
				result.LastTurnUsage = turnUsage
				return result, nil
			}
			result.Reasoning = allReasoning.String()
			return result, fmt.Errorf("agent exceeded %d tool turns without producing an answer", maxTurns)
		}
		if isFinal {
			// Final-turn tools are not executed (#231): each call gets a
			// budget-exhausted result, the pair commits like any answered
			// turn, and the loop takes its one extra request.
			l.turnsUsed = turn + 1
			if err := l.suppressBudgetCalls(ctx, calls, blocks, turnUsage, emit); err != nil {
				result.Reasoning = allReasoning.String()
				return result, err
			}
			continue
		}
		// The model stream is complete: checkpoint the whole in-flight Turn
		// (complete assistant blocks, every call pending, this Turn's usage)
		// before any tool runs (#228). A crash from here on retains it; a
		// crash during streaming wrote nothing, so partial text is discarded
		// and the model is simply called again from canonical history.
		l.turnsUsed = turn + 1
		l.inFlight = newInFlightTurn(calls, blocks, turnUsage)
		if err := l.saveCheckpoint(ctx); err != nil {
			result.Reasoning = allReasoning.String()
			return result, err
		}
		if err := l.dispatchCalls(ctx, calls, blocks, emit); err != nil {
			result.Reasoning = allReasoning.String()
			return result, err
		}
	}
}

// suppressBudgetCalls answers every final-turn call with a budget-exhausted
// tool result instead of executing it (#231), then commits the answered pair
// through the same AgentToolPair signal as an executed turn.
func (l *loopAgent) suppressBudgetCalls(ctx context.Context, calls []model.ToolCall, blocks []json.RawMessage, usage *model.Usage, emit func(domain.AgentSignal)) error {
	const reason = "turn budget exhausted: this tool call was not executed because the run reached its turn limit. Answer with the results available now and identify unfinished work; do not retry the tool."
	l.inFlight = newInFlightTurn(calls, blocks, usage)
	if err := l.saveCheckpoint(ctx); err != nil {
		return err
	}
	assistantBlocks := l.inFlight.AssistantBlocks
	resultBlocks := make([]json.RawMessage, 0, len(calls))
	for _, call := range calls {
		emit(domain.AgentSignal{Kind: domain.AgentToolFailed, Tool: domain.ToolActivity{
			CallID: call.ID, Name: call.Name, Executed: false, Error: reason,
		}})
		block := toolResultBlock(call.ID, "error: "+reason)
		resultBlocks = append(resultBlocks, block)
		if err := l.markCall(ctx, call.ID, callDone, block); err != nil {
			return err
		}
	}
	l.working = append(l.working,
		domain.Message{
			ID: l.newID(), ConversationID: l.req.ConversationID, Role: domain.RoleAssistant,
			Content: rawParts(assistantBlocks), CreatedAt: time.Now(),
		},
		domain.Message{
			ID: l.newID(), ConversationID: l.req.ConversationID, Role: domain.RoleUser,
			Content: rawParts(resultBlocks), CreatedAt: time.Now(),
		},
	)
	emit(domain.AgentSignal{
		Kind: domain.AgentToolPair,
		Tool: domain.ToolActivity{
			AssistantBlocks: assistantBlocks, ResultBlocks: resultBlocks, Executed: true,
			Usage: toDomainUsage(l.turnUsageOf()),
		},
	})
	l.inFlight = nil
	return l.saveCheckpoint(ctx)
}

// The bounded revision loop spans provider turns, so its state lives on the
// loop agent and is keyed by artifact rather than by tool call ID. Accepted
// revisions are immutable versions stored by artifacts.Service; only rejected
// attempts are counted here.
func isArtifactTool(name string) bool {
	switch name {
	case "create_artifact", "edit_artifact", "rewrite_artifact":
		return true
	}
	return false
}

func artifactIDFrom(call model.ToolCall) string {
	var in struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(call.Input, &in) == nil {
		return in.ID
	}
	return ""
}

func artifactRevisionKey(call model.ToolCall) string {
	if id := artifactIDFrom(call); id != "" {
		return id // one budget per artifact, shared by edit and rewrite
	}
	return call.Name // a rejected create has no artifact ID yet
}

func (l *loopAgent) revisionFor(call model.ToolCall) *artifactRevision {
	if l.revisions == nil {
		l.revisions = make(map[string]*artifactRevision)
	}
	key := artifactRevisionKey(call)
	rev := l.revisions[key]
	if rev == nil {
		rev = &artifactRevision{}
		l.revisions[key] = rev
	}
	return rev
}

// artifactValidationReason keeps the loop bounded only for genuine validation
// rejections. Infrastructure errors still take the ordinary tool-error path.
func artifactValidationReason(err error) (string, bool) {
	var validation *artifacts.ValidationError
	if errors.As(err, &validation) && validation.Reason != "" {
		return validation.Reason, true
	}
	var edit *artifacts.EditError
	if errors.As(err, &edit) && edit.Reason != "" {
		return edit.Reason, true
	}
	return "", false
}

// newInFlightTurn builds the checkpointed Turn from a completed model
// stream: complete assistant blocks (raw provider blocks where present,
// synthesized tool_use blocks otherwise) and one pending entry per call.
// rawToolUseByID indexes raw tool_use blocks by call ID (finding 11: one
// helper for the three identical probe loops).
func rawToolUseByID(blocks []json.RawMessage) map[string]json.RawMessage {
	byID := make(map[string]json.RawMessage, len(blocks))
	for _, raw := range blocks {
		var probe struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(raw, &probe) == nil && probe.Type == "tool_use" {
			byID[probe.ID] = append(json.RawMessage(nil), raw...)
		}
	}
	return byID
}

func newInFlightTurn(calls []model.ToolCall, blocks []json.RawMessage, usage *model.Usage) *inFlightTurn {
	rawByID := rawToolUseByID(blocks)
	turn := &inFlightTurn{Usage: usage}
	for _, call := range calls {
		turn.AssistantBlocks = append(turn.AssistantBlocks, toolUseBlock(call, rawByID[call.ID]))
		turn.Calls = append(turn.Calls, checkpointCall{
			CallID: call.ID, Name: call.Name,
			Input: append(json.RawMessage(nil), call.Input...), Status: callPending,
		})
	}
	return turn
}

func toDomainUsage(u *model.Usage) *domain.Usage {
	if u == nil {
		return nil
	}
	return &domain.Usage{
		ProviderID: u.ProviderID, ModelID: u.ModelID,
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
		CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
		UncachedTokens: u.UncachedTokens, Estimated: u.Estimated,
	}
}

func (l *loopAgent) dispatchCalls(ctx context.Context, calls []model.ToolCall, blocks []json.RawMessage, emit func(domain.AgentSignal)) error {
	rawByID := rawToolUseByID(blocks)
	// Resume snapshot (#229): statuses and complete assistant blocks as
	// checkpointed by the interrupted attempt. Captured by value so the
	// markCall writes during this dispatch cannot turn a pending call done.
	type resumedCallState struct {
		status callStatus
		result json.RawMessage
	}
	resumedByID := make(map[string]resumedCallState, len(calls))
	assistantByID := make(map[string]json.RawMessage, len(calls))
	if l.inFlight != nil {
		for _, c := range l.inFlight.Calls {
			resumedByID[c.CallID] = resumedCallState{status: c.Status, result: c.ResultBlock}
		}
		assistantByID = rawToolUseByID(l.inFlight.AssistantBlocks)
	}
	assistantBlockFor := func(call model.ToolCall) json.RawMessage {
		if raw, ok := assistantByID[call.ID]; ok {
			return raw
		}
		return toolUseBlock(call, rawByID[call.ID])
	}
	assistantBlocks := make([]json.RawMessage, 0, len(calls))
	resultBlocks := make([]json.RawMessage, 0, len(calls))
	// complete records a call's result block, marks the call done in the
	// checkpoint, and persists it — after every tool outcome (#228).
	complete := func(callID string, block json.RawMessage) error {
		resultBlocks = append(resultBlocks, block)
		return l.markCall(ctx, callID, callDone, block)
	}
	for _, call := range calls {
		if err := ctx.Err(); err != nil {
			return err
		}
		// At-most-once resume (#229): a done call reuses its stored result
		// block verbatim; an executing call is never silently retried — it
		// becomes an explicit unknown-result failure. Pending calls fall
		// through to the normal approval path below.
		if st, ok := resumedByID[call.ID]; ok {
			switch {
			case st.status == callDone && len(st.result) > 0:
				assistantBlocks = append(assistantBlocks, assistantBlockFor(call))
				resultBlocks = append(resultBlocks, append(json.RawMessage(nil), st.result...))
				continue
			case st.status == callExecuting:
				reason := "outcome unknown: tool execution was interrupted before its result was recorded; the call was not retried"
				emit(domain.AgentSignal{Kind: domain.AgentToolFailed, Tool: domain.ToolActivity{
					CallID: call.ID, Name: call.Name, Input: call.Input, Executed: false, Error: reason,
				}})
				assistantBlocks = append(assistantBlocks, assistantBlockFor(call))
				if err := complete(call.ID, toolResultBlock(call.ID, "error: "+reason)); err != nil {
					return err
				}
				continue
			}
		}
		// A call can still arrive from stored history even though the limited
		// model was never offered the meta-tools. Refuse it before policy and
		// execution so the gated feature stays off (S3 fallback).
		if l.limitedSupport && (call.Name == "find_tools" || call.Name == "call_tool") {
			reason := call.Name + " is not available for this model (limited support)"
			activity := domain.ToolActivity{CallID: call.ID, Name: call.Name, Executed: false, Error: reason}
			emit(domain.AgentSignal{Kind: domain.AgentToolFailed, Tool: activity})
			assistantBlocks = append(assistantBlocks, assistantBlockFor(call))
			if err := complete(call.ID, toolResultBlock(call.ID, "error: "+reason)); err != nil {
				return err
			}
			continue
		}
		// A meta-tool call is resolved to the real tool before policy, approval
		// and execution. The assistant block stays the envelope the model sent.
		effective := call
		viaMeta := false
		var err error
		if call.Name == "call_tool" && l.engine.cfg.Discovery != nil {
			var real model.ToolCall
			real, err = l.engine.cfg.Discovery.Resolve(ctx, call)
			if err != nil {
				activity := domain.ToolActivity{CallID: call.ID, Name: call.Name, Executed: false, Error: err.Error()}
				emit(domain.AgentSignal{Kind: domain.AgentToolFailed, Tool: activity})
				assistantBlocks = append(assistantBlocks, assistantBlockFor(call))
				if cerr := complete(call.ID, toolResultBlock(call.ID, "error: "+err.Error())); cerr != nil {
					return cerr
				}
				continue
			}
			effective, viaMeta = real, true
			l.engine.cfg.Discovery.Discover(l.req.ConversationID, real.Name, l.limitedSupport)
		}
		risk := domain.ToolRisk("unknown")
		var source domain.ToolSource
		var egress domain.Egress
		var profile domain.CapabilityProfile
		if l.engine.cfg.Tools != nil {
			if spec, ok := l.engine.cfg.Tools.Spec(effective.Name); ok {
				risk = domain.ToolRisk(spec.Risk)
				source, egress, profile = domain.ToolSource(spec.Source), domain.Egress(spec.Egress), domain.CapabilityProfile(spec.PermissionProfile)
			}
		}
		emit(domain.AgentSignal{
			Kind: domain.AgentToolProposed,
			Tool: domain.ToolActivity{
				CallID: call.ID, Name: effective.Name, Risk: string(risk), Input: effective.Input,
				Egress: string(egress), Executed: false,
			},
		})
		assistantBlocks = append(assistantBlocks, assistantBlockFor(call))

		if gate := l.engine.cfg.Approvals; gate != nil {
			// Persist the pause state before blocking: the process may die
			// while the approval card is still on screen (TAD §14.3).
			if err := l.saveCheckpoint(ctx); err != nil {
				return err
			}
			verdict, err := gate.Authorize(ctx, ApprovalRequest{
				RunID: l.req.RunID, CheckpointID: l.checkpointID(),
				ConversationID: l.req.ConversationID, CallID: call.ID, ToolID: effective.Name,
				Mode: l.req.Mode, ProjectID: l.req.ProjectID,
				Arguments: effective.Input, ScopeRoots: l.req.ScopeRoots,
				Source: source, Egress: egress, PermissionProfile: profile, Risk: risk,
				AllowedToolIDs: l.req.AllowedToolIDs, EnforceToolset: l.req.EnforceToolset,
				OnPending: func(a *domain.Approval) error {
					emit(domain.AgentSignal{Kind: domain.AgentApprovalRequired, Approval: a})
					return nil
				},
			})
			if err != nil {
				return err
			}
			if verdict.ApprovalID != "" {
				// The user answered a card. Announce the settled wait from the
				// run itself before the authorized tool runs, so the status
				// transition and its run.started cannot overtake this loop.
				emit(domain.AgentSignal{Kind: domain.AgentApprovalResolved})
			}
			if verdict.Denied {
				reason := verdict.Reason
				if reason == "" {
					reason = "tool was not approved"
				}
				activity := domain.ToolActivity{
					CallID: call.ID, Name: effective.Name, Risk: string(risk), Input: effective.Input,
					Executed: false, Error: reason,
				}
				emit(domain.AgentSignal{Kind: domain.AgentToolDenied, Tool: activity})
				if err := complete(call.ID, toolResultBlock(call.ID, "denied: "+reason)); err != nil {
					return err
				}
				continue
			}
		}

		// A revision loop that already hit its limit is never reopened by
		// another model turn. The last valid version stays current.
		if isArtifactTool(effective.Name) {
			if rev := l.revisionFor(effective); !artifacts.CanRevise(rev.Attempts) {
				activity := domain.ToolActivity{
					CallID: call.ID, Name: effective.Name, Risk: string(risk), Input: effective.Input,
					Executed: false, Error: "artifact revision limit reached: " + rev.Reason,
				}
				emit(domain.AgentSignal{Kind: domain.AgentToolFailed, Tool: activity})
				if err := complete(call.ID, toolResultBlock(call.ID,
					fmt.Sprintf("artifact revision limit reached after %d attempts: %s. Do not revise it again; explain the failure to the user.", rev.Attempts, rev.Reason))); err != nil {
					return err
				}
				continue
			}
		}

		started := time.Now()
		// Checkpointed as executing before the tool runs: a crash here is
		// distinguishable from one that never started the call (#228/#229).
		// Finding 1: if that persist fails the tool must NOT execute — a
		// silently pending replay after restart would double-execute it.
		if err := l.markCall(ctx, call.ID, callExecuting, nil); err != nil {
			return err
		}
		var out tools.Result
		if viaMeta {
			out, err = l.engine.cfg.Discovery.Call(ctx, effective)
		} else {
			out, err = l.engine.cfg.Tools.Execute(ctx, call)
		}
		activity := domain.ToolActivity{
			CallID: call.ID, Name: effective.Name, Risk: string(risk), Input: effective.Input,
			Egress: string(egress), Executed: err == nil, DurationMS: time.Since(started).Milliseconds(),
		}
		if err != nil {
			activity.Error = err.Error()
			if reason, ok := artifactValidationReason(err); ok && isArtifactTool(effective.Name) {
				rev := l.revisionFor(effective)
				rev.Attempts++
				rev.Reason = reason
				if rev.Ref == "" {
					if id := artifactIDFrom(effective); id != "" {
						rev.Ref = artifacts.Scheme + "://" + id
					}
				}
				activity.Error = fmt.Sprintf("%s (attempt %d of %d)", err.Error(), rev.Attempts, artifacts.MaxReviseAttempts)
				emit(domain.AgentSignal{Kind: domain.AgentToolFailed, Tool: activity})
				if !artifacts.CanRevise(rev.Attempts) {
					emit(domain.AgentSignal{
						Kind: domain.AgentArtifactRejected,
						ArtifactRejection: &domain.ArtifactRejectionSignal{
							Ref: rev.Ref, Reason: reason, Attempts: rev.Attempts,
						},
					})
					if cerr := complete(call.ID, toolResultBlock(call.ID,
						fmt.Sprintf("artifact validation failed after %d attempts: %s. Do not revise it again; explain the failure to the user.", rev.Attempts, reason))); cerr != nil {
						return cerr
					}
				} else {
					if cerr := complete(call.ID, toolResultBlock(call.ID,
						fmt.Sprintf("artifact validation failed (attempt %d of %d): %s. Revise the source and try again.", rev.Attempts, artifacts.MaxReviseAttempts, reason))); cerr != nil {
						return cerr
					}
				}
				continue
			}
			emit(domain.AgentSignal{Kind: domain.AgentToolFailed, Tool: activity})
			if cerr := complete(call.ID, toolResultBlock(call.ID, "error: "+err.Error())); cerr != nil {
				return cerr
			}
			continue
		}
		activity.Output, activity.Summary = out.Output, out.Summary
		activity.ArtifactID, activity.ArtifactRef, activity.Truncated = out.ArtifactID, out.ArtifactRef, out.Truncated
		if out.Truncated {
			emit(domain.AgentSignal{Kind: domain.AgentToolArtifact, Tool: activity})
		} else {
			emit(domain.AgentSignal{Kind: domain.AgentToolExecuted, Tool: activity})
		}
		if effective.Name == "query_table" {
			l.recordQueryProvenance(effective.Input, out.Output)
		}
		if effective.Name == "websearch" {
			l.recordSearchURLs(out.Output)
		}
		if effective.Name == "render_ui" {
			l.emitUIBlock(out.Output, emit)
		}
		content := out.Output
		if out.Truncated {
			content += " " + out.ArtifactRef
		}
		if err := complete(call.ID, toolResultBlock(call.ID, content)); err != nil {
			return err
		}
	}
	l.working = append(l.working,
		domain.Message{
			ID: l.newID(), ConversationID: l.req.ConversationID, Role: domain.RoleAssistant,
			Content: rawParts(assistantBlocks), CreatedAt: time.Now(),
		},
		domain.Message{
			ID: l.newID(), ConversationID: l.req.ConversationID, Role: domain.RoleUser,
			Content: rawParts(resultBlocks), CreatedAt: time.Now(),
		},
	)
	// Every call is done and checkpointed; this signal is the atomic commit
	// point — the caller persists assistant+results+usage in one transaction.
	emit(domain.AgentSignal{
		Kind: domain.AgentToolPair,
		Tool: domain.ToolActivity{
			AssistantBlocks: assistantBlocks, ResultBlocks: resultBlocks, Executed: true,
			Usage: toDomainUsage(l.turnUsageOf()),
		},
	})
	l.inFlight = nil
	// Clearing the checkpoint may fail; the pair commit is deterministic-id
	// idempotent (finding 2), so a replayed emit after restart is a no-op.
	return l.saveCheckpoint(ctx)
}

// turnUsageOf returns the in-flight turn's usage before it is cleared.
func (l *loopAgent) turnUsageOf() *model.Usage {
	if l.inFlight == nil {
		return nil
	}
	return l.inFlight.Usage
}

func (l *loopAgent) recordSearchURLs(output string) {
	var parsed struct {
		Results []struct {
			URL string `json:"url"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		return
	}
	if l.searchURLs == nil {
		l.searchURLs = make(map[string]bool, len(parsed.Results))
	}
	for _, item := range parsed.Results {
		if u := strings.TrimSpace(item.URL); u != "" {
			l.searchURLs[u] = true
		}
	}
}

func (l *loopAgent) recordQueryProvenance(input json.RawMessage, output string) {
	var in struct {
		Path string `json:"path"`
		SQL  string `json:"sql"`
	}
	_ = json.Unmarshal(input, &in)

	var res struct {
		Path   string `json:"path"`
		Schema *struct {
			Table string `json:"table"`
		} `json:"schema"`
		Schemas []struct {
			Table string `json:"table"`
		} `json:"schemas"`
		SQL   string            `json:"sql"`
		Total int               `json:"total"`
		Rows  []json.RawMessage `json:"rows"`
	}
	parsedOutput := json.Unmarshal([]byte(output), &res) == nil

	if l.provenance == nil {
		l.provenance = &genui.Provenance{}
	}
	sourcePath := strings.TrimSpace(res.Path)
	if sourcePath == "" {
		sourcePath = strings.TrimSpace(in.Path)
	}
	sqlText := strings.TrimSpace(res.SQL)
	if sqlText == "" {
		sqlText = strings.TrimSpace(in.SQL)
	}
	if sourcePath != "" {
		l.provenance.Source = filepath.Base(sourcePath)
		if res.Schema != nil && res.Schema.Table != "" {
			l.provenance.Sheet = res.Schema.Table
		} else if len(res.Schemas) > 0 && res.Schemas[0].Table != "" {
			l.provenance.Sheet = res.Schemas[0].Table
		} else if sqlText == "" {
			l.provenance.Sheet = ""
		}
		if sqlText == "" {
			l.provenance.SQL = ""
			l.provenance.RowCount = nil
		}
	}
	if sqlText != "" {
		l.provenance.SQL = sqlText
		if parsedOutput {
			count := res.Total
			if count == 0 {
				count = len(res.Rows)
			}
			l.provenance.RowCount = &count
		} else {
			l.provenance.RowCount = nil
		}
	}
}

func specHasDataComponent(raw json.RawMessage) bool {
	var spec genui.Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return false
	}
	for _, component := range spec.Components {
		switch component.Type {
		case "chart", "table", "kpi":
			return true
		}
	}
	return false
}

// emitUIBlock turns the small render_ui acknowledgement into a signal carrying
// the host-side spec. The spec never travelled back through the model request.
func (l *loopAgent) emitUIBlock(output string, emit func(domain.AgentSignal)) {
	var ack struct {
		Kind    string `json:"kind"`
		BlockID string `json:"blockId"`
		Reason  string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(output), &ack); err != nil {
		return
	}
	block := &domain.UIBlockSignal{BlockID: ack.BlockID, Reason: ack.Reason}
	if ack.Kind == "ui_block" {
		if l.engine.cfg.GenUI == nil {
			block.Reason = "UI block store is not configured"
		} else if spec, ok := l.engine.cfg.GenUI.Get(ack.BlockID); ok {
			if l.provenance != nil && specHasDataComponent(spec) {
				spec = genui.WithProvenance(spec, *l.provenance)
				l.provenance = nil
			}
			spec = genui.EnforceQuoteCheckSources(spec, l.searchURLs)
			block.Spec = spec
		} else {
			block.Reason = "UI block spec expired"
		}
	}
	emit(domain.AgentSignal{Kind: domain.AgentUIBlock, UI: block})
}

func (l *loopAgent) newID() string {
	if l.engine.cfg.NewID != nil {
		return l.engine.cfg.NewID()
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// agentWorkDir scopes external agent execution to the project directory root:
// the first ScopeRoot that is an existing directory. It returns "" when no
// project is attached or the Mode workspace is none/attached (which clear the
// project root), so the adapter falls back to an isolated scratch directory
// instead of the process working directory or a file path.
func agentWorkDir(roots []string) string {
	for _, r := range roots {
		if dir := strings.TrimSpace(r); dir != "" {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				return dir
			}
		}
	}
	return ""
}

func rawParts(blocks []json.RawMessage) []domain.ContentPart {
	parts := make([]domain.ContentPart, 0, len(blocks))
	for _, raw := range blocks {
		var probe struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &probe)
		parts = append(parts, domain.ContentPart{Type: probe.Type, Raw: append(json.RawMessage(nil), raw...)})
	}
	return parts
}

func toolUseBlock(call model.ToolCall, raw json.RawMessage) json.RawMessage {
	if len(raw) > 0 {
		return raw
	}
	encoded, _ := model.MarshalDeterministic(struct {
		Type  string          `json:"type"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}{Type: "tool_use", ID: call.ID, Name: call.Name, Input: call.Input})
	return encoded
}

func toolResultBlock(callID, content string) json.RawMessage {
	encoded, _ := model.MarshalDeterministic(struct {
		Type      string `json:"type"`
		ToolUseID string `json:"tool_use_id"`
		Content   string `json:"content"`
	}{Type: "tool_result", ToolUseID: callID, Content: content})
	return encoded
}

func addUsage(total **model.Usage, u *model.Usage) {
	if u == nil {
		return
	}
	if *total == nil {
		copied := *u
		*total = &copied
		return
	}
	t := *total
	t.InputTokens += u.InputTokens
	t.OutputTokens += u.OutputTokens
	t.CacheReadTokens += u.CacheReadTokens
	t.CacheWriteTokens += u.CacheWriteTokens
	t.UncachedTokens += u.UncachedTokens
	t.Estimated = t.Estimated || u.Estimated
}
