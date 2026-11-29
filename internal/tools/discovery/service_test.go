package discovery

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/tools"
)

func newTableDiscovery(t *testing.T) *Service {
	t.Helper()
	registry := tools.New(tools.Config{OutputCap: 8192})
	tools.RegisterQueryTable(registry, tools.NewTableStore())
	return New(registry, DispatcherConfig{})
}

// The frozen tool list keeps its v1 bytes: query_table is reachable only
// through discovery, and only inside Analis Data.
func TestQueryTableIsDiscoverableOnlyInAnalisData(t *testing.T) {
	svc := newTableDiscovery(t)
	for _, def := range svc.Definitions("conv-1") {
		if def.Name == "query_table" {
			t.Fatal("query_table entered the frozen provider tool list")
		}
	}
	chat, err := svc.Find("query table", modes.ModeChat)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(chat, "query_table") {
		t.Fatalf("find_tools exposed query_table outside Analis Data: %s", chat)
	}
	analysed, err := svc.Find("query table", modes.ModeAnalisData)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(analysed, "query_table") {
		t.Fatalf("find_tools hid query_table in Analis Data: %s", analysed)
	}
}

// call_tool resolves the real tool before policy; a Mode that does not own it
// gets the same plain "not enabled" refusal as any unknown tool.
func TestCallToolRefusesQueryTableOutsideAnalisData(t *testing.T) {
	svc := newTableDiscovery(t)
	envelope := model.ToolCall{
		ID: "c1", Name: "call_tool",
		Input: json.RawMessage(`{"name":"query_table","args":{}}`),
	}
	ctx := tools.WithScope(context.Background(), tools.Scope{Mode: modes.ModeChat})
	if _, err := svc.Resolve(ctx, envelope); err == nil || !strings.Contains(err.Error(), "not enabled") {
		t.Fatalf("chat Mode resolve error = %v, want not enabled", err)
	}
	ctx = tools.WithScope(context.Background(), tools.Scope{Mode: modes.ModeAnalisData})
	got, err := svc.Resolve(ctx, envelope)
	if err != nil || got.Name != "query_table" {
		t.Fatalf("analis-data resolve = %+v, %v", got, err)
	}
}
