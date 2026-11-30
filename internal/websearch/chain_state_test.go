package websearch

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Frozen clock for every state-machine assertion, including snapshots that
// apply lazy cooldown expiry.
var chainStateNow = time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

func chainStateTestProvider(id string, needsKey bool, err error) Provider {
	return providerFunc{id: id, needsKey: needsKey, search: func(context.Context, Query, string) ([]Result, error) {
		if err != nil {
			return nil, err
		}
		return []Result{{Title: "ok", URL: "https://example.com/" + id}}, nil
	}}
}

func chainStateTestChain(providers ...Provider) *Chain {
	keys := map[string]string{}
	enabled := map[string]bool{}
	for _, p := range providers {
		keys[p.ID()] = "key"
		enabled[p.ID()] = true
	}
	c := New(providers, keys, enabled)
	c.SetNow(func() time.Time { return chainStateNow })
	return c
}

// The (state x event) table is the single source of truth for provider health.
func TestProviderStateLegalTransitionTable(t *testing.T) {
	now := chainStateNow
	cases := []struct {
		name      string
		from      ProviderState
		event     providerEvent
		retry     time.Duration
		status    int
		want      ProviderState
		wantUntil time.Time
		illegal   bool
	}{
		{"ready auth sticks", StateReady, eventAuth, 0, 0, StateDisabledForSession, time.Time{}, false},
		{"ready config sticks", StateReady, eventConfig, 0, 0, StateDisabledForSession, time.Time{}, false},
		{"ready quota retry-after", StateReady, eventQuota, 3 * time.Second, 429, StateCoolingDown, now.Add(3 * time.Second), false},
		{"ready quota 402 fallback", StateReady, eventQuota, 0, 402, StateCoolingDown, now.Add(15 * time.Minute), false},
		{"ready quota default", StateReady, eventQuota, 0, 429, StateCoolingDown, now.Add(time.Minute), false},
		{"ready transient", StateReady, eventTransient, 0, 503, StateCoolingDown, now.Add(30 * time.Second), false},
		{"ready network", StateReady, eventNetwork, 0, 0, StateCoolingDown, now.Add(30 * time.Second), false},
		{"ready success stays", StateReady, eventSuccess, 0, 0, StateReady, time.Time{}, false},
		{"cooling down rejects auth", StateCoolingDown, eventAuth, 0, 0, StateCoolingDown, now.Add(time.Minute), true},
		{"cooling down rejects success", StateCoolingDown, eventSuccess, 0, 0, StateCoolingDown, now.Add(time.Minute), true},
		{"sticky reject auth", StateDisabledForSession, eventAuth, 0, 0, StateDisabledForSession, time.Time{}, true},
		{"sticky reject quota", StateDisabledForSession, eventQuota, time.Second, 429, StateDisabledForSession, time.Time{}, true},
		{"disabled reject quota", StateDisabled, eventQuota, time.Second, 429, StateDisabled, time.Time{}, true},
		{"no key reject transient", StateNoKey, eventTransient, 0, 0, StateNoKey, time.Time{}, true},
		{"reset sticky", StateDisabledForSession, eventReset, 0, 0, StateReady, time.Time{}, false},
		{"reset cooling down", StateCoolingDown, eventReset, 0, 0, StateReady, time.Time{}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := chainStateTestChain(chainStateTestProvider("p", false, nil))
			h := c.health["p"]
			h.state = tc.from
			h.cooldownUntil = now.Add(time.Minute)
			if tc.from != StateCoolingDown {
				h.cooldownUntil = time.Time{}
			}
			err := c.transition("p", tc.event, now, tc.retry, tc.status)
			if tc.illegal {
				if !errors.Is(err, ErrIllegalProviderTransition) {
					t.Fatalf("transition error = %v, want illegal transition", err)
				}
			} else if err != nil {
				t.Fatalf("transition error = %v, want legal", err)
			}
			got := c.HealthSnapshot()["p"]
			if got.State != tc.want || !got.CooldownUntil.Equal(tc.wantUntil) {
				t.Fatalf("health = %+v, want state %s until %v", got, tc.want, tc.wantUntil)
			}
		})
	}
}

