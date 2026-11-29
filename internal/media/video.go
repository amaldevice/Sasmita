package media

// Video import (ticket #72). Container headers are read for their declared
// duration; no frame is decoded, sampled or transcoded. Bytes are stored
// exactly as picked, beside artifacts, addressed by their SHA-256.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
)

// MaxVideoBytes bounds one import before any bytes are stored.
const MaxVideoBytes = 20 << 20

const (
	CodeVideoUnsupported Code = "video_unsupported"
	CodeVideoTooLarge    Code = "video_too_large"
)

var errNoDuration = errors.New("no duration in container header")

// SniffVideo classifies MP4 and WebM by leading bytes, never by file name.
// HEIC is already rejected by Sniff and is not a video.
func SniffVideo(header []byte) (string, error) {
	if len(header) >= 12 && string(header[4:8]) == "ftyp" {
		return "video/mp4", nil
	}
	if len(header) >= 4 && bytes.Equal(header[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		return "video/webm", nil
	}
	return "", &Rejection{Code: CodeVideoUnsupported}
}

// VideoDuration reads the duration declared by an MP4 mvhd box or a WebM Info
// element. It never decodes media data.
func VideoDuration(mime string, raw []byte) (float64, error) {
	switch mime {
	case "video/mp4":
		return mp4Duration(raw)
	case "video/webm":
		return webmDuration(raw)
	default:
		return 0, &Rejection{Code: CodeVideoUnsupported}
	}
}

func mp4Duration(raw []byte) (float64, error) {
	moov, ok := mp4Box(raw, "moov")
	if !ok {
		return 0, errNoDuration
	}
	mvhd, ok := mp4Box(moov, "mvhd")
	if !ok || len(mvhd) < 4 {
		return 0, errNoDuration
	}
	var timescale, duration uint64
	switch mvhd[0] {
	case 0:
		if len(mvhd) < 20 {
			return 0, errNoDuration
		}
		timescale = uint64(binary.BigEndian.Uint32(mvhd[12:16]))
		duration = uint64(binary.BigEndian.Uint32(mvhd[16:20]))
	case 1:
		if len(mvhd) < 32 {
			return 0, errNoDuration
		}
		timescale = uint64(binary.BigEndian.Uint32(mvhd[20:24]))
		duration = binary.BigEndian.Uint64(mvhd[24:32])
	default:
		return 0, errNoDuration
	}
	if timescale == 0 {
		return 0, errNoDuration
	}
	return float64(duration) / float64(timescale), nil
}

func mp4Box(data []byte, kind string) ([]byte, bool) {
	for len(data) >= 8 {
		size := int(binary.BigEndian.Uint32(data[:4]))
		if size < 8 || size > len(data) {
			return nil, false
		}
		if string(data[4:8]) == kind {
			return data[8:size], true
		}
		data = data[size:]
	}
	return nil, false
}

func webmDuration(raw []byte) (float64, error) {
	info, ok := ebmlElement(raw, []byte{0x15, 0x49, 0xa9, 0x66})
	if !ok {
		return 0, errNoDuration
	}
	scale := uint64(1_000_000) // Matroska TimestampScale default (ns)
	if payload, ok := ebmlElement(info, []byte{0x2a, 0xd7, 0xb1}); ok {
		if n := len(payload); n > 0 && n <= 8 {
			value := uint64(0)
			for _, b := range payload {
				value = value<<8 | uint64(b)
			}
			if value == 0 {
				value = 1_000_000
			}
			scale = value
		}
	}
	payload, ok := ebmlElement(info, []byte{0x44, 0x89})
	if !ok {
		return 0, errNoDuration
	}
	var units float64
	switch len(payload) {
	case 4:
		units = float64(math.Float32frombits(binary.BigEndian.Uint32(payload)))
	case 8:
		units = math.Float64frombits(binary.BigEndian.Uint64(payload))
	default:
		return 0, errNoDuration
	}
	return units * float64(scale) / 1e9, nil
}

// ebmlElement finds the first element with the given ID and returns its payload.
func ebmlElement(data, id []byte) ([]byte, bool) {
	for i := 0; i+len(id) <= len(data); i++ {
		if !bytes.Equal(data[i:i+len(id)], id) {
			continue
		}
		at := i + len(id)
		if at >= len(data) {
			return nil, false
		}
		first := data[at]
		width := 1
		for mask := byte(0x80); mask&first == 0; mask >>= 1 {
			width++
		}
		if width > 8 || at+width > len(data) {
			return nil, false
		}
		size := uint64(first & (0xff >> uint(width)))
		for j := 1; j < width; j++ {
			size = size<<8 | uint64(data[at+j])
		}
		start := at + width
		if size > uint64(len(data)-start) {
			return nil, false
		}
		return data[start : start+int(size)], true
	}
	return nil, false
}

// ImportVideo copies one MP4/WebM into the media store unchanged and records
// the container-reported duration. Identical bytes deduplicate by hash.
func (s *Store) ImportVideo(ctx context.Context, path, conversationID string) (domain.MediaItem, error) {
	info, err := os.Stat(path)
	if err != nil {
		return domain.MediaItem{}, err
	}
	if info.Size() > MaxVideoBytes {
		return domain.MediaItem{}, &Rejection{Code: CodeVideoTooLarge}
	}
	file, err := os.Open(path)
	if err != nil {
		return domain.MediaItem{}, err
	}
	defer file.Close()
	var header [512]byte
	n, err := io.ReadFull(file, header[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return domain.MediaItem{}, err
	}
	mime, err := SniffVideo(header[:n])
	if err != nil {
		return domain.MediaItem{}, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return domain.MediaItem{}, err
	}
	raw, err := io.ReadAll(file)
	if err != nil {
		return domain.MediaItem{}, err
	}
	seconds, err := VideoDuration(mime, raw)
	if err != nil {
		return domain.MediaItem{}, &Rejection{Code: CodeVideoUnsupported}
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if existing, err := s.store.GetMediaItemByHash(ctx, hash); err == nil {
		if err := s.store.SetMediaDuration(ctx, hash, seconds); err != nil {
			return domain.MediaItem{}, err
		}
		existing.DurationSeconds = seconds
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
		ID: hash, Hash: hash, Kind: "video", MIME: mime, Size: int64(len(raw)),
		Name: filepath.Base(path), ConversationID: conversationID,
		CreatedAt: time.Now().UTC(), DurationSeconds: seconds,
	}
	if err := s.store.CreateMediaItem(ctx, &item); err != nil {
		_ = os.Remove(s.path(hash)) // clean up only what this import wrote
		return domain.MediaItem{}, err
	}
	if err := s.store.SetMediaDuration(ctx, hash, seconds); err != nil {
		return domain.MediaItem{}, fmt.Errorf("record video duration: %w", err)
	}
	return item, nil
}

// withDuration fills the duration of a video item when read back from SQLite.
func (s *Store) withDuration(ctx context.Context, item domain.MediaItem) (domain.MediaItem, error) {
	if item.Kind != "video" {
		return item, nil
	}
	seconds, err := s.store.GetMediaDuration(ctx, item.ID)
	if err != nil {
		return domain.MediaItem{}, err
	}
	item.DurationSeconds = seconds
	return item, nil
}
