package openai_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
)

type imageMediaSource struct {
	bytes []byte
	mime  string
	calls int
}

func (s *imageMediaSource) MediaBytes(id string) ([]byte, string, error) {
	s.calls++
	return s.bytes, s.mime, nil
}

func imageRequest(t *testing.T, media model.MediaSource) model.StreamRequest {
	t.Helper()
	part, err := json.Marshal(struct {
		Type    string `json:"type"`
		MediaID string `json:"mediaId"`
		Mime    string `json:"mime"`
		Name    string `json:"name"`
	}{Type: "image", MediaID: "media-1", Mime: "image/png", Name: "whiteboard.png"})
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(map[string]string{"type": "text", "text": "what is this?"})
	if err != nil {
		t.Fatal(err)
	}
	return model.StreamRequest{
		Model: "gpt-test",
		Messages: []model.Message{
			{Role: "system", Content: "system"},
			{Role: "user", Blocks: []json.RawMessage{part, text}},
		},
		Media: media,
	}
}

func TestImagePartBecomesDeterministicImageURLDataURL(t *testing.T) {
	source := &imageMediaSource{bytes: []byte("stored-image-bytes"), mime: "image/png"}
	req := imageRequest(t, source)

	first, err := openai.EncodeRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := openai.EncodeRequest(req)
	if err != nil || string(first) != string(second) {
		t.Fatalf("encoding is not deterministic: %v", err)
	}

	wantURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(source.bytes)
	if !strings.Contains(string(first), wantURL) {
		t.Fatalf("request did not carry image data URL:\n%s", first)
	}
	var body struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(first, &body); err != nil {
		t.Fatal(err)
	}
	user := body.Messages[len(body.Messages)-1]
	var content []struct {
		Type     string `json:"type"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(user.Content, &content); err != nil {
		t.Fatal(err)
	}
	if len(content) != 2 || content[0].Type != "image_url" || content[0].ImageURL.URL != wantURL || content[1].Text != "what is this?" {
		t.Fatalf("user content = %+v, want image_url then text", content)
	}
	// The text+image turn must not collapse into a single string content.
	if bytes, _ := user.Content.MarshalJSON(); string(bytes[0]) != "[" {
		t.Fatalf("multimodal content is not an array: %s", bytes)
	}
}

func TestImagePartWithoutStoredBytesFailsClosed(t *testing.T) {
	_, err := openai.EncodeRequest(imageRequest(t, nil))
	if err == nil {
		t.Fatal("encoding an image without a media source must fail")
	}
}

func TestStoredProviderBlocksReplayVerbatim(t *testing.T) {
	raw := json.RawMessage(`{"signature":"abc","type":"thinking","thinking":"keep me"}`)
	req := model.StreamRequest{
		Model:    "gpt-test",
		Messages: []model.Message{{Role: "assistant", Blocks: []json.RawMessage{raw}}},
	}
	body, err := openai.EncodeRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `{"signature":"abc","type":"thinking","thinking":"keep me"}`) {
		t.Fatalf("stored block was re-serialized:\n%s", body)
	}
}
