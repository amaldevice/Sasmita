package openai_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
)

// Seam: /v1/models metadata decides capability states. A reported modality
// list is authoritative; absent metadata stays unknown, and no state is ever
// inferred from a model's name (TAD §9.1).
func TestListModelsReadsInputModalitiesWithoutGuessing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[
			{"id":"multimodal","architecture":{"input_modalities":["text","image","audio","video"]}},
			{"id":"top-level","input_modalities":["text","image"]},
			{"id":"text-only","architecture":{"input_modalities":["text"]}},
			{"id":"no-metadata"},
			{"id":"legacy-vision","supports_vision":true,"architecture":{"input_modalities":["text"]}}
		]}`)
	}))
	defer srv.Close()

	listed, err := (openai.Adapter{BaseURL: srv.URL}).ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]model.ModelInfo, len(listed))
	for _, info := range listed {
		byID[info.ID] = info
	}
	cases := []struct {
		id                   string
		vision, audio, video model.CapabilityState
	}{
		{"multimodal", model.CapabilitySupported, model.CapabilitySupported, model.CapabilitySupported},
		{"top-level", model.CapabilitySupported, model.CapabilityUnsupported, model.CapabilityUnsupported},
		{"text-only", model.CapabilityUnsupported, model.CapabilityUnsupported, model.CapabilityUnsupported},
		{"no-metadata", model.CapabilityUnknown, model.CapabilityUnknown, model.CapabilityUnknown},
		{"legacy-vision", model.CapabilitySupported, model.CapabilityUnsupported, model.CapabilityUnsupported},
	}
	for _, tc := range cases {
		info, ok := byID[tc.id]
		if !ok {
			t.Fatalf("model %q missing from list %+v", tc.id, listed)
		}
		caps := info.Capabilities
		if caps.Vision != tc.vision || caps.AudioInput != tc.audio || caps.VideoInput != tc.video {
			t.Errorf("%s capabilities = %+v, want vision=%s audio=%s video=%s",
				tc.id, caps, tc.vision, tc.audio, tc.video)
		}
	}
}
