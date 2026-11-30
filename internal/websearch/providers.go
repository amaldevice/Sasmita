package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func defaultClient() *http.Client { return &http.Client{Timeout: 8 * time.Second} }

func parseRetryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(raw); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil {
		return time.Until(t)
	}
	return 0
}

func doJSON(ctx context.Context, client *http.Client, method, endpoint string, headers map[string]string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return &ProviderError{Kind: ErrorInvalidResponse, Message: err.Error()}
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return &ProviderError{Kind: ErrorInvalidResponse, Message: err.Error()}
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if client == nil {
		client = defaultClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return &ProviderError{Kind: ErrorNetwork, Message: err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &ProviderError{
			Kind: statusKind(resp.StatusCode), Status: resp.StatusCode,
			Message: strings.TrimSpace(string(msg)), RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After")),
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out); err != nil {
		return &ProviderError{Kind: ErrorInvalidResponse, Message: "invalid provider response: " + err.Error()}
	}
	return nil
}

func recencyStart(recency string) string {
	days := map[string]int{"day": 1, "week": 7, "month": 30, "year": 365}[recency]
	if days == 0 {
		return ""
	}
	return time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
}

func recencyMinutes(recency string) int {
	return map[string]int{"day": 1440, "week": 10080, "month": 43200, "year": 525600}[recency]
}

// TinySearch (TinyFish search API).
func TinySearch() Provider {
	return providerFunc{id: "tinysearch", needsKey: true, search: func(ctx context.Context, q Query, key string) ([]Result, error) {
		params := url.Values{"query": {q.Text}}
		if n := recencyMinutes(q.Recency); n > 0 {
			params.Set("recency_minutes", strconv.Itoa(n))
		}
		for _, d := range q.IncludeDomains {
			params.Add("include_domains", d)
		}
		for _, d := range q.ExcludeDomains {
			params.Add("exclude_domains", d)
		}
		var out struct {
			Results []struct {
				URL     string `json:"url"`
				Title   string `json:"title"`
				Snippet string `json:"snippet"`
				Date    string `json:"date"`
			} `json:"results"`
		}
		err := doJSON(ctx, defaultClient(), http.MethodGet, "https://api.search.tinyfish.ai?"+params.Encode(),
			map[string]string{"X-API-Key": key}, nil, &out)
		if err != nil {
			return nil, err
		}
		res := make([]Result, 0, len(out.Results))
		for _, r := range out.Results {
			res = append(res, Result{Title: r.Title, URL: r.URL, Excerpt: r.Snippet, Published: r.Date})
		}
		return res, nil
	}}
}

// Tavily Search API.
func Tavily() Provider {
	return providerFunc{id: "tavily", needsKey: true, search: func(ctx context.Context, q Query, key string) ([]Result, error) {
		body := map[string]any{
			"query": q.Text, "search_depth": "basic", "max_results": q.NumResults,
			"include_published_date": true, "time_range": q.Recency,
		}
		if len(q.IncludeDomains) > 0 {
			body["include_domains"] = q.IncludeDomains
		}
		if len(q.ExcludeDomains) > 0 {
			body["exclude_domains"] = q.ExcludeDomains
		}
		var out struct {
			Results []struct {
				Title         string `json:"title"`
				URL           string `json:"url"`
				Content       string `json:"content"`
				PublishedDate string `json:"published_date"`
			} `json:"results"`
		}
		err := doJSON(ctx, defaultClient(), http.MethodPost, "https://api.tavily.com/search",
			map[string]string{"Authorization": "Bearer " + key, "X-Client-Name": "sasmita"}, body, &out)
		if err != nil {
			return nil, err
		}
		res := make([]Result, 0, len(out.Results))
		for _, r := range out.Results {
			res = append(res, Result{Title: r.Title, URL: r.URL, Excerpt: r.Content, Published: r.PublishedDate})
		}
		return res, nil
	}}
}

// Exa API (lite type keeps free credit usage low).
func Exa() Provider {
	return providerFunc{id: "exa", needsKey: true, search: func(ctx context.Context, q Query, key string) ([]Result, error) {
		body := map[string]any{"query": q.Text, "type": "lite", "numResults": q.NumResults, "contents": map[string]any{"highlights": map[string]any{}}}
		if len(q.IncludeDomains) > 0 {
			body["includeDomains"] = q.IncludeDomains
		}
		if len(q.ExcludeDomains) > 0 {
			body["excludeDomains"] = q.ExcludeDomains
		}
		if start := recencyStart(q.Recency); start != "" {
			body["startPublishedDate"] = start
		}
		var out struct {
			Results []struct {
				Title         string   `json:"title"`
				URL           string   `json:"url"`
				Highlights    []string `json:"highlights"`
				PublishedDate string   `json:"publishedDate"`
			} `json:"results"`
		}
		err := doJSON(ctx, defaultClient(), http.MethodPost, "https://api.exa.ai/search",
			map[string]string{"Authorization": "Bearer " + key}, body, &out)
		if err != nil {
			return nil, err
		}
		res := make([]Result, 0, len(out.Results))
		for _, r := range out.Results {
			res = append(res, Result{Title: r.Title, URL: r.URL, Excerpt: strings.Join(r.Highlights, " "), Published: r.PublishedDate})
		}
		return res, nil
	}}
}

// Parallel Search API.
func Parallel() Provider {
	return providerFunc{id: "parallel", needsKey: true, search: func(ctx context.Context, q Query, key string) ([]Result, error) {
		body := map[string]any{"search_queries": []string{q.Text}, "objective": q.Text, "mode": "fast"}
		var out struct {
			Results []struct {
				Title       string   `json:"title"`
				URL         string   `json:"url"`
				Excerpts    []string `json:"excerpts"`
				PublishDate string   `json:"publish_date"`
			} `json:"results"`
		}
		err := doJSON(ctx, defaultClient(), http.MethodPost, "https://api.parallel.ai/v1/search",
			map[string]string{"x-api-key": key}, body, &out)
		if err != nil {
			return nil, err
		}
		res := make([]Result, 0, len(out.Results))
		for _, r := range out.Results {
			res = append(res, Result{Title: r.Title, URL: r.URL, Excerpt: strings.Join(r.Excerpts, "\n\n"), Published: r.PublishDate})
		}
		return res, nil
	}}
}

// Firecrawl Search API (keyed tier-4 provider).
func Firecrawl() Provider {
	return providerFunc{id: "firecrawl", needsKey: true, search: func(ctx context.Context, q Query, key string) ([]Result, error) {
		body := map[string]any{"query": q.Text, "limit": q.NumResults, "sources": []string{"web"}}
		if len(q.IncludeDomains) > 0 {
			body["includeDomains"] = q.IncludeDomains
		}
		if len(q.ExcludeDomains) > 0 {
			body["excludeDomains"] = q.ExcludeDomains
		}
		var out struct {
			Data struct {
				Web []struct {
					Title       string `json:"title"`
					URL         string `json:"url"`
					Description string `json:"description"`
				} `json:"web"`
			} `json:"data"`
		}
		err := doJSON(ctx, defaultClient(), http.MethodPost, "https://api.firecrawl.dev/v2/search",
			map[string]string{"Authorization": "Bearer " + key}, body, &out)
		if err != nil {
			return nil, err
		}
		res := make([]Result, 0, len(out.Data.Web))
		for _, r := range out.Data.Web {
			res = append(res, Result{Title: r.Title, URL: r.URL, Excerpt: r.Description})
		}
		return res, nil
	}}
}

// SearXNG self-hosted JSON API. Domain filters are intentionally ignored.
func SearXNG(baseURL string) Provider {
	return providerFunc{id: "searxng", needsKey: false, search: func(ctx context.Context, q Query, _ string) ([]Result, error) {
		params := url.Values{"q": {q.Text}, "format": {"json"}}
		if q.Recency != "" {
			params.Set("time_range", q.Recency)
		}
		endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/search?" + params.Encode()
		var out struct {
			Results []struct {
				Title         string `json:"title"`
				URL           string `json:"url"`
				Content       string `json:"content"`
				PublishedDate string `json:"publishedDate"`
			} `json:"results"`
		}
		err := doJSON(ctx, defaultClient(), http.MethodGet, endpoint, nil, nil, &out)
		if err != nil {
			if pe, ok := err.(*ProviderError); ok && pe.Status == 403 {
				pe.Kind = ErrorConfig
				pe.Message = "enable format=json in SearXNG settings.yml"
			}
			return nil, err
		}
		res := make([]Result, 0, len(out.Results))
		for _, r := range out.Results {
			res = append(res, Result{Title: r.Title, URL: r.URL, Excerpt: r.Content, Published: r.PublishedDate})
		}
		return res, nil
	}}
}

// Exa MCP keyless provider. It forces IPv4 and ignores proxy environment
// variables because the hosted endpoint rejects IPv6/proxied calls.
func ExaMCP() Provider {
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, _ string, addr string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
			},
		},
	}
	return providerFunc{id: "exa-mcp", needsKey: false, search: func(ctx context.Context, q Query, _ string) ([]Result, error) {
		args := map[string]any{"query": q.Text, "numResults": q.NumResults, "enableHighlights": true}
		if len(q.IncludeDomains) > 0 {
			args["includeDomains"] = q.IncludeDomains
		}
		if start := recencyStart(q.Recency); start != "" {
			args["startPublishedDate"] = start
		}
		payload := map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "web_search_advanced_exa", "arguments": args},
		}
		var out struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
				Meta    struct {
					RateLimited bool `json:"ai.exa/rateLimited"`
				} `json:"_meta"`
			} `json:"result"`
			Error json.RawMessage `json:"error"`
		}
		if err := doJSON(ctx, client, http.MethodPost, "https://mcp.exa.ai/mcp", nil, payload, &out); err != nil {
			return nil, err
		}
		if out.Result.Meta.RateLimited || out.Result.IsError {
			return nil, &ProviderError{Kind: ErrorQuota, Message: "Exa MCP rate limited"}
		}
		if len(out.Error) > 0 {
			return nil, &ProviderError{Kind: ErrorUnsupported, Message: string(out.Error)}
		}
		var res []Result
		for _, block := range out.Result.Content {
			res = append(res, parseExaMCPBlock(block.Text)...)
		}
		return res, nil
	}}
}

func parseExaMCPBlock(text string) []Result {
	var res []Result
	for _, block := range strings.Split(text, "\n\n---\n\n") {
		var item Result
		var current string
		for _, line := range strings.Split(block, "\n") {
			line = strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(line, "Title:"):
				current = "title"
				item.Title = strings.TrimSpace(strings.TrimPrefix(line, "Title:"))
			case strings.HasPrefix(line, "URL:"):
				current = "url"
				item.URL = strings.TrimSpace(strings.TrimPrefix(line, "URL:"))
			case strings.HasPrefix(line, "Published:"):
				current = "published"
				item.Published = strings.TrimSpace(strings.TrimPrefix(line, "Published:"))
			case strings.HasPrefix(line, "Highlights:") || strings.HasPrefix(line, "Text:"):
				current = "excerpt"
				idx := strings.Index(line, ":")
				item.Excerpt = strings.TrimSpace(line[idx+1:])
			case current == "excerpt" && line != "":
				item.Excerpt += " " + line
			}
		}
		if item.URL != "" {
			res = append(res, item)
		}
	}
	return res
}
