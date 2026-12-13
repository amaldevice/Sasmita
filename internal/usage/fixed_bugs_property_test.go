package usage_test

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/usage"
)

type webSearchBatch struct {
	Records []usage.WebSearchRecord
}

func (webSearchBatch) Generate(r *rand.Rand, size int) reflect.Value {
	providers := []string{"", "tinysearch", "tavily", "exa", "searxng"}
	days := []string{"", "2026-11-28", "2026-11-29", "2026-11-30"}
	outcomes := []string{
		usage.OutcomeSuccess,
		usage.OutcomeQuota,
		usage.OutcomeCooldown,
		usage.OutcomeBudget,
		usage.OutcomeAuth,
		usage.OutcomeConfig,
		usage.OutcomeOther,
	}
	n := 1 + r.Intn(max(1, size))
	recs := make([]usage.WebSearchRecord, n)
	for i := range recs {
		recs[i] = usage.WebSearchRecord{
			RunID:      fmt.Sprintf("run-%d", r.Intn(10)),
			ProviderID: providers[r.Intn(len(providers))],
			Day:        days[r.Intn(len(days))],
			Results:    int64(r.Intn(12)),
			Outcome:    outcomes[r.Intn(len(outcomes))],
		}
	}
	return reflect.ValueOf(webSearchBatch{Records: recs})
}

// Property for commit 8c23f8b: AggregateWebSearch conserves total calls,
// total results, and typed outcome counts across both provider and day rollups.
func TestPropertyAggregateWebSearchConservation(t *testing.T) {
	prop := func(batch webSearchBatch) bool {
		providers, days := usage.AggregateWebSearch(batch.Records)
		var wantResults int64
		for _, r := range batch.Records {
			wantResults += r.Results
		}
		checkRows := func(rows []usage.WebSearchRow) bool {
			var calls, results, outcomes int64
			for _, row := range rows {
				if !row.Measured || row.Key == "" {
					return false
				}
				calls += row.Calls
				results += row.Results
				rowSum := row.Success + row.Quota + row.Cooldown + row.Budget + row.Auth + row.Config + row.Other
				if rowSum != row.Calls {
					return false
				}
				outcomes += rowSum
			}
			return calls == int64(len(batch.Records)) && results == wantResults && outcomes == calls
		}
		return checkRows(providers) && checkRows(days)
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 150}); err != nil {
		t.Fatal(err)
	}
}
