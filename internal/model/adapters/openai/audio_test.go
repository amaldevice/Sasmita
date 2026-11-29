package openai_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
)

type audioMediaSource struct {
	data []byte
	mime string
}

func (s *audioMediaSource) MediaBytes(string) ([]byte, string, error) {
	return s.data, s.mime, nil
}

func audioTurnRequest(t *testing.T, source model.MediaSource, turnTwo bool) model.StreamRequest {
	t.Helper()
	audioPart, err := json.Marshal(struct {
		Type    string `json:"type"`
		MediaID string `json:"mediaId"`
		Mime    string `json:"mime"`
		Name    string `json:"name"`
	}{Type: "audio", MediaID: "media-audio-1", Mime: "audio/mpeg", Name: "voice-note.mp3"})
	if err != nil {
		t.Fatal(err)
	}
	textPart, err := json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{Type: "text", Text: "what was said?"})
	if err != nil {
		t.Fatal(err)
	}
	messages := []model.Message{
		{Role: "system", Content: "transcribe"},
		{Role: "user", Blocks: []json.RawMessage{audioPart, textPart}},
	}
	if turnTwo {
		messages = append(messages,
			model.Message{Role: "assistant", Content: "It was a greeting."},
			model.Message{Role: "user", Content: "and then?"},
		)
	}
	return model.StreamRequest{Model: "gpt-audio", Messages: messages, Media: source}
}

// Ticket #71: an audio part becomes an exact OpenAI-compatible input_audio
// object. The golden bytes also prove the text part is kept alongside it.
func TestAudioGoldenRequest(t *testing.T) {
	source := &audioMediaSource{data: []byte("voice-bytes"), mime: "audio/mpeg"}
	body, err := openai.EncodeRequest(audioTurnRequest(t, source, false))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"model":"gpt-audio","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"system","content":"transcribe"},{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"dm9pY2UtYnl0ZXM=","format":"mp3"}},{"type":"text","text":"what was said?"}]}]}`
	if string(body) != want {
		t.Fatalf("audio request\ngot:  %s\nwant: %s", body, want)
	}
	if canonical, err := openai.CanonicalRequest(audioTurnRequest(t, source, false)); err != nil || !bytes.Equal(body, canonical) {
		t.Fatalf("canonical request differs from wire request (err %v)", err)
	}
}

// Ticket #71: an imported clip does not break ADR-0001. Turn 2 extends the
// exact canonical prefix of the text+audio turn, including the base64 payload.
func TestAudioTurnTwoKeepsCanonicalPrefix(t *testing.T) {
	source := &audioMediaSource{data: []byte("voice-bytes"), mime: "audio/mpeg"}
	first, second := openai.StableRequestPrefix(audioTurnRequest(t, source, false)), openai.StableRequestPrefix(audioTurnRequest(t, source, true))
	if len(first) == 0 || !bytes.HasPrefix(second, first) {
		t.Fatalf("canonical prefix broken with audio\nturn 1: %s\nturn 2: %s", first, second)
	}
	if !bytes.Contains(second, []byte(`"format":"mp3"`)) {
		t.Fatalf("turn 2 lost the audio part: %s", second)
	}
}

func TestAudioFormatWavAndFailClosedOnUnknownFormat(t *testing.T) {
	wav := &audioMediaSource{data: []byte("wave-bytes"), mime: "audio/wav"}
	body, err := openai.EncodeRequest(audioTurnRequest(t, wav, false))
	if err != nil || !bytes.Contains(body, []byte(`"format":"wav"`)) {
		t.Fatalf("WAV audio request = %s (err %v), want format wav", body, err)
	}
	_, err = openai.EncodeRequest(audioTurnRequest(t, &audioMediaSource{data: []byte("x"), mime: "audio/flac"}, false))
	if err == nil {
		t.Fatal("an unsupported audio format must fail closed instead of sending an empty format")
	}
}
