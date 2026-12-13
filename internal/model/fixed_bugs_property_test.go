package model

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"testing/quick"
)

type endpointInput struct {
	Host       string
	Prefix     string
	VersionSeg string
	Trailing   string
	Suffix     string
}

func (endpointInput) Generate(r *rand.Rand, _ int) reflect.Value {
	hosts := []string{"api.openai.com", "v2.example.com", "127.0.0.1:8080", "api.z.ai", "generativelanguage.googleapis.com"}
	prefixes := []string{"", "/api", "/api/paas", "/vendor", "/openai", "/anthropic"}
	versions := []string{"", "v1", "v4", "v1beta", "v2alpha1"}
	suffixes := []string{"/models", "/chat/completions", "/messages"}
	trailing := []string{"", "/", "//"}
	return reflect.ValueOf(endpointInput{
		Host:       hosts[r.Intn(len(hosts))],
		Prefix:     prefixes[r.Intn(len(prefixes))],
		VersionSeg: versions[r.Intn(len(versions))],
		Trailing:   trailing[r.Intn(len(trailing))],
		Suffix:     suffixes[r.Intn(len(suffixes))],
	})
}

// Property for commits 966a9ba & aae3c91:
// EndpointURL keeps any existing version path segment intact without appending /v1,
// adds /v1 when no path segment is a version (even if host looks like v2.* or
// path has /vendor), and never leaves a double slash before the suffix.
func TestPropertyEndpointURLNormalization(t *testing.T) {
	prop := func(in endpointInput) bool {
		path := in.Prefix
		if in.VersionSeg != "" {
			path += "/" + in.VersionSeg
			if in.VersionSeg == "v1beta" {
				path += "/openai"
			}
		}
		base := fmt.Sprintf("https://%s%s%s", in.Host, path, in.Trailing)
		got := EndpointURL(base, in.Suffix)

		trimmed := strings.TrimRight(base, "/")
		if in.VersionSeg != "" {
			return got == trimmed+in.Suffix
		}
		return got == trimmed+"/v1"+in.Suffix
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 200}); err != nil {
		t.Fatal(err)
	}
}
