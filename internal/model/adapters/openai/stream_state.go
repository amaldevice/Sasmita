package openai

import (
	"encoding/json"
	"sort"

	"github.com/amaldevice/sasmita/internal/model"
)

// usageStage is the usage half of one SSE accumulator. Some providers send a
// trailing usage chunk more than once; only the first is emitted.
type usageStage uint8

const (
	usageAwaiting usageStage = iota
	usageObserved
	usageEmitted
)

var usageTransitions = map[usageStage]map[usageStage]bool{
	usageAwaiting: {usageObserved: true},
	usageObserved: {usageEmitted: true},
	usageEmitted:  {},
}

func (s usageStage) canTransitionTo(to usageStage) bool { return usageTransitions[s][to] }

type usageAccumulator struct {
	stage usageStage
	usage model.Usage
}

func (u *usageAccumulator) observe(usage model.Usage) {
	if !u.stage.canTransitionTo(usageObserved) {
		return
	}
	u.usage = usage
	u.stage = usageObserved
}

func (u *usageAccumulator) emit(emit func(model.StreamEvent)) {
	if !u.stage.canTransitionTo(usageEmitted) {
		return
	}
	finalized := model.FinalizeUsage(u.usage)
	emit(model.StreamEvent{Kind: model.EventUsage, Usage: &finalized})
	u.stage = usageEmitted
}

// toolStage guards one accumulated tool call: fragments are accepted while the
// call is building and the canonical tool-use block is emitted exactly once.
type toolStage uint8

const (
	toolBuilding toolStage = iota
	toolEmitted
)

var toolTransitions = map[toolStage]map[toolStage]bool{
	toolBuilding: {toolEmitted: true},
	toolEmitted:  {},
}

func (s toolStage) canTransitionTo(to toolStage) bool { return toolTransitions[s][to] }

type toolAccumulator struct {
	stage               toolStage
	id, name, arguments string
}

// streamAccumulator holds the state required to turn OpenAI-compatible SSE
// chunks into canonical tool calls, raw blocks and one usage event.
type streamAccumulator struct {
	usage usageAccumulator
	tools map[int]*toolAccumulator
	order []int
}

func newStreamAccumulator() *streamAccumulator {
	return &streamAccumulator{tools: make(map[int]*toolAccumulator)}
}

func (a *streamAccumulator) addFragment(index int, id, name, arguments string) {
	tool := a.tools[index]
	if tool == nil {
		tool = &toolAccumulator{}
		a.tools[index] = tool
		a.order = append(a.order, index)
	}
	if tool.stage != toolBuilding {
		return
	}
	if id != "" {
		tool.id = id
	}
	if name != "" {
		tool.name = name
	}
	tool.arguments += arguments
}

// finish emits tool calls and their raw blocks in index order, regardless of
// the order in which the provider interleaved their fragments.
func (a *streamAccumulator) finish(emit func(model.StreamEvent)) error {
	sort.Ints(a.order)
	blocks := make([]json.RawMessage, 0, len(a.order))
	for _, index := range a.order {
		tool := a.tools[index]
		if !tool.stage.canTransitionTo(toolEmitted) {
			continue
		}
		tool.stage = toolEmitted
		arguments := canonicalRaw(json.RawMessage(tool.arguments))
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: tool.id, Name: tool.name, Input: arguments,
		}})
		block, err := model.MarshalDeterministic(struct {
			Type  string          `json:"type"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}{Type: "tool_use", ID: tool.id, Name: tool.name, Input: arguments})
		if err != nil {
			return err
		}
		blocks = append(blocks, block)
	}
	if len(blocks) > 0 {
		emit(model.StreamEvent{Kind: model.EventContentBlocks, ContentBlocks: blocks})
	}
	return nil
}
