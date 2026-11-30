package context

import (
	"sync"
	"time"
)

// NoteRegistry scopes context-note delta state to one conversation. Every
// conversation keeps its own previous snapshot, day and legacy seen set, so an
// interleaved run cannot drop or leak a delta (GLOSSARY "context note").
type NoteRegistry struct {
	mu       sync.Mutex
	builders map[string]*NoteBuilder
}

func NewNoteRegistry() *NoteRegistry { return &NoteRegistry{} }

// builderFor returns the conversation's builder, creating it on first use.
func (r *NoteRegistry) builderFor(conversationID string) *NoteBuilder {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.builders == nil {
		r.builders = make(map[string]*NoteBuilder)
	}
	builder := r.builders[conversationID]
	if builder == nil {
		builder = NewNoteBuilder()
		r.builders[conversationID] = builder
	}
	return builder
}

// Next returns the delta for one conversation's turn, or "" when nothing
// changed for that conversation.
func (r *NoteRegistry) Next(conversationID string, now time.Time, in NoteInput) string {
	return r.builderFor(conversationID).Next(now, in)
}

// Observe folds a legacy plain string into one conversation's note deltas.
func (r *NoteRegistry) Observe(conversationID string, now time.Time, note string) string {
	return r.builderFor(conversationID).Observe(now, note)
}
