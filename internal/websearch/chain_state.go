package websearch

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ProviderState is the explicit state of one provider in a chain. It replaces
// the old implicit availability recomputation over four separate maps.
type ProviderState string

const (
	StateDisabled           ProviderState = "disabled"             // persisted config says off
	StateNoKey              ProviderState = "no_key"               // provider needs a credential and none resolved
	StateReady              ProviderState = "ready"                // eligible to attempt
	StateCoolingDown        ProviderState = "cooling_down"         // quota / transient / network deadline
	StateDisabledForSession ProviderState = "disabled_for_session" // sticky auth / config failure
)

type providerEvent string

const (
	eventAuth      providerEvent = "auth"
	eventConfig    providerEvent = "config"
	eventQuota     providerEvent = "quota"
	eventTransient providerEvent = "transient"
	eventNetwork   providerEvent = "network"
	eventSuccess   providerEvent = "success"
	eventReset     providerEvent = "reset"
)

// HealthPolicy decides what a chain refresh does with the previous chain's
// failure states. Config-derived states are always recomputed from the new
// keys/enabled flags; only failure states can be preserved.
type HealthPolicy string

const (
	HealthPolicyPreserve HealthPolicy = "preserve"
	HealthPolicyReset    HealthPolicy = "reset"
)

var (
	// ErrIllegalProviderTransition marks an event that cannot happen in a state.
	// A provider that is skipped is never attempted, so error events from
	// cooling_down / disabled_for_session / disabled / no_key are illegal.
	ErrIllegalProviderTransition = errors.New("illegal provider state transition")

	// legalProviderTransitions is the complete (state x event) table.
	// Cooldown expiry is a derived transition handled by stateLocked.
	legalProviderTransitions = map[ProviderState]map[providerEvent]bool{
		StateDisabled:           {eventReset: true},
		StateNoKey:              {eventReset: true},
		StateReady:              {eventAuth: true, eventConfig: true, eventQuota: true, eventTransient: true, eventNetwork: true, eventSuccess: true, eventReset: true},
		StateCoolingDown:        {eventReset: true},
		StateDisabledForSession: {eventReset: true},
	}
)

// CanTransitionOn reports whether ev is legal from s.
func (s ProviderState) CanTransitionOn(ev providerEvent) bool {
	return legalProviderTransitions[s][ev]
}

// ProviderHealth is a copyable health snapshot for one provider. A refresh
// passes these snapshots to NewWithHealth so cooldown deadlines survive it.
type ProviderHealth struct {
	State         ProviderState
	CooldownUntil time.Time
}

type providerHealth struct {
	state         ProviderState
	cooldownUntil time.Time
}

func cloneKeys(keys map[string]string) map[string]string {
	out := make(map[string]string, len(keys))
	for id, key := range keys {
		out[id] = key
	}
	return out
}

func cloneEnabled(enabled map[string]bool) map[string]bool {
	out := make(map[string]bool, len(enabled))
	for id, on := range enabled {
		out[id] = on
	}
	return out
}

// NewWithHealth builds a chain from persisted configuration. With
// HealthPolicyPreserve, prior cooling_down and disabled_for_session states are
// kept for the same provider id; config-derived states are recomputed. Any
// other policy resets health, which is the explicit refresh reset seam.
func NewWithHealth(order []Provider, keys map[string]string, enabled map[string]bool,
	prior map[string]ProviderHealth, policy HealthPolicy) *Chain {
	if keys == nil {
		keys = map[string]string{}
	}
	if enabled == nil {
		enabled = map[string]bool{}
	}
	c := &Chain{
		order:    append([]Provider(nil), order...),
		keys:     cloneKeys(keys),
		enabled:  cloneEnabled(enabled),
		needsKey: make(map[string]bool, len(order)),
		health:   make(map[string]*providerHealth, len(order)),
		now:      time.Now,
	}
	for _, p := range order {
		if p == nil {
			continue
		}
		id := p.ID()
		c.needsKey[id] = p.NeedsKey()
		h := ProviderHealth{State: c.baseState(id)}
		if policy == HealthPolicyPreserve {
			if old, ok := prior[id]; ok &&
				(old.State == StateCoolingDown || old.State == StateDisabledForSession) {
				h = old
			}
		}
		c.health[id] = &providerHealth{state: h.State, cooldownUntil: h.CooldownUntil}
	}
	return c
}

// baseState derives the configuration state of id. Enabled defaults to true
// because the config file treats enabled as optional (websearch-v1.md).
func (c *Chain) baseState(id string) ProviderState {
	enabled := true
	if v, ok := c.enabled[id]; ok {
		enabled = v
	}
	if !enabled {
		return StateDisabled
	}
	if c.needsKey[id] && strings.TrimSpace(c.keys[id]) == "" {
		return StateNoKey
	}
	return StateReady
}

func (c *Chain) clock() func() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now != nil {
		return c.now
	}
	return time.Now
}

