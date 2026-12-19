package backup

import (
	"errors"
	"fmt"
	"sync"
)

// HandleState is the lifecycle of the live database handle. A restore
// validates its archive while the handle is still open, closes it before the
// file swap and reopens it only once every path has been replaced.
type HandleState string

const (
	HandleClosed    HandleState = "closed"
	HandleOpen      HandleState = "open"
	HandleRestoring HandleState = "restoring"
	HandleSwapping  HandleState = "swapping"
)

var (
	// ErrIllegalHandleTransition names an attempted edge outside the table.
	ErrIllegalHandleTransition = errors.New("illegal database handle transition")
	// ErrHandleNotOpen means a snapshot was attempted while a restore owns
	// the live files.
	ErrHandleNotOpen = errors.New("database handle is not open")

	legalHandleTransitions = map[HandleState]map[HandleState]bool{
		HandleClosed:    {HandleOpen: true, HandleSwapping: true},
		HandleOpen:      {HandleClosed: true, HandleRestoring: true},
		HandleRestoring: {HandleOpen: true, HandleClosed: true},
		HandleSwapping:  {HandleOpen: true, HandleClosed: true},
	}
)

// CanTransitionTo reports whether to is an allowed successor of s.
func (s HandleState) CanTransitionTo(to HandleState) bool {
	return legalHandleTransitions[s][to]
}

type handleState struct {
	mu        sync.Mutex
	state     HandleState
	snapshots int
}

func newHandleState() *handleState { return &handleState{state: HandleClosed} }

func (h *handleState) current() HandleState {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

func (h *handleState) transition(to HandleState) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.state.CanTransitionTo(to) {
		return fmt.Errorf("%w: %s -> %s", ErrIllegalHandleTransition, h.state, to)
	}
	h.state = to
	return nil
}

// beginSnapshot reserves the handle against concurrent Restore calls.
// Existing callers may pass an externally opened *sql.DB while HandleClosed,
// so only HandleRestoring and HandleSwapping are rejected here.
func (h *handleState) beginSnapshot() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state == HandleRestoring || h.state == HandleSwapping {
		return fmt.Errorf("%w: snapshot during %s", ErrHandleNotOpen, h.state)
	}
	h.snapshots++
	return nil
}

func (h *handleState) endSnapshot() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.snapshots--
}

// tryBeginRestore atomically checks that no snapshot is active and enters
// HandleRestoring when the handle is open.
func (h *handleState) tryBeginRestore() (restoring bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state != HandleOpen && h.state != HandleClosed {
		return false, fmt.Errorf("%w: cannot restore from %s", ErrIllegalHandleTransition, h.state)
	}
	if h.snapshots > 0 {
		return false, fmt.Errorf("%w: cannot restore while snapshot is active", ErrIllegalHandleTransition)
	}
	if h.state == HandleOpen {
		h.state = HandleRestoring
		return true, nil
	}
	return false, nil
}
