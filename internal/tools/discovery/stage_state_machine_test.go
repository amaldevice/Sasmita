package discovery

import "testing"

// A tool starts in the frozen index, becomes discovered when used through
// call_tool and reaches promoted only at compaction (ADR-0003). All other
// edges are illegal and must be refused by the guard.
func TestDiscoveryStageProgressionIsGuarded(t *testing.T) {
	for _, tc := range []struct {
		from, to Stage
		want     bool
	}{
		{StageIndexed, StageDiscovered, true},
		{StageDiscovered, StagePromoted, true},
		{StageIndexed, StagePromoted, false},
		{StageDiscovered, StageDiscovered, false},
		{StagePromoted, StageDiscovered, false},
		{StagePromoted, StageIndexed, false},
	} {
		if got := tc.from.CanTransitionTo(tc.to); got != tc.want {
			t.Errorf("%s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}

	svc := newTableDiscovery(t)
	const conv, tool = "conv-1", "query_table"
	if got := svc.StageOf(conv, tool); got != StageIndexed {
		t.Fatalf("initial stage = %s, want %s", got, StageIndexed)
	}
	if !svc.Discover(conv, tool, false) {
		t.Fatal("index -> discovered was refused")
	}
	if got := svc.StageOf(conv, tool); got != StageDiscovered {
		t.Fatalf("stage after discovery = %s, want %s", got, StageDiscovered)
	}
	if svc.Discover(conv, tool, false) {
		t.Fatal("a second discovery was accepted; discovered -> discovered is illegal")
	}
	if got := svc.Promote(conv); len(got) != 1 || got[0] != tool {
		t.Fatalf("promoted tools = %v, want [%s]", got, tool)
	}
	if got := svc.StageOf(conv, tool); got != StagePromoted {
		t.Fatalf("stage after compaction = %s, want %s", got, StagePromoted)
	}
	if svc.Discover(conv, tool, false) {
		t.Fatal("a promoted tool was discovered again")
	}
	if got := svc.Promote(conv); len(got) != 0 {
		t.Fatalf("promoting twice returned %v, want empty", got)
	}
	var native bool
	for _, def := range svc.Definitions(conv) {
		if def.Name == tool {
			native = true
		}
	}
	if !native {
		t.Fatal("promoted tool is missing from the native definition list")
	}
}

func TestDiscoveryStagesArePerConversation(t *testing.T) {
	svc := newTableDiscovery(t)
	const tool = "query_table"
	svc.Discover("conv-a", tool, false)

	if got := svc.StageOf("conv-b", tool); got != StageIndexed {
		t.Fatalf("conv-b stage = %s, want %s", got, StageIndexed)
	}
	for _, def := range svc.Definitions("conv-b") {
		if def.Name == tool {
			t.Fatal("conv-a discovery leaked into conv-b's native list")
		}
	}
	if got := svc.Promote("conv-a"); len(got) != 1 || got[0] != tool {
		t.Fatalf("conv-a promotion = %v", got)
	}
	if got := svc.Promote("conv-b"); len(got) != 0 {
		t.Fatalf("conv-b promotion = %v, want empty", got)
	}
	for _, def := range svc.Definitions("conv-b") {
		if def.Name == tool {
			t.Fatal("conv-a promotion leaked into conv-b's native list")
		}
	}
	svc.Discover("conv-b", tool, false)
	if got := svc.StageOf("conv-b", tool); got != StageDiscovered {
		t.Fatalf("conv-b stage = %s, want %s", got, StageDiscovered)
	}
}

// The LimitedSupport S3 fallback has no meta-tools, so no tool may leave the
// index for such a run even if a stale call_tool arrives in history.
func TestLimitedSupportFallbackKeepsToolIndexed(t *testing.T) {
	svc := newTableDiscovery(t)
	const conv, tool = "conv-1", "query_table"
	if svc.Discover(conv, tool, true) {
		t.Fatal("limited-support run advanced a tool to discovered")
	}
	if got := svc.StageOf(conv, tool); got != StageIndexed {
		t.Fatalf("stage = %s, want %s", got, StageIndexed)
	}
	if got := svc.Promote(conv); len(got) != 0 {
		t.Fatalf("limited-support promotion = %v, want empty", got)
	}
	for _, def := range svc.Definitions(conv) {
		if def.Name == tool {
			t.Fatal("a limited-support run promoted a tool")
		}
	}
	// A later normal run on the same conversation may still discover it.
	if !svc.Discover(conv, tool, false) {
		t.Fatal("normal run could not discover after the fallback")
	}
	if got := svc.StageOf(conv, tool); got != StageDiscovered {
		t.Fatalf("stage = %s, want %s", got, StageDiscovered)
	}
}
