package websearch

import (
	"context"
	"errors"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"
	"time"
)

var allProviderStates = []ProviderState{
	StateDisabled, StateNoKey, StateReady, StateCoolingDown, StateDisabledForSession,
}

func isProviderState(s ProviderState) bool {
	for _, known := range allProviderStates {
		if s == known {
			return true
		}
	}
	return false
}

func chainStatePropertyProviders(ids []string, key string) ([]Provider, map[string]string) {
	providers := make([]Provider, 0, len(ids))
	keys := map[string]string{}
	for _, id := range ids {
		keys[id] = key
		providers = append(providers, providerFunc{id: id, needsKey: false, search: func(context.Context, Query, string) ([]Result, error) {
			return []Result{{Title: id, URL: "https://example.com/" + id}}, nil
		}})
	}
	return providers, keys
}

// Randomized error sequences must keep every provider in a named state, must
// never report a cooling-down provider as eligible before its deadline, and
// must keep auth/config disables sticky until an explicit reset.
func TestPropertyChainHealthInvariantsUnderRandomErrors(t *testing.T) {
	base := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	prop := func(kinds []uint8, advances []uint8) bool {
		if len(kinds) > 40 {
			return true
		}
		now := base
		ids := []string{"a", "b", "c"}
		providers, keys := chainStatePropertyProviders(ids, "key")
		c := New(providers, keys, nil)
		c.SetNow(func() time.Time { return now })
		rng := rand.New(rand.NewSource(7))
		sticky := map[string]bool{}

		for i, k := range kinds {
			if i < len(advances) {
				now = now.Add(time.Duration(int(advances[i])%20) * time.Second)
			}
			id := ids[rng.Intn(len(ids))]
			if int(k)%9 == 7 {
				_ = c.transition(id, eventReset, now, 0, 0)
				sticky[id] = false
			} else {
				switch int(k) % 9 {
				case 0:
					c.applyError(id, &ProviderError{Kind: ErrorAuth, Status: 401}, now)
				case 1:
					c.applyError(id, &ProviderError{Kind: ErrorConfig, Status: 403}, now)
				case 2:
					c.applyError(id, &ProviderError{Kind: ErrorQuota, Status: 429, RetryAfter: 10 * time.Second}, now)
				case 3:
					c.applyError(id, &ProviderError{Kind: ErrorTransient, Status: 503}, now)
				case 4:
					c.applyError(id, errors.New("dial tcp: connection refused"), now)
				case 5:
					c.applyError(id, &ProviderError{Kind: ErrorUnsupported, Status: 404}, now)
				case 6:
					_ = c.transition(id, eventSuccess, now, 0, 0)
				case 8:
					c.applyError(id, &ProviderError{Kind: ErrorQuota, Status: 402}, now)
				}
			}

			snap := c.HealthSnapshot()
			for _, pid := range ids {
				h := snap[pid]
				if !isProviderState(h.State) {
					return false
				}
				if h.State == StateDisabledForSession {
					sticky[pid] = true
				}
				if sticky[pid] && h.State != StateDisabledForSession {
					return false
				}
				if h.State == StateCoolingDown && !now.Before(h.CooldownUntil) {
					return false
				}
			}
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 60}); err != nil {
		t.Fatal(err)
	}
}

func chainStateErrorCode(kind ErrorKind) ([]Result, error) {
	switch kind {
	case ErrorQuota:
		return nil, &ProviderError{Kind: ErrorQuota, Status: 429, RetryAfter: time.Second}
	case ErrorTransient:
		return nil, &ProviderError{Kind: ErrorTransient, Status: 503}
	case ErrorAuth:
		return nil, &ProviderError{Kind: ErrorAuth, Status: 401}
	case ErrorConfig:
		return nil, &ProviderError{Kind: ErrorConfig, Status: 403}
	default:
		return []Result{{Title: string(kind), URL: "https://example.com/" + string(kind)}}, nil
	}
}

func chainStateCodeKind(code int) ErrorKind {
	switch code {
	case 1:
		return ErrorQuota
	case 2:
		return ErrorTransient
	case 3:
		return ErrorAuth
	case 4:
		return ErrorConfig
	default:
		return ""
	}
}

// Across randomized per-provider outcomes, Search must only attempt providers
// that were ready when it started, must stop at the first ready provider that
// answers, and must report the highest-ranked error when none answers.
func TestPropertyChainFallbackOrderUnderRandomErrors(t *testing.T) {
	base := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	prop := func(script []uint8) bool {
		if len(script) == 0 || len(script) > 6 {
			return true
		}
		now := base
		ids := []string{"a", "b", "c"}
		codes := map[string]int{}
		for i, id := range ids {
			codes[id] = int(script[i%len(script)]) % 5
		}
		var calls []string
		providers := make([]Provider, 0, len(ids))
		for _, id := range ids {
			pid := id
			providers = append(providers, providerFunc{id: pid, needsKey: false, search: func(context.Context, Query, string) ([]Result, error) {
				calls = append(calls, pid)
				return chainStateErrorCode(chainStateCodeKind(codes[pid]))
			}})
		}
		c := New(providers, nil, nil)
		c.SetNow(func() time.Time { return now })

		for round := 0; round < 2; round++ {
			calls = nil
			states := c.States()
			ready := []string{}
			for _, id := range ids {
				if states[id] == StateReady {
					ready = append(ready, id)
				}
			}
			wantCalls := append([]string(nil), ready...)
			winner := ""
			for _, id := range ready {
				if codes[id] == 0 {
					winner = id
					break
				}
			}
			if winner != "" {
				for i, id := range ready {
					if id == winner {
						wantCalls = ready[:i+1]
						break
					}
				}
			}

			gotID, results, err := c.Search(context.Background(), Query{Text: "x"})
			if !reflect.DeepEqual(calls, wantCalls) {
				return false
			}
			if winner != "" {
				if err != nil || gotID != winner || len(results) != 1 || results[0].Provider != winner {
					return false
				}
			} else {
				if err == nil {
					return false
				}
				var want ErrorKind
				for _, id := range calls {
					kind := chainStateCodeKind(codes[id])
					if kindRank[kind] > kindRank[want] {
						want = kind
					}
				}
				if want == "" {
					want = ErrorConfig
				}
				var se *Error
				if !errors.As(err, &se) || se.Kind != want {
					return false
				}
			}
			now = now.Add(2 * time.Minute)
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 50}); err != nil {
		t.Fatal(err)
	}
}