func TestChainApplyErrorMapping(t *testing.T) {
	now := chainStateNow
	cases := []struct {
		name     string
		err      error
		want     ProviderState
		cooldown time.Duration
	}{
		{"auth", &ProviderError{Kind: ErrorAuth, Status: 401}, StateDisabledForSession, 0},
		{"config", &ProviderError{Kind: ErrorConfig, Status: 403}, StateDisabledForSession, 0},
		{"quota", &ProviderError{Kind: ErrorQuota, Status: 429}, StateCoolingDown, time.Minute},
		{"transient", &ProviderError{Kind: ErrorTransient, Status: 503}, StateCoolingDown, 30 * time.Second},
		{"network", &ProviderError{Kind: ErrorNetwork}, StateCoolingDown, 30 * time.Second},
		{"plain error", errors.New("dial tcp: failed"), StateCoolingDown, 30 * time.Second},
		{"unsupported", &ProviderError{Kind: ErrorUnsupported, Status: 404}, StateReady, 0},
		{"invalid response", &ProviderError{Kind: ErrorInvalidResponse}, StateReady, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := chainStateTestChain(chainStateTestProvider("p", false, nil))
			c.applyError("p", tc.err, now)
			h := c.HealthSnapshot()["p"]
			if h.State != tc.want {
				t.Fatalf("state = %q, want %q", h.State, tc.want)
			}
			wantDeadline := time.Time{}
			if tc.cooldown > 0 {
				wantDeadline = now.Add(tc.cooldown)
			}
			if !h.CooldownUntil.Equal(wantDeadline) {
				t.Fatalf("deadline = %v, want %v", h.CooldownUntil, wantDeadline)
			}
		})
	}
}

