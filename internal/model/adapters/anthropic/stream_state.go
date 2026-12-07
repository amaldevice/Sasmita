package anthropic

import (
	"encoding/json"
	"sort"

	"github.com/amaldevice/sasmita/internal/model"
)

// usageStage is the usage half of one SSE accumulator. Usage is finalized and
// emitted once, even when a provider repeats the terminal usage event.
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

func (u *usageAccumulator) patch(change func(*model.Usage)) {
	if u.stage == usageEmitted {
		return
	}
	change(&u.usage)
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

// blockStage guards one content block: deltas and tool-use emission are only
// accepted while the block is building, and a stop is applied once.
type blockStage uint8

const (
	blockBuilding blockStage = iota
	blockStopped
)

var blockTransitions = map[blockStage]map[blockStage]bool{
	blockBuilding: {blockStopped: true},
	blockStopped:  {},
}

func (s blockStage) canTransitionTo(to blockStage) bool { return blockTransitions[s][to] }

type streamBlock struct {
	stage                          blockStage
	typ, text, thinking, signature string
	id, name, input                string
}

type streamDelta struct {
	Type, Text, Thinking, Signature, PartialJSON string
}

// streamAccumulator holds every piece of state needed to turn an SSE stream
// into canonical events: usage, per-index blocks, pending tools and the raw
// block array supplied by the provider (if any).
type streamAccumulator struct {
	usage     usageAccumulator
	blocks    map[int]*streamBlock
	tools     map[int]*model.ToolCall
	rawBlocks []json.RawMessage
}

func newStreamAccumulator() *streamAccumulator {
	return &streamAccumulator{
		blocks: make(map[int]*streamBlock),
		tools:  make(map[int]*model.ToolCall),
	}
}

func (a *streamAccumulator) block(index int) *streamBlock {
	block := a.blocks[index]
	if block == nil {
		block = &streamBlock{}
		a.blocks[index] = block
	}
	return block
}

func (a *streamAccumulator) startBlock(index int, typ, id, name string) {
	a.blocks[index] = &streamBlock{stage: blockBuilding, typ: typ, id: id, name: name}
	if typ == "tool_use" {
		a.tools[index] = &model.ToolCall{ID: id, Name: name}
	}
}

func (a *streamAccumulator) applyDelta(index int, delta streamDelta, emit func(model.StreamEvent)) {
	block := a.block(index)
	if block.stage == blockStopped {
		return
	}
	switch delta.Type {
	case "text_delta":
		block.text += delta.Text
		if delta.Text != "" {
			emit(model.StreamEvent{Kind: model.EventTextDelta, Text: delta.Text})
		}
	case "thinking_delta":
		block.thinking += delta.Thinking
		// The assembled block keeps the raw thinking text and signature for
		// replay; the same chunk also drives the live Reasoning Trace.
		if delta.Thinking != "" {
			emit(model.StreamEvent{Kind: model.EventReasoningDelta, Text: delta.Thinking})
		}
	case "signature_delta":
		block.signature += delta.Signature
	case "input_json_delta":
		if delta.PartialJSON == "" {
			return
		}
		block.input += delta.PartialJSON
		if tool := a.tools[index]; tool != nil {
			tool.Input = append(tool.Input, delta.PartialJSON...)
		}
	}
}

func (a *streamAccumulator) stopBlock(index int, emit func(model.StreamEvent)) {
	block := a.blocks[index]
	if block == nil || !block.stage.canTransitionTo(blockStopped) {
		return
	}
	block.stage = blockStopped
	tool := a.tools[index]
	if tool == nil {
		return
	}
	if len(tool.Input) == 0 {
		tool.Input = json.RawMessage(`{}`)
	}
	emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: tool})
	delete(a.tools, index)
}

// assemble rebuilds streamed blocks only when the provider did not supply the
// raw array. Key order is fixed so tool_use serialization stays deterministic.
func (a *streamAccumulator) assemble() []json.RawMessage {
	if len(a.rawBlocks) > 0 || len(a.blocks) == 0 {
		return a.rawBlocks
	}
	indices := make([]int, 0, len(a.blocks))
	for index := range a.blocks {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		block := a.blocks[index]
		var raw []byte
		switch block.typ {
		case "thinking":
			raw, _ = model.MarshalDeterministic(struct {
				Type      string `json:"type"`
				Thinking  string `json:"thinking"`
				Signature string `json:"signature"`
			}{Type: "thinking", Thinking: block.thinking, Signature: block.signature})
		case "tool_use":
			input := json.RawMessage(block.input)
			if len(input) == 0 {
				input = json.RawMessage(`{}`)
			}
			raw, _ = model.MarshalDeterministic(struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			}{Type: "tool_use", ID: block.id, Name: block.name, Input: input})
		default:
			raw, _ = model.MarshalDeterministic(struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{Type: "text", Text: block.text})
		}
		a.rawBlocks = append(a.rawBlocks, raw)
	}
	return a.rawBlocks
}
