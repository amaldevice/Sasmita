package usage_test

import (
	"testing"

	"github.com/amaldevice/sasmita/internal/usage"
)

func TestAggregateWebSearchByProviderAndDay(t *testing.T) {
	records := []usage.WebSearchRecord{
		{Day: "2026-11-30", ProviderID: "tavily", Results: 8, Outcome: "success"},
		{Day: "2026-11-30", ProviderID: "tavily", Results: 0, Outcome: "quota"},
		{Day: "2026-11-30", ProviderID: "searxng", Results: 4, Outcome: "success"},
		{Day: "2026-12-01", ProviderID: "exa-mcp", Results: 0, Outcome: "budget"},
	}
	providers, days := usage.AggregateWebSearch(records)
	if len(providers) != 3 || len(days) != 2 {
		t.Fatalf("providers=%+v days=%+v", providers, days)
	}
	tavily := providers[2] // alphabetical: exa-mcp, searxng, tavily
	if tavily.Calls != 2 || tavily.Results != 8 || tavily.Success != 1 || tavily.Quota != 1 {
		t.Fatalf("tavily = %+v", tavily)
	}
	if providers[0].Budget != 1 {
		t.Fatalf("exa-mcp = %+v", providers[0])
	}
	if days[0].Calls != 3 || days[0].Success != 2 {
		t.Fatalf("day 11-30 = %+v", days[0])
	}
}
