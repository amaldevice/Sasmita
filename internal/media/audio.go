package media

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
)

// Ticket #71: voice memos use the same content-addressed store as images. The
// original bytes are written verbatim — no decoding, no transcoding — and only
// the duration is added to the metadata row. Video (#72) shares this column.
const MaxAudioBytes = 25 << 20

const (
	CodeAudioUnsupported Code = "audio_unsupported"
	CodeAudioTooLarge    Code = "audio_too_large"
)

var errAudioFormat = errors.New("unsupported audio container")

var (
	mpeg1Layer3Bitrates = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpeg2Layer3Bitrates = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
)

// SniffAudio classifies audio by its leading bytes, never by its file name.
// WAV is a RIFF/WAVE container; MP3 starts with an ID3 tag or an MPEG frame
// sync. Anything else is a plain-language rejection, not a guessed MIME type.
func SniffAudio(header []byte) (string, error) {
	if len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WAVE" {
		return "audio/wav", nil
	}
	if len(header) >= 3 && string(header[:3]) == "ID3" {
		return "audio/mpeg", nil
	}
	if len(header) >= 2 && header[0] == 0xFF && header[1]&0xE0 == 0xE0 {
		return "audio/mpeg", nil
	}
	return "", &Rejection{Code: CodeAudioUnsupported}
}

// looksAudioName lets a named-but-unsupported audio file (FLAC, M4A, OGG…)
// get an audio-specific refusal instead of silently becoming a document path.
func looksAudioName(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".wave", ".mp3", ".mpeg", ".flac", ".m4a", ".aac", ".ogg", ".opus", ".aiff", ".aif":
		return true
	default:
		return false
	}
}

// importAudio mirrors the image import's content-addressing without touching
// its decode/resize path: the raw bytes are the stored bytes.
func (s *Store) importAudio(ctx context.Context, path, conversationID string, raw []byte, mime string) (domain.MediaItem, error) {
	if len(raw) > MaxAudioBytes {
		return domain.MediaItem{}, &Rejection{Code: CodeAudioTooLarge}
	}
	duration, err := audioDuration(mime, raw)
	if err != nil {
		return domain.MediaItem{}, &Rejection{Code: CodeAudioUnsupported}
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if existing, err := s.store.GetMediaItemByHash(ctx, hash); err == nil {
		return *existing, nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.MediaItem{}, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path(hash)), 0o700); err != nil {
		return domain.MediaItem{}, err
	}
	if err := os.WriteFile(s.path(hash), raw, 0o600); err != nil {
		return domain.MediaItem{}, err
	}
	item := domain.MediaItem{
		ID: hash, Hash: hash, Kind: "audio", MIME: mime, Size: int64(len(raw)),
		DurationSeconds: duration, Name: filepath.Base(path),
		ConversationID: conversationID, CreatedAt: time.Now().UTC(),
	}
	if err := s.store.CreateMediaItem(ctx, &item); err != nil {
		_ = os.Remove(s.path(hash)) // clean up only what this import wrote
		return domain.MediaItem{}, err
	}
	return item, nil
}

func audioDuration(mime string, data []byte) (float64, error) {
	switch strings.ToLower(mime) {
	case "audio/wav", "audio/x-wav", "audio/wave", "audio/vnd.wave":
		return wavDuration(data)
	case "audio/mpeg", "audio/mp3":
		return mp3Duration(data)
	default:
		return 0, errAudioFormat
	}
}

// wavDuration reads the fmt/data chunks. byteRate (or sampleRate × blockAlign)
// makes the duration independent of how the samples were encoded.
func wavDuration(data []byte) (float64, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return 0, errAudioFormat
	}
	pos := 12
	var byteRate, dataBytes int64
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		declared := int64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		bodyStart := pos + 8
		available := int64(len(data) - bodyStart)
		if available < 0 {
			break
		}
		size := declared
		if size > available {
			size = available
		}
		body := data[bodyStart : bodyStart+int(size)]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return 0, errAudioFormat
			}
			channels := int64(binary.LittleEndian.Uint16(body[2:4]))
			sampleRate := int64(binary.LittleEndian.Uint32(body[4:8]))
			rate := int64(binary.LittleEndian.Uint32(body[8:12]))
			if rate == 0 {
				align := int64(binary.LittleEndian.Uint16(body[12:14]))
				bits := int64(binary.LittleEndian.Uint16(body[14:16]))
				if align == 0 {
					align = channels * bits / 8
				}
				rate = sampleRate * align
			}
			if rate > 0 {
				byteRate = rate
			}
		case "data":
			dataBytes = size
		}
		// RIFF pads chunks to an even byte boundary.
		advance := declared + declared%2
		if advance <= 0 || int64(bodyStart)+advance > int64(len(data)) {
			break
		}
		pos = bodyStart + int(advance)
	}
	if byteRate <= 0 || dataBytes <= 0 {
		return 0, errAudioFormat
	}
	return float64(dataBytes) / float64(byteRate), nil
}

// mp3Duration counts MPEG Layer III frames (skipping an ID3v2 tag and any
// trailing junk). It is an estimate for VBR files, but never changes a byte.
func mp3Duration(data []byte) (float64, error) {
	offset := 0
	if len(data) >= 10 && string(data[:3]) == "ID3" && data[3] != 0xFF && data[4] != 0xFF {
		tagSize := int64(data[6])<<21 | int64(data[7])<<14 | int64(data[8])<<7 | int64(data[9])
		offset = 10 + int(tagSize)
		if offset >= len(data) {
			return 0, errAudioFormat
		}
	}
	var seconds float64
	frames := 0
	for i := offset; i+4 < len(data); {
		b1, b2 := data[i+1], data[i+2]
		if data[i] != 0xFF || b1&0xE0 != 0xE0 {
			i++
			continue
		}
		version := (b1 >> 3) & 0x03
		layer := (b1 >> 1) & 0x03
		bitrateIndex := (b2 >> 4) & 0x0F
		rateIndex := (b2 >> 2) & 0x03
		padding := int64((b2 >> 1) & 0x01)
		if version == 1 || layer != 1 || bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 {
			i++
			continue
		}
		var bitrates [16]int
		var sampleRates [3]int
		var samples int
		switch version {
		case 3: // MPEG-1 Layer III
			bitrates, sampleRates, samples = mpeg1Layer3Bitrates, [3]int{44100, 48000, 32000}, 1152
		case 2: // MPEG-2 Layer III
			bitrates, sampleRates, samples = mpeg2Layer3Bitrates, [3]int{22050, 24000, 16000}, 576
		case 0: // MPEG-2.5 Layer III
			bitrates, sampleRates, samples = mpeg2Layer3Bitrates, [3]int{11025, 12000, 8000}, 576
		default:
			i++
			continue
		}
		sampleRate := sampleRates[rateIndex]
		bitrate := int64(bitrates[bitrateIndex]) * 1000
		frameLen := int64(samples/8)*bitrate/int64(sampleRate) + padding
		if frameLen <= 4 || i+int(frameLen) > len(data) {
			i++
			continue
		}
		seconds += float64(samples) / float64(sampleRate)
		frames++
		i += int(frameLen)
	}
	if frames == 0 {
		return 0, errAudioFormat
	}
	return seconds, nil
}
