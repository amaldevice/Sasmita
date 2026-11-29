package anthropic_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
)

// The Anthropic-compatible adapter has no native audio or video input. It
// reports both as unsupported so the send gate can refuse before a request,
// while still reading image support from provider metadata (ticket #68).
func TestListModelsReportsAudioAndVideoUnsupported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"claude-vision","supports_vision":true},{"id":"claude-plain"}]}`)
	}))
	defer srv.Close()

	listed, err := (anthropic.Adapter{BaseURL: srv.URL}).ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("models = %+v", listed)
	}
	if listed[0].Capabilities.Vision != model.CapabilitySupported {
		t.Fatalf("vision = %s, want supported from metadata", listed[0].Capabilities.Vision)
	}
	if listed[1].Capabilities.Vision != model.CapabilityUnknown {
		t.Fatalf("vision = %s, want unknown", listed[1].Capabilities.Vision)
	}
	for _, info := range listed {
		if info.Capabilities.AudioInput != model.CapabilityUnsupported ||
			info.Capabilities.VideoInput != model.CapabilityUnsupported {
			t.Errorf("%s capabilities = %+v, want audio and video unsupported", info.ID, info.Capabilities)
		}
	}
}
