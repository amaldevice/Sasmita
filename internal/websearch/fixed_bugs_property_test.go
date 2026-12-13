package websearch

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"testing/quick"
	"time"
)

type baseURLCase struct {
	Raw       string
	WantValid bool
}

func (baseURLCase) Generate(r *rand.Rand, _ int) reflect.Value {
	cases := []baseURLCase{
		{"https://searx.example.com", true},
		{"https://1.1.1.1:8443/search", true},
		{"http://localhost:8888", true},
		{"http://127.0.0.1:8888", true},
		{"http://[::1]:8888", true},
		{"http://example.com", false},
		{"https://10.0.0.1", false},
		{"https://192.168.1.10", false},
		{"https://172.16.0.5", false},
		{"https://user:pass@example.com", false},
		{"https://example.com?q=1", false},
		{"https://example.com#frag", false},
		{"file:///etc/passwd", false},
		{"ftp://example.com", false},
		{"", false},
	}
	picked := cases[r.Intn(len(cases))]
	if r.Intn(2) == 1 {
		picked.Raw = "  " + picked.Raw + "  "
	}
	return reflect.ValueOf(picked)
}

// Property for commit c901d87: ValidateBaseURL accepts only HTTPS non-private
// URLs and HTTP loopback without userinfo, query, or fragment.
func TestPropertyValidateBaseURL(t *testing.T) {
	prop := func(tc baseURLCase) bool {
		return ValidateBaseURL(tc.Raw) == tc.WantValid
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 200}); err != nil {
		t.Fatal(err)
	}
}

// Property for commit 8c23f8b: EgressFor classifies loopback hosts as "local"
// and everything else (including empty or remote URLs) as "remote".
func TestPropertyEgressForLoopbackVsRemote(t *testing.T) {
	hosts := []string{"localhost", "127.0.0.1", "::1", "LOCALHOST", "api.tavily.com", "10.0.0.5", "example.org"}
	prop := func(hostIdx uint8, https bool, port uint16) bool {
		host := hosts[int(hostIdx)%len(hosts)]
		scheme := "http"
		if https {
			scheme = "https"
		}
		formattedHost := host
		if host == "::1" {
			formattedHost = "[::1]"
		}
		raw := fmt.Sprintf("%s://%s:%d/search", scheme, formattedHost, 1024+int(port%10000))
		got := EgressFor(raw)
		isLoopback := strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
		if !https && isLoopback {
			return got == "local"
		}
		return got == "remote"
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 150}); err != nil {
		t.Fatal(err)
	}
}

// Property for commit c901d87: ErrorAuth and ErrorConfig permanently disable a
// provider for the chain's lifetime, while quota/transient cooldowns expire.
func TestPropertyChainErrorConfigAndCooldownTransitions(t *testing.T) {
	kinds := []ErrorKind{ErrorAuth, ErrorConfig, ErrorQuota, ErrorTransient, ErrorNetwork}
	prop := func(kindIdx uint8, stepSeconds uint8) bool {
		kind := kinds[int(kindIdx)%len(kinds)]
		now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
		calls := 0
		primary := providerFunc{
			id: "p1", needsKey: true,
			search: func(context.Context, Query, string) ([]Result, error) {
				calls++
				return nil, &ProviderError{Kind: kind, RetryAfter: 10 * time.Second}
			},
		}
		fallback := providerFunc{
			id: "p2", needsKey: false,
			search: func(context.Context, Query, string) ([]Result, error) {
				return []Result{{Title: "ok", URL: "https://example.com/" + fmt.Sprint(calls)}}, nil
			},
		}
		chain := New([]Provider{primary, fallback}, map[string]string{"p1": "k"}, map[string]bool{"p1": true, "p2": true})
		chain.SetNow(func() time.Time { return now })

		if _, _, err := chain.Search(context.Background(), Query{Text: "q"}); err != nil {
			return false
		}
		if calls != 1 {
			return false
		}
		// Advance past any default cooldown (15m > 900s, transient 30s, quota RetryAfter 10s).
		now = now.Add(time.Duration(1+int(stepSeconds%120)) * time.Second)
		if _, _, err := chain.Search(context.Background(), Query{Text: "q"}); err != nil {
			return false
		}
		if kind == ErrorAuth || kind == ErrorConfig {
			return calls == 1
		}
		if now.Sub(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) >= 30*time.Second {
			return calls == 2
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 100}); err != nil {
		t.Fatal(err)
	}
}
