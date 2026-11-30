package policy

import (
	"encoding/json"
	"testing"
)

func TestWebSearchPolicyRequiresApprovalUnlessGranted(t *testing.T) {
	engine := New()
	args := json.RawMessage(`{"query":"latest AI rules"}`)
	decision := engine.Evaluate(Request{ToolID: "websearch", Arguments: args}, false)
	if decision.Outcome != Approval {
		t.Fatalf("outcome = %q, want approval", decision.Outcome)
	}
	if decision.Resource != "latest AI rules" {
		t.Fatalf("resource = %q, want the exact query", decision.Resource)
	}
	granted := engine.Evaluate(Request{ToolID: "websearch", Arguments: args}, true)
	if granted.Outcome != Allow {
		t.Fatalf("granted outcome = %q, want allow", granted.Outcome)
	}
}
