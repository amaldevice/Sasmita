package policy_test

import (
	"testing"

	"github.com/amaldevice/sasmita/internal/policy"
)

// search_project_docs is read-only but project-bound: an empty query, a
// missing project, or no project folder in scope denies; a scoped query in a
// project allows without approval.
func TestProjectDocsSearchIsProjectScoped(t *testing.T) {
	engine := policy.New()
	root := "/work/project"
	cases := []struct {
		name string
		req  policy.Request
		want policy.Outcome
	}{
		{
			name: "scoped query allows",
			req:  policy.Request{ToolID: "search_project_docs", Arguments: []byte(`{"query":"kantor"}`), Mode: policy.ModeChat, Scope: policy.Scope{ProjectID: "p1", Roots: []string{root}}},
			want: policy.Allow,
		},
		{
			name: "empty query denies",
			req:  policy.Request{ToolID: "search_project_docs", Arguments: []byte(`{"query":"  "}`), Mode: policy.ModeChat, Scope: policy.Scope{ProjectID: "p1", Roots: []string{root}}},
			want: policy.Deny,
		},
		{
			name: "missing project denies",
			req:  policy.Request{ToolID: "search_project_docs", Arguments: []byte(`{"query":"kantor"}`), Mode: policy.ModeChat, Scope: policy.Scope{Roots: []string{root}}},
			want: policy.Deny,
		},
		{
			name: "no roots in scope denies",
			req:  policy.Request{ToolID: "search_project_docs", Arguments: []byte(`{"query":"kantor"}`), Mode: policy.ModeChat, Scope: policy.Scope{ProjectID: "p1"}},
			want: policy.Deny,
		},
	}
	for _, tc := range cases {
		if got := engine.Evaluate(tc.req, false).Outcome; got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
