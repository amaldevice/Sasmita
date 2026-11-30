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
	mu    sync.Mutex
	state HandleState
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