func TestChainStateDerivesFromPersistedConfig(t *testing.T) {
	cases := []struct {
		name     string
		needsKey bool
		key      string
		enabled  map[string]bool
		want     ProviderState
	}{
		{"ready keyless", false, "", nil, StateReady},
		{"ready with key", true, "key", nil, StateReady},
		{"no key blank", true, "   ", nil, StateNoKey},
		{"no key missing", true, "", nil, StateNoKey},
		{"disabled persisted", false, "", map[string]bool{"p": false}, StateDisabled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := New([]Provider{chainStateTestProvider("p", tc.needsKey, nil)}, map[string]string{"p": tc.key}, tc.enabled)
			if got := c.States()["p"]; got != tc.want {
				t.Fatalf("state = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestChainCooldownExpiryReturnsToBaseStateAndRestoresFallback(t *testing.T) {
	now := chainStateNow
	var calls []string
	primary := providerFunc{id: "p1", needsKey: false, search: func(context.Context, Query, string) ([]Result, error) {
		calls = append(calls, "p1")
		return []Result{{Title: "A", URL: "https://example.com/a"}}, nil
	}}
	fallback := providerFunc{id: "p2", needsKey: false, search: func(context.Context, Query, string) ([]Result, error) {
		calls = append(calls, "p2")
		return []Result{{Title: "B", URL: "https://example.com/b"}}, nil
	}}
	c := chainStateTestChain(primary, fallback)
	c.SetNow(func() time.Time { return now })
	c.applyError("p1", &ProviderError{Kind: ErrorQuota, Status: 429, RetryAfter: 10 * time.Second}, now)

	if got := c.States()["p1"]; got != StateCoolingDown {
		t.Fatalf("state after quota = %q, want cooling_down", got)
	}
	id, _, err := c.Search(context.Background(), Query{Text: "x"})
	if err != nil || id != "p2" {
		t.Fatalf("before expiry: id=%q err=%v, want p2", id, err)
	}
	if len(calls) != 1 || calls[0] != "p2" {
		t.Fatalf("calls before expiry = %v, want [p2]", calls)
	}

	now = now.Add(9 * time.Second)
	if got := c.States()["p1"]; got != StateCoolingDown {
		t.Fatalf("state before deadline = %q, want cooling_down", got)
	}
	if id, _, err := c.Search(context.Background(), Query{Text: "x"}); err != nil || id != "p2" {
		t.Fatalf("search before deadline: id=%q err=%v, want p2", id, err)
	}
	now = now.Add(2 * time.Second)
	if got := c.States()["p1"]; got != StateReady {
		t.Fatalf("state after deadline = %q, want ready", got)
	}
	id, _, err = c.Search(context.Background(), Query{Text: "x"})
	if err != nil || id != "p1" {
		t.Fatalf("after expiry: id=%q err=%v, want p1", id, err)
	}
	if len(calls) != 3 || calls[1] != "p2" || calls[2] != "p1" {
		t.Fatalf("calls after expiry = %v, want [p2 p2 p1]", calls)
	}
}

func TestChainStickyDisableNeedsExplicitReset(t *testing.T) {
	now := chainStateNow
	var calls []string
	primary := providerFunc{id: "p1", needsKey: false, search: func(context.Context, Query, string) ([]Result, error) {
		calls = append(calls, "p1")
		return nil, &ProviderError{Kind: ErrorAuth, Status: 401}
	}}
	fallback := providerFunc{id: "p2", needsKey: false, search: func(context.Context, Query, string) ([]Result, error) {
		calls = append(calls, "p2")
		return []Result{{Title: "B", URL: "https://example.com/b"}}, nil
	}}
	c := chainStateTestChain(primary, fallback)
	c.SetNow(func() time.Time { return now })
	c.applyError("p1", &ProviderError{Kind: ErrorAuth, Status: 401}, now)

	now = now.Add(24 * time.Hour)
	if got := c.States()["p1"]; got != StateDisabledForSession {
		t.Fatalf("sticky state after a day = %q", got)
	}
	if id, _, err := c.Search(context.Background(), Query{Text: "x"}); err != nil || id != "p2" {
		t.Fatalf("search while sticky: id=%q err=%v, want p2", id, err)
	}
	if len(calls) != 1 || calls[0] != "p2" {
		t.Fatalf("sticky provider was retried: %v", calls)
	}

	c.ResetSessionHealth()
	if got := c.States()["p1"]; got != StateReady {
		t.Fatalf("state after reset = %q, want ready", got)
	}
	if _, _, err := c.Search(context.Background(), Query{Text: "x"}); err != nil {
		t.Fatalf("search after reset: %v", err)
	}
	if len(calls) != 3 || calls[1] != "p1" || calls[2] != "p2" {
		t.Fatalf("calls after reset = %v, want [p2 p1 p2]", calls)
	}
}

func TestChainRefreshHealthPolicies(t *testing.T) {
	now := chainStateNow
	providers := []Provider{
		chainStateTestProvider("p1", false, nil),
		chainStateTestProvider("p2", false, nil),
	}
	old := chainStateTestChain(providers...)
	old.SetNow(func() time.Time { return now })
	old.applyError("p1", &ProviderError{Kind: ErrorAuth, Status: 401}, now)
	old.applyError("p2", &ProviderError{Kind: ErrorQuota, Status: 429, RetryAfter: 5 * time.Minute}, now)
	prior := old.HealthSnapshot()

	preserved := NewWithHealth(providers, map[string]string{"p1": "key", "p2": "key"}, nil, prior, HealthPolicyPreserve)
	preserved.SetNow(func() time.Time { return now })
	if got := preserved.States(); got["p1"] != StateDisabledForSession || got["p2"] != StateCoolingDown {
		t.Fatalf("preserved states = %v, want sticky + cooling", got)
	}
	if got := preserved.HealthSnapshot()["p2"].CooldownUntil; !got.Equal(now.Add(5 * time.Minute)) {
		t.Fatalf("preserved deadline = %v, want %v", got, now.Add(5*time.Minute))
	}

	reset := NewWithHealth(providers, nil, nil, prior, HealthPolicyReset)
	reset.SetNow(func() time.Time { return now })
	if got := reset.States(); got["p1"] != StateReady || got["p2"] != StateReady {
		t.Fatalf("reset states = %v, want both ready", got)
	}

	// Config-derived states are always recomputed, even under preserve: adopting a
	// key must turn no_key into ready, not preserve the stale no_key state.
	basePrior := map[string]ProviderHealth{"p1": {State: StateNoKey}, "p2": {State: StateDisabled}}
	adopted := NewWithHealth(providers, map[string]string{"p1": "key", "p2": "key"}, nil, basePrior, HealthPolicyPreserve)
	adopted.SetNow(func() time.Time { return now })
	if got := adopted.States(); got["p1"] != StateReady || got["p2"] != StateReady {
		t.Fatalf("recomputed base states = %v, want both ready", got)
	}
}

func TestChainHealthSnapshotIsACopy(t *testing.T) {
	c := chainStateTestChain(chainStateTestProvider("p", false, nil))
	snap := c.HealthSnapshot()
	snap["p"] = ProviderHealth{State: StateDisabledForSession}
	delete(snap, "p")
	if got := c.States()["p"]; got != StateReady {
		t.Fatalf("snapshot mutation leaked into chain: %q", got)
	}
}

func TestChainResetProviderHealthOnly(t *testing.T) {
	now := chainStateNow
	providers := []Provider{
		chainStateTestProvider("p1", false, nil),
		chainStateTestProvider("p2", true, nil),
	}
	c := NewWithHealth(providers, map[string]string{"p2": "key"}, nil, nil, HealthPolicyReset)
	c.SetNow(func() time.Time { return now })
	c.applyError("p1", &ProviderError{Kind: ErrorAuth, Status: 401}, now)
	c.applyError("p2", &ProviderError{Kind: ErrorQuota, Status: 429, RetryAfter: time.Minute}, now)

	c.ResetProviderHealth("p1")

	if got := c.States(); got["p1"] != StateReady || got["p2"] != StateCoolingDown {
		t.Fatalf("states after per-provider reset = %v, want p1 ready / p2 cooling_down", got)
	}
	if got := c.HealthSnapshot()["p2"].CooldownUntil; !got.Equal(now.Add(time.Minute)) {
		t.Fatalf("p2 deadline changed: %v, want %v", got, now.Add(time.Minute))
	}

	c.ResetProviderHealth("p2")
	if got := c.States()["p2"]; got != StateReady {
		t.Fatalf("p2 state after reset = %q, want ready", got)
	}

	// Resetting back to the config-derived base must respect a missing key.
	c.applyError("p2", &ProviderError{Kind: ErrorAuth, Status: 401}, now)
	delete(c.keys, "p2")
	c.ResetProviderHealth("p2")
	if got := c.States()["p2"]; got != StateNoKey {
		t.Fatalf("p2 state after reset without key = %q, want no_key", got)
	}
}