// stateLocked returns the current state of id and applies lazy cooldown
// expiry. Expiry returns to the config-derived state, not blindly to ready:
// a provider whose key was removed must fall back to no_key.
func (c *Chain) stateLocked(id string, now time.Time) ProviderState {
	h := c.health[id]
	if h == nil {
		return StateDisabled
	}
	if h.state == StateCoolingDown && !now.Before(h.cooldownUntil) {
		h.state = c.baseState(id)
		h.cooldownUntil = time.Time{}
	}
	return h.state
}

func (c *Chain) stateOf(id string, now time.Time) ProviderState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stateLocked(id, now)
}

// States is a deterministic snapshot for tests and Settings.
func (c *Chain) States() map[string]ProviderState {
	now := c.clock()()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]ProviderState, len(c.health))
	for id := range c.health {
		out[id] = c.stateLocked(id, now)
	}
	return out
}

// HealthSnapshot preserves cooldown deadlines as well as states. The returned
// map is a copy and can be handed to NewWithHealth on the next refresh.
func (c *Chain) HealthSnapshot() map[string]ProviderHealth {
	now := c.clock()()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]ProviderHealth, len(c.health))
	for id, h := range c.health {
		c.stateLocked(id, now)
		out[id] = ProviderHealth{State: h.state, CooldownUntil: h.cooldownUntil}
	}
	return out
}

// transition is the single mutation point for provider health. All callers
// must go through it so the (state x event) table cannot drift.
func (c *Chain) transition(id string, ev providerEvent, now time.Time, retryAfter time.Duration, status int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.transitionLocked(id, ev, now, retryAfter, status)
}

func (c *Chain) transitionLocked(id string, ev providerEvent, now time.Time, retryAfter time.Duration, status int) error {
	h := c.health[id]
	if h == nil {
		return fmt.Errorf("%w: unknown provider %q", ErrIllegalProviderTransition, id)
	}
	current := c.stateLocked(id, now)
	if !current.CanTransitionOn(ev) {
		return fmt.Errorf("%w: %s --%s--> ?", ErrIllegalProviderTransition, current, ev)
	}
	switch ev {
	case eventAuth, eventConfig:
		h.state = StateDisabledForSession
		h.cooldownUntil = time.Time{}
	case eventQuota, eventTransient, eventNetwork:
		h.state = StateCoolingDown
		h.cooldownUntil = now.Add(cooldownDuration(ev, retryAfter, status))
	case eventSuccess:
		// A successful attempt keeps the provider ready.
	case eventReset:
		h.state = c.baseState(id)
		h.cooldownUntil = time.Time{}
	}
	return nil
}

func cooldownDuration(ev providerEvent, retryAfter time.Duration, status int) time.Duration {
	switch ev {
	case eventQuota:
		if retryAfter > 0 {
			return retryAfter
		}
		if status == 402 {
			return 15 * time.Minute
		}
		return time.Minute
	case eventTransient, eventNetwork:
		return 30 * time.Second
	default:
		return 0
	}
}

// eventForError maps a provider error onto exactly one event. Unknown errors
// are classified as network by Classify, so they get the same deterministic
// 30s cooldown instead of being silently discarded. unsupported and
// invalid_response fall through without a transition.
func eventForError(err error) (providerEvent, time.Duration, int, bool) {
	var pe *ProviderError
	if !errors.As(err, &pe) {
		return eventNetwork, 0, 0, true
	}
	switch pe.Kind {
	case ErrorAuth:
		return eventAuth, 0, pe.Status, true
	case ErrorConfig:
		return eventConfig, 0, pe.Status, true
	case ErrorQuota:
		return eventQuota, pe.RetryAfter, pe.Status, true
	case ErrorTransient:
		return eventTransient, 0, pe.Status, true
	case ErrorNetwork:
		return eventNetwork, 0, pe.Status, true
	default:
		return "", 0, 0, false
	}
}

func (c *Chain) applyError(id string, err error, now time.Time) {
	ev, retryAfter, status, ok := eventForError(err)
	if !ok {
		return
	}
	// An illegal event means another concurrent search already moved this
	// provider; the error still counts toward the aggregate kind.
	_ = c.transition(id, ev, now, retryAfter, status)
}

// ResetSessionHealth clears cooldowns and sticky disables for every provider.
// It never changes persisted config and never changes chain identity.
func (c *Chain) ResetSessionHealth() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id := range c.health {
		c.resetProviderHealthLocked(id)
	}
}

// ResetProviderHealth clears only id's cooldown or sticky disable back to the
// config-derived base state. It never changes persisted config or chain
// identity, and leaves every other provider untouched.
func (c *Chain) ResetProviderHealth(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resetProviderHealthLocked(id)
}

// resetProviderHealthLocked requires c.mu to be held by the caller.
func (c *Chain) resetProviderHealthLocked(id string) {
	h := c.health[id]
	if h == nil {
		return
	}
	if h.state == StateCoolingDown || h.state == StateDisabledForSession {
		h.state = c.baseState(id)
		h.cooldownUntil = time.Time{}
	}
}
