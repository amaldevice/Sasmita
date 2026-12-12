package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

var errCheckpointSet = errors.New("checkpoint store unavailable")

type failingCheckpointStore struct{}

func (failingCheckpointStore) Get(_ context.Context, _ string) ([]byte, bool, error) {
	return nil, false, nil
}
func (failingCheckpointStore) Set(_ context.Context, _ string, _ []byte) error {
	return errCheckpointSet
}

type oneToolProvider struct{ calls int }

func (*oneToolProvider) Name() string { return "one-tool" }
func (p *oneToolProvider) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	if p.calls == 1 {
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "c1", Name: "probe231", Input: json.RawMessage(`{"n":1}`),
		}})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "done"})
	return nil
}

// Finding 1: when persisting the in-flight (executing) checkpoint fails, the
// tool must NOT execute and the run must fail with the checkpoint error —
// never silently replay a pending call after restart (double execution).
func TestCheckpointSaveFailurePreventsToolExecution(t *testing.T) {
	tool := &countingTool231{}
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	registry.Register(tool)
	eng := New(Config{
		Provider: &oneToolProvider{}, Tools: registry, States: failingCheckpointStore{},
		NewID: func() string { return "id-1" },
	})
	_, err := eng.Run(context.Background(), Request{
		ConversationID: "conv-1", RunID: "run-1", CheckpointID: "run-1", ModelRef: "fake",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("go")}},
	}, func(domain.AgentSignal) {})
	if err == nil {
		t.Fatal("run error = nil, want checkpoint persistence failure to surface")
	}
	if !strings.Contains(err.Error(), "checkpoint") {
		t.Fatalf("run error = %v, want it to name the checkpoint failure", err)
	}
	if tool.execs != 0 {
		t.Fatalf("tool executions = %d, want 0 (no execution without a persisted executing state)", tool.execs)
	}
}
