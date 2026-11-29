package openai

import (
	"encoding/base64"
	"encoding/json"

	"github.com/amaldevice/sasmita/internal/model"
)

// wireVideoPart is built at encode time from stored bytes, never stored in
// canonical history. OpenRouter and Gemini's OpenAI compatibility layer accept
// a video_url content part with a base64 data URL.
type wireVideoPart struct {
	Type     string `json:"type"`
	VideoURL struct {
		URL string `json:"url"`
	} `json:"video_url"`
}

func videoPart(data []byte, mime string) (json.RawMessage, error) {
	var part wireVideoPart
	part.Type = "video_url"
	part.VideoURL.URL = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	return model.MarshalDeterministic(part)
}
