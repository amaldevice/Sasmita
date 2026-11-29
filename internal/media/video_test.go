package media_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/media"
)

// The fixtures below are tiny, valid container headers. Reading a duration
// must never require decoding frames or re-encoding the file.

func mp4Box(kind string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[:4], uint32(len(out)))
	copy(out[4:8], kind)
	copy(out[8:], payload)
	return out
}

func mp4Fixture(timescale, duration uint32) []byte {
	mvhd := make([]byte, 20) // version 0: creation, modification, timescale, duration
	binary.BigEndian.PutUint32(mvhd[12:16], timescale)
	binary.BigEndian.PutUint32(mvhd[16:20], duration)
	ftyp := mp4Box("ftyp", append([]byte("isom"), []byte{0, 0, 0, 0, 'i', 's', 'o', 'm'}...))
	return append(ftyp, mp4Box("moov", mp4Box("mvhd", mvhd))...)
}

func ebmlElement(id []byte, payload []byte) []byte {
	out := append(append([]byte{}, id...), byte(0x80|len(payload)))
	return append(out, payload...)
}

func webmFixture(duration float64) []byte {
	header := ebmlElement([]byte{0x1A, 0x45, 0xDF, 0xA3}, []byte{0x9F})
	scale := []byte{0x0F, 0x42, 0x40} // 1_000_000 ns, the Matroska default
	dur := make([]byte, 8)
	binary.BigEndian.PutUint64(dur, math.Float64bits(duration))
	infoPayload := append(ebmlElement([]byte{0x2A, 0xD7, 0xB1}, scale), ebmlElement([]byte{0x44, 0x89}, dur)...)
	return append(header, ebmlElement([]byte{0x15, 0x49, 0xA9, 0x66}, infoPayload)...)
}

func writeVideo(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestVideoSniffUsesContainerBytesNotFileName(t *testing.T) {
	if mime, err := media.SniffVideo(mp4Fixture(1000, 12345)); err != nil || mime != "video/mp4" {
		t.Fatalf("MP4 sniff = %q, %v", mime, err)
	}
	if mime, err := media.SniffVideo(webmFixture(12.345)); err != nil || mime != "video/webm" {
		t.Fatalf("WebM sniff = %q, %v", mime, err)
	}
	if _, err := media.SniffVideo([]byte("not a video")); err == nil {
		t.Fatal("a non-video file must be rejected")
	}
	var rejection *media.Rejection
	if _, err := media.SniffVideo([]byte("not a video")); !errors.As(err, &rejection) {
		t.Fatalf("rejection = %v, want a typed media rejection", err)
	}
}

func TestVideoDurationReadsContainersWithoutFrameSampling(t *testing.T) {
	cases := []struct {
		name string
		mime string
		raw  []byte
		want float64
	}{
		{"mp4 timescale", "video/mp4", mp4Fixture(1000, 12345), 12.345},
		{"webm timestamp scale", "video/webm", webmFixture(12345), 12.345},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := media.VideoDuration(tc.mime, tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got-tc.want) > 0.001 {
				t.Fatalf("duration = %v, want %v", got, tc.want)
			}
		})
	}
}

// Seam 1 at the media store: the file lands in the content-addressed store
// byte-for-byte, with its duration in the repository, without a transcription
// or frame-extraction step.
func TestImportVideoStoresOriginalBytesAndDuration(t *testing.T) {
	ctx := context.Background()
	mediaStore, store, dir, _ := newStore(t)
	raw := mp4Fixture(1000, 12345)
	path := filepath.Join(t.TempDir(), "screen-recording.mp4")
	writeVideo(t, path, raw)

	item, err := mediaStore.ImportVideo(ctx, path, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if item.Kind != "video" || item.MIME != "video/mp4" || item.Name != "screen-recording.mp4" {
		t.Fatalf("metadata = %+v", item)
	}
	if math.Abs(item.DurationSeconds-12.345) > 0.001 {
		t.Fatalf("duration = %v, want 12.345", item.DurationSeconds)
	}
	stored, err := os.ReadFile(filepath.Join(dir, item.ID[:2], item.ID))
	if err != nil || !bytes.Equal(stored, raw) {
		t.Fatalf("stored bytes differ from the original: %v", err)
	}
	seconds, err := store.GetMediaDuration(ctx, item.ID)
	if err != nil || math.Abs(seconds-12.345) > 0.001 {
		t.Fatalf("stored duration = %v (err %v), want 12.345", seconds, err)
	}
	loaded, err := mediaStore.Get(ctx, item.ID)
	if err != nil || math.Abs(loaded.DurationSeconds-12.345) > 0.001 {
		t.Fatalf("loaded duration = %v (err %v), want 12.345", loaded.DurationSeconds, err)
	}
}

func TestImportVideoRefusesOversizedAndOtherFormats(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	big := filepath.Join(t.TempDir(), "big.mp4")
	writeVideo(t, big, append(mp4Fixture(1000, 1000), make([]byte, media.MaxVideoBytes)...))
	if _, err := mediaStore.ImportVideo(ctx, big, "conv-1"); err == nil {
		t.Fatal("a video over 20 MB must be refused")
	} else {
		var rejection *media.Rejection
		if !errors.As(err, &rejection) || rejection.Code != media.CodeVideoTooLarge {
			t.Fatalf("oversized rejection = %v, want %q", err, media.CodeVideoTooLarge)
		}
	}
	other := filepath.Join(t.TempDir(), "notes.txt")
	writeVideo(t, other, []byte("plain text"))
	if _, err := mediaStore.ImportVideo(ctx, other, "conv-1"); err == nil {
		t.Fatal("a non-video file must be refused")
	} else {
		var rejection *media.Rejection
		if !errors.As(err, &rejection) || rejection.Code != media.CodeVideoUnsupported {
			t.Fatalf("format rejection = %v, want %q", err, media.CodeVideoUnsupported)
		}
	}
}

func TestImportPathsRoutesPickedVideoToTheVideoStore(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	service := media.NewService(mediaStore)
	path := filepath.Join(t.TempDir(), "screen.webm")
	writeVideo(t, path, webmFixture(12345))

	items, err := service.ImportPaths(ctx, "conv-1", []string{path})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Kind != "video" || items[0].MIME != "video/webm" {
		t.Fatalf("attachments = %+v, want one video", items)
	}
	if math.Abs(items[0].DurationSeconds-12.345) > 0.001 {
		t.Fatalf("duration = %v, want 12.345", items[0].DurationSeconds)
	}
	if items[0].MediaRef != "media://"+items[0].ID {
		t.Fatalf("preview ref = %q", items[0].MediaRef)
	}
}
