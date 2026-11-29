package anthropic_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
)

// anthropicImageMediaSource resolves one stored image to fixed bytes. The wire
// encoding must be a pure function of these bytes (ADR-0001 golden prefix).
type anthropicImageMediaSource struct {
	bytes []byte
	mime  string
}

func (s *anthropicImageMediaSource) MediaBytes(string) ([]byte, string, error) {
	return s.bytes, s.mime, nil
}

// anthropicImageRequest mirrors the neutral image block produced by
// context.Builder.Build: canonical history holds only the media ID and name.
func anthropicImageRequest(t *testing.T, media model.MediaSource) model.StreamRequest {
	t.Helper()
	image, err := json.Marshal(struct {
		Type    string `json:"type"`
		MediaID string `json:"mediaId"`
		Mime    string `json:"mime"`
		Name    string `json:"name"`
	}{Type: "image", MediaID: "media-1", Mime: "image/png", Name: "whiteboard.png"})
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{Type: "text", Text: "what is this?"})
	if err != nil {
		t.Fatal(err)
	}
	return model.StreamRequest{
		Model:          "claude-test",
		PromptCacheKey: anthropicCacheKey,
		Messages: []model.Message{
			{Role: "system", Content: "static system"},
			{Role: "user", Blocks: []json.RawMessage{image, text}},
		},
		Media: media,
	}
}

const (
	storedImageBytes = "stored-image-bytes"
	storedImageB64   = "c3RvcmVkLWltYWdlLWJ5dGVz" // base64 of storedImageBytes
	wantImageBlock   = `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + storedImageB64 + `"}}`
)

func TestImagePartBecomesBase64ImageSourceBlock(t *testing.T) {
	req := anthropicImageRequest(t, &anthropicImageMediaSource{bytes: []byte(storedImageBytes), mime: "image/png"})

	wire, err := anthropic.EncodeRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"model":"claude-test","max_tokens":1024,"stream":true,"session_id":"` + anthropicCacheKey + `",` +
		`"system":[{"type":"text","text":"static system","cache_control":{"type":"ephemeral","ttl":"1h"}}],` +
		`"messages":[{"role":"user","content":[` + wantImageBlock + `,` +
		`{"type":"text","text":"what is this?","cache_control":{"type":"ephemeral","ttl":"5m"}}]}]}`
	if string(wire) != want {
		t.Fatalf("request bytes mismatch\n got: %s\nwant: %s", wire, want)
	}

	second, err := anthropic.EncodeRequest(req)
	if err != nil || !bytes.Equal(wire, second) {
		t.Fatalf("image encoding is not deterministic: %v", err)
	}
	canonical, err := anthropic.CanonicalRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stripBreakpoints(wire), canonical) {
		t.Fatalf("breakpoints changed canonical bytes\nwire:      %s\ncanonical: %s", wire, canonical)
	}
	// The neutral media ID is a canonical-history reference, never wire bytes.
	if bytes.Contains(canonical, []byte("media-1")) || bytes.Contains(canonical, []byte("whiteboard.png")) {
		t.Fatalf("canonical request leaked the media reference: %s", canonical)
	}
}

func TestImageCanonicalPrefixExtendsAcrossTurns(t *testing.T) {
	first := anthropicImageRequest(t, &anthropicImageMediaSource{bytes: []byte(storedImageBytes), mime: "image/png"})
	second := first
	second.Messages = append(append([]model.Message(nil), first.Messages...),
		model.Message{Role: "assistant", Content: "I see a board."},
		model.Message{Role: "user", Content: "and now?"},
	)

	p1, err := anthropic.CanonicalRequest(first)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := anthropic.CanonicalRequest(second)
	if err != nil {
		t.Fatal(err)
	}
	stable := func(b []byte) []byte { return b[:len(b)-2] }
	if !bytes.HasPrefix(stable(p2), stable(p1)) {
		t.Fatalf("golden prefix broken with an image in turn 1\nturn 1: %s\nturn 2: %s", p1, p2)
	}
	if !bytes.Contains(p2, []byte(wantImageBlock)) {
		t.Fatalf("turn 2 did not replay the image source block: %s", p2)
	}
	if n := bytes.Count(p2, []byte(wantImageBlock)); n != 1 {
		t.Fatalf("image source block appeared %d times, want once: %s", n, p2)
	}
}

func TestImagePartWithoutStoredBytesFailsClosed(t *testing.T) {
	if _, err := anthropic.EncodeRequest(anthropicImageRequest(t, nil)); err == nil {
		t.Fatal("encoding an image without a media source must fail")
	}
}
