package policy_test

import (
	"testing"

	"github.com/amaldevice/sasmita/internal/policy"
)

// Skill tools are bounded reads: explicit names allow, missing arguments deny
// fail-closed. allowed-tools from a pack never reaches this matrix.
func TestSkillToolsAreBoundedReads(t *testing.T) {
	engine := policy.New()
	cases := []struct {
		name string
		req  policy.Request
		want policy.Outcome
	}{
		{
			name: "activate known skill",
			req:  policy.Request{ToolID: "activate_skill", Arguments: []byte(`{"name":"helper"}`), Mode: policy.ModeChat},
			want: policy.Allow,
		},
		{
			name: "activate without a name denies",
			req:  policy.Request{ToolID: "activate_skill", Arguments: []byte(`{"name":"  "}`), Mode: policy.ModeChat},
			want: policy.Deny,
		},
		{
			name: "read skill resource",
			req:  policy.Request{ToolID: "read_skill_resource", Arguments: []byte(`{"skill":"helper","path":"references/guide.md"}`), Mode: policy.ModeChat},
			want: policy.Allow,
		},
		{
			name: "read skill resource without path denies",
			req:  policy.Request{ToolID: "read_skill_resource", Arguments: []byte(`{"skill":"helper","path":""}`), Mode: policy.ModeChat},
			want: policy.Deny,
		},
		{
			name: "read skill resource without skill denies",
			req:  policy.Request{ToolID: "read_skill_resource", Arguments: []byte(`{"skill":"","path":"references/guide.md"}`), Mode: policy.ModeChat},
			want: policy.Deny,
		},
	}
	for _, tc := range cases {
		if got := engine.Evaluate(tc.req, false); got.Outcome != tc.want {
			t.Errorf("%s: got %s, want %s (%s)", tc.name, got.Outcome, tc.want, got.Reason)
		}
	}
}
