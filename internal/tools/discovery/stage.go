package discovery

// Stage is the lifecycle of one tool inside one conversation (ADR-0003). A
// tool starts in the frozen index, is discovered when used through call_tool,
// and is promoted into the native list only at compaction.
type Stage string

const (
	StageIndexed    Stage = "index"
	StageDiscovered Stage = "discovered"
	StagePromoted   Stage = "promoted"
)

// legalDiscoveryTransitions is the full stage graph. Promotion is only ever
// reachable from discovered; a promoted tool stays native and a limited-support
// run cannot move any tool out of the index.
var legalDiscoveryTransitions = map[Stage]map[Stage]bool{
	StageIndexed:    {StageDiscovered: true},
	StageDiscovered: {StagePromoted: true},
	StagePromoted:   {},
}

// CanTransitionTo reports whether to is an allowed successor of s.
func (s Stage) CanTransitionTo(to Stage) bool {
	return legalDiscoveryTransitions[s][to]
}
