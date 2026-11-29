package policy_test

import (
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/policy"
)

// A user Mode carries an explicit set of built-in and MCP tool IDs. Policy is
// the call-time gate: the set is authoritative even when the default matrix
// would allow the tool (TAD §15.2, ticket #83).
func TestActiveModeToolsetGatesBuiltInAndMCPTools(t *testing.T) {
	engine := policy.New()
	root := "/work/project"
	base := policy.Request{
		Mode:           policy.Mode("my-mode"),
		Scope:          policy.Scope{Roots: []string{root}},
		AllowedToolIDs: []string{"calculator", "mcp_git_status"},
		EnforceToolset: true,
		Arguments:      []byte(`{}`),
	}

	cases := []struct {
		name string
		tool string
		want policy.Outcome
	}{
		{name: "built-in tool in set", tool: "calculator", want: policy.Allow},
		{name: "built-in tool outside set", tool: "render_ui", want: policy.Deny},
		{name: "MCP tool in set", tool: "mcp_git_status", want: policy.Allow},
		{name: "MCP tool outside set", tool: "mcp_send_email", want: policy.Deny},
		{name: "discovery plumbing is not a capability", tool: "find_tools", want: policy.Allow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := base
			req.ToolID = tc.tool
			if strings.HasPrefix(tc.tool, "mcp_") {
				req.Source = "mcp"
				req.PermissionProfile = "read_only"
				req.Egress = "local"
				req.Risk = "read_only"
			}
			got := engine.Evaluate(req, false)
			if got.Outcome != tc.want {
				t.Fatalf("Evaluate(%s) = %s (%s), want %s", tc.tool, got.Outcome, got.Reason, tc.want)
			}
			if tc.want == policy.Deny && !strings.Contains(got.Reason, "Mode") {
				t.Fatalf("denial needs a plain-language reason naming the Mode, got %q", got.Reason)
			}
		})
	}
}

// An empty explicit set is a real, restrictive set for a user Mode; leaving
// EnforceToolset off keeps the built-in catalog's byte-stable behaviour.
func TestEmptyExplicitToolsetDeniesEveryCall(t *testing.T) {
	engine := policy.New()
	decision := engine.Evaluate(policy.Request{
		ToolID: "calculator", Arguments: []byte(`{}`), Mode: policy.Mode("empty-mode"),
		AllowedToolIDs: []string{}, EnforceToolset: true,
	}, false)
	if decision.Outcome != policy.Deny {
		t.Fatalf("empty toolset allowed a tool: %+v", decision)
	}

	builtin := engine.Evaluate(policy.Request{
		ToolID: "calculator", Arguments: []byte(`{}`), Mode: policy.ModeChat,
	}, false)
	if builtin.Outcome != policy.Allow {
		t.Fatalf("built-in Mode behaviour changed: %+v", builtin)
	}
}
