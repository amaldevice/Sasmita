package media_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
)

// wavFixture is a one-second-per-unit, 8 kHz mono PCM WAV. The data chunk is
// silent: duration is derived from the header, never from playing the file.
func wavFixture(t *testing.T, seconds int) []byte {
	t.Helper()
	const rate = 8000
	dataSize := rate * seconds
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate)) // byte rate
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))    // block align
	_ = binary.Write(&buf, binary.LittleEndian, uint16(8))    // bits per sample
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))
	return buf.Bytes()
}

// mp3Fixture is a constant-bitrate MPEG-1 Layer III stream: 10 frames of
// 1152 samples at 44.1 kHz. No transcoding happens in the media store.
func mp3Fixture(t *testing.T, frames int) []byte {
	t.Helper()
	frame := make([]byte, 417) // 144 * 128000 / 44100
	frame[0], frame[1], frame[2], frame[3] = 0xFF, 0xFB, 0x90, 0x00
	return bytes.Repeat(frame, frames)
}

func writeAudioFixture(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Ticket #71: WAV and MP3 enter the content-addressed store byte-for-byte,
// with a duration recorded in the metadata row and readable after a restart.
func TestImportAudioStoresRawBytesAndDuration(t *testing.T) {
	ctx := context.Background()
	mediaStore, store, dir, _ := newStore(t)
	wav := wavFixture(t, 3)
	mp3 := mp3Fixture(t, 10)
	cases := []struct {
		name     string
		data     []byte
		mime     string
		duration float64
	}{
		{"voice.wav", wav, "audio/wav", 3},
		{"memo.mp3", mp3, "audio/mpeg", float64(10*1152) / 44100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeAudioFixture(t, t.TempDir(), tc.name, tc.data)
			item, err := mediaStore.Import(ctx, path, "conv-1")
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(tc.data)
			hash := hex.EncodeToString(sum[:])
			if item.ID != hash || item.Hash != hash {
				t.Fatalf("audio ids = %q/%q, want sha256 %q", item.ID, item.Hash, hash)
			}
			if item.Kind != "audio" || item.MIME != tc.mime || item.Name != tc.name || item.ConversationID != "conv-1" {
				t.Fatalf("audio metadata = %+v", item)
			}
			if item.Size != int64(len(tc.data)) {
				t.Fatalf("audio size = %d, want %d", item.Size, len(tc.data))
			}
			if math.Abs(item.DurationSeconds-tc.duration) > 0.02 {
				t.Fatalf("duration = %v, want %v", item.DurationSeconds, tc.duration)
			}

			// Stored bytes are the original bytes: no transcoding at import.
			stored, err := os.ReadFile(filepath.Join(dir, hash[:2], hash))
			if err != nil || !bytes.Equal(stored, tc.data) {
				t.Fatalf("stored audio bytes differ from source (err %v)", err)
			}
			fresh := media.NewStore(dir, store)
			loaded, err := fresh.Get(ctx, item.ID)
			if err != nil || loaded.Kind != "audio" || math.Abs(loaded.DurationSeconds-tc.duration) > 0.02 {
				t.Fatalf("audio after restart = %+v (err %v)", loaded, err)
			}
			bytesOut, mime, err := fresh.MediaBytes(item.ID)
			if err != nil || mime != tc.mime || !bytes.Equal(bytesOut, tc.data) {
				t.Fatalf("MediaBytes = %d bytes, %q (err %v)", len(bytesOut), mime, err)
			}
		})
	}
}

// Ticket #71: files over 25 MB and other audio formats are refused with a
// stable plain-language code, leaving no metadata row and no stored bytes.
func TestImportAudioRefusesOversizedAndOtherFormats(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, dir, db := newStore(t)
	path := t.TempDir()
	cases := []struct {
		name string
		data []byte
		want media.Code
	}{
		{"oversized.mp3", bytes.Repeat([]byte{0xFF, 0xFB, 0x90, 0x00}, (media.MaxAudioBytes/4)+1), media.CodeAudioTooLarge},
		{"voice.flac", append([]byte("fLaC"), bytes.Repeat([]byte{0x00}, 64)...), media.CodeAudioUnsupported},
		{"voice.wav", []byte("this is not a wave file"), media.CodeAudioUnsupported},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := writeAudioFixture(t, path, tc.name, tc.data)
			_, err := mediaStore.Import(ctx, p, "conv-1")
			var rejection *media.Rejection
			if !errors.As(err, &rejection) || rejection.Code != tc.want {
				t.Fatalf("Import error = %v, want rejection %q", err, tc.want)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM media_items`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("media_items after refusal = %d (err %v)", count, err)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 0 {
				t.Fatalf("refused audio left %d entries in the media store", len(entries))
			}
		})
	}
}

// Ticket #71: the picker path returns an audio attachment with an opaque media
// route and the recorded duration; documents keep their existing path flow.
func TestServiceImportsAudioAsTypedAttachment(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	dir := t.TempDir()
	audioPath := writeAudioFixture(t, dir, "voice.wav", wavFixture(t, 2))
	docPath := writeAudioFixture(t, dir, "notes.txt", []byte("plain text"))

	items, err := media.NewService(mediaStore).ImportPaths(ctx, "conv-1", []string{audioPath, docPath})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("attachments = %+v, want two", items)
	}
	if items[0].Kind != "audio" || items[0].MediaRef != media.Scheme+"://"+items[0].ID || items[0].Path != "" {
		t.Fatalf("audio attachment = %+v, want an opaque media ID", items[0])
	}
	if math.Abs(items[0].DurationSeconds-2) > 0.02 {
		t.Fatalf("audio attachment duration = %v, want 2", items[0].DurationSeconds)
	}
	if items[1].Kind != "document" || items[1].ID != docPath || items[1].MediaRef != "" {
		t.Fatalf("document attachment = %+v, want the path flow", items[1])
	}
}

// Ticket #71: the app-owned media route serves raw audio bytes with the right
// MIME type; the renderer never receives base64 audio in the DOM.
func TestHandlerServesAudioByID(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	original := mp3Fixture(t, 4)
	path := writeAudioFixture(t, t.TempDir(), "memo.mp3", original)
	item, err := mediaStore.Import(ctx, path, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	media.NewHandler(mediaStore).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, media.Scheme+"://"+item.ID+"/", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), original) {
		t.Fatalf("GET audio = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if got := rec.Header().Get("Content-Type"); got != "audio/mpeg" {
		t.Fatalf("Content-Type = %q, want audio/mpeg", got)
	}
}

// Ticket #71: duration travels through the repository, not just the importer.
func TestRepositoryStoresAndReadsDuration(t *testing.T) {
	ctx := context.Background()
	_, store, _, _ := newStore(t)
	item := &domain.MediaItem{
		ID: "duration-item", Hash: "duration-hash", Kind: "audio", MIME: "audio/wav",
		Size: 123, DurationSeconds: 12.5, Name: "voice.wav",
		ConversationID: "conv-1", CreatedAt: time.Now().UTC(),
	}
	if err := store.CreateMediaItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetMediaItem(ctx, item.ID)
	if err != nil || math.Abs(loaded.DurationSeconds-12.5) > 0.001 {
		t.Fatalf("duration after repository round trip = %+v (err %v)", loaded, err)
	}
}
