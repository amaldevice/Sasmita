package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/genui"
)

func TestEmitUIBlockEnforcesQuoteCheckSourcesWithoutAndWithWebSearch(t *testing.T) {
	store := genui.NewStore()
	rawSpec := json.RawMessage(`{
		"schemaVersion": "sasmita.ui/v1",
		"blockId": "b-qc",
		"kind": "static",
		"components": [{
			"id": "qc",
			"type": "quote_check",
			"label": "Audit kutipan",
			"values": [
				{"claim": "Local doc claim", "status": "verified", "source": "Laporan.pdf", "location": "Hal. 4"},
				{"claim": "Returned web claim", "status": "verified", "source": "Regulasi", "url": "https://allowed.example/doc"},
				{"claim": "Fabricated web claim", "status": "verified", "source": "Guesser", "url": "https://fabricated.example/other"}
			]
		}]
	}`)
	store.Put("b-qc", rawSpec)
	eng := &engine{cfg: Config{GenUI: store}}

	ack := `{"kind":"ui_block","blockId":"b-qc"}`

	// Even when websearch never ran, unreturned external URLs must be downgraded to needs_check,
	// while local document quotes without a URL stay verified.
	noSearchLoop := &loopAgent{engine: eng}
	var noSearchSig domain.AgentSignal
	noSearchLoop.emitUIBlock(ack, func(sig domain.AgentSignal) { noSearchSig = sig })

	statusesNoSearch := quoteCheckStatuses(t, noSearchSig.UI.Spec)
	if statusesNoSearch[0] != "verified" || statusesNoSearch[1] != "needs_check" || statusesNoSearch[2] != "needs_check" {
		t.Fatalf("without websearch statuses = %v, want [verified needs_check needs_check]", statusesNoSearch)
	}

	// After websearch returns https://allowed.example/doc, only that URL keeps verified status.
	searchLoop := &loopAgent{engine: eng}
	searchLoop.recordSearchURLs(`{"results":[{"url":"https://allowed.example/doc"}]}`)
	var withSearchSig domain.AgentSignal
	searchLoop.emitUIBlock(ack, func(sig domain.AgentSignal) { withSearchSig = sig })

	statusesWithSearch := quoteCheckStatuses(t, withSearchSig.UI.Spec)
	if statusesWithSearch[0] != "verified" || statusesWithSearch[1] != "verified" || statusesWithSearch[2] != "needs_check" {
		t.Fatalf("with websearch statuses = %v, want [verified verified needs_check]", statusesWithSearch)
	}
}

func TestApprovalCheckpointPreservesSearchURLs(t *testing.T) {
	states := memoryStore{}
	store := genui.NewStore()
	store.Put("b-qc", json.RawMessage(`{
		"schemaVersion": "sasmita.ui/v1",
		"blockId": "b-qc",
		"kind": "static",
		"components": [{
			"id": "qc",
			"type": "quote_check",
			"values": [
				{"claim": "Returned web claim", "status": "verified", "source": "Regulasi", "url": "https://allowed.example/doc"}
			]
		}]
	}`))
	eng := &engine{cfg: Config{States: states, GenUI: store}}

	paused := &loopAgent{engine: eng, req: Request{RunID: "run-qc"}}
	paused.recordSearchURLs(`{"results":[{"url":"https://allowed.example/doc"}]}`)
	if err := paused.saveCheckpoint(context.Background()); err != nil {
		t.Fatalf("saveCheckpoint: %v", err)
	}

	resumed := &loopAgent{engine: eng, req: Request{RunID: "run-qc", CheckpointID: "run-qc"}}
	resumed.restoreCheckpoint(context.Background())

	var sig domain.AgentSignal
	resumed.emitUIBlock(`{"kind":"ui_block","blockId":"b-qc"}`, func(s domain.AgentSignal) { sig = s })
	statuses := quoteCheckStatuses(t, sig.UI.Spec)
	if len(statuses) != 1 || statuses[0] != "verified" {
		t.Fatalf("resumed statuses = %v, want [verified]", statuses)
	}
}

func quoteCheckStatuses(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var parsed struct {
		Components []struct {
			Type   string `json:"type"`
			Values []struct {
				Status string `json:"status"`
			} `json:"values"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal spec: %v", err)
	}
	for _, c := range parsed.Components {
		if c.Type == "quote_check" {
			out := make([]string, len(c.Values))
			for i, v := range c.Values {
				out[i] = v.Status
			}
			return out
		}
	}
	t.Fatalf("quote_check component missing in %s", string(raw))
	return nil
}
