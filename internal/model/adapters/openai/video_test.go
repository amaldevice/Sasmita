package openai_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
)

type videoMediaSource struct {
	calls int
}

func (s *videoMediaSource) MediaBytes(id string) ([]byte, string, error) {
	s.calls++
	return []byte("video"), "video/mp4", nil
}

func videoBlocks() []json.RawMessage {
	return []json.RawMessage{
		json.RawMessage(`{"type":"video","mediaId":"video-1","mime":"video/mp4","name":"clip.mp4"}`),
		json.RawMessage(`{"type":"text","text":"what happens?"}`),
	}
}

func videoRequest(messages []model.Message, media model.MediaSource) model.StreamRequest {
	return model.StreamRequest{
		Model: "gpt-test", PromptCacheKey: "videocachekey", Messages: messages, Media: media,
	}
}

// Golden wire bytes: OpenRouter and Gemini's compatibility layer accept a
// video_url content part whose url is a base64 data URL.
func TestVideoPartBecomesExactVideoURLDataURLRequest(t *testing.T) {
	req := videoRequest([]model.Message{
		{Role: "system", Content: "system"},
		{Role: "user", Blocks: videoBlocks()},
	}, &videoMediaSource{})
	got, err := openai.EncodeRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"model":"gpt-test","stream":true,"stream_options":{"include_usage":true},"prompt_cache_key":"videocachekey","messages":[{"role":"system","content":"system"},{"role":"user","content":[{"type":"video_url","video_url":{"url":"data:video/mp4;base64,dmlkZW8="}},{"type":"text","text":"what happens?"}]}]}`
	if string(got) != want {
		t.Fatalf("video request bytes mismatch\n got: %s\nwant: %s", got, want)
	}
	canonical, err := openai.CanonicalRequest(req)
	if err != nil || !bytes.Equal(canonical, got) {
		t.Fatalf("canonical = %s (err %v), wire = %s", canonical, err, got)
	}
}

func TestVideoInCanonicalHistoryKeepsGoldenPrefixAcrossTurns(t *testing.T) {
	turn1 := []model.Message{
		{Role: "system", Content: "system"},
		{Role: "user", Blocks: videoBlocks()},
	}
	turn2 := append(append([]model.Message{}, turn1...),
		model.Message{Role: "assistant", Content: "a clip of a screen"},
		model.Message{Role: "user", Content: "and now?"},
	)
	source := &videoMediaSource{}
	first, err := openai.CanonicalRequest(videoRequest(turn1, source))
	if err != nil {
		t.Fatal(err)
	}
	second, err := openai.CanonicalRequest(videoRequest(turn2, source))
	if err != nil {
		t.Fatal(err)
	}
	stable := func(b []byte) []byte { return b[:len(b)-2] }
	if !bytes.HasPrefix(stable(second), stable(first)) {
		t.Fatalf("golden prefix broken with a video in turn 1\nturn 1: %s\nturn 2: %s", first, second)
	}
	if !bytes.Contains(second, []byte(`"type":"video_url"`)) {
		t.Fatalf("turn 2 lost the video part: %s", second)
	}
}

func TestVideoPartWithoutStoredBytesFailsClosed(t *testing.T) {
	_, err := openai.EncodeRequest(videoRequest([]model.Message{
		{Role: "user", Blocks: videoBlocks()},
	}, nil))
	if err == nil {
		t.Fatal("encoding a video without a media source must fail")
	}
}
