// Package media owns the app-owned, content-addressed image store (ticket #66).
// Raw bytes stay on disk; SQLite keeps only metadata and canonical history
// keeps only a media ID. No byte is serialized into IPC.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

const (
	// MaxImageEdge is the long-edge limit at import. A larger image is
	// downscaled once and re-encoded before it is stored.
	MaxImageEdge = 2048
	// MaxImageBytes bounds a single import before any decoding happens.
	MaxImageBytes = 20 << 20
)

// Code is a stable, plain-language reason a file cannot be attached. The UI
// maps these codes to ID/EN copy instead of showing a provider error.
type Code string

const (
	CodeUnsupported Code = "image_unsupported"
	CodeTooLarge    Code = "image_too_large"
	CodeHEIC        Code = "image_heic"
)

// ErrNoStore means the shell has not configured a media store yet.
var ErrNoStore = errors.New("media store is not configured")

// Rejection is returned for a file that cannot be imported.
type Rejection struct {
	Code Code
}

func (r *Rejection) Error() string { return string(r.Code) }

// Sniff classifies a file by its leading bytes, never by its name.
func Sniff(header []byte) (string, error) {
	if len(header) >= 12 && string(header[4:8]) == "ftyp" {
		brand := string(header[8:12])
		switch brand {
		case "heic", "heix", "hevc", "hevx", "heim", "heis", "hevm", "hevs", "mif1", "msf1":
			return "", &Rejection{Code: CodeHEIC}
		}
	}
	mime := http.DetectContentType(header)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return mime, nil
	default:
		return "", &Rejection{Code: CodeUnsupported}
	}
}

// Store writes imported bytes under <dir>/<first two hash chars>/<hash> and
// mirrors their metadata into SQLite.
type Store struct {
	dir   string
	store *repositories.Store
}

func NewStore(dir string, store *repositories.Store) *Store {
	return &Store{dir: dir, store: store}
}

func (s *Store) path(id string) string {
	return filepath.Join(s.dir, id[:2], id)
}

// MediaBytes resolves an opaque media ID to the bytes and MIME type stored on
// disk. It is the model.MediaSource used by adapters (no bytes cross IPC).
func (s *Store) MediaBytes(id string) ([]byte, string, error) {
	if !validID(id) {
		return nil, "", domain.ErrNotFound
	}
	item, err := s.store.GetMediaItem(context.Background(), id)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, "", err
	}
	return data, item.MIME, nil
}

// Remove deletes the content-addressed bytes of one media item. The metadata
// row must be removed first; a hash still referenced by another conversation
// must never be passed here (ticket #76).
func (s *Store) Remove(id string) error {
	if !validID(id) {
		return domain.ErrNotFound
	}
	err := os.Remove(s.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) Get(ctx context.Context, id string) (domain.MediaItem, error) {
	item, err := s.store.GetMediaItem(ctx, id)
	if err != nil {
		return domain.MediaItem{}, err
	}
	return s.withDuration(ctx, *item)
}

// Import copies one file into the media store and records its metadata. A file
// whose long edge exceeds MaxImageEdge is downscaled once; GIFs keep only the
// first frame. Identical bytes are deduplicated by their content hash.
func (s *Store) Import(ctx context.Context, path, conversationID string) (domain.MediaItem, error) {
	info, err := os.Stat(path)
	if err != nil {
		return domain.MediaItem{}, err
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
	if info.Size() > MaxImageBytes {
		// Audio has its own larger cap and is sniffed below. Every other
		// oversized file is refused before any decode (ticket #66).
		if _, audioErr := SniffAudio(header[:n]); audioErr != nil {
			return domain.MediaItem{}, &Rejection{Code: CodeTooLarge}
		}
	}
	mime, sniffErr := Sniff(header[:n])
	if sniffErr != nil {
		// Ticket #71: audio takes the same content-addressed path but keeps its
		// original bytes; only images are decoded and resized below.
		audioMime, audioErr := SniffAudio(header[:n])
		if audioErr == nil {
			if info.Size() > MaxAudioBytes {
				return domain.MediaItem{}, &Rejection{Code: CodeAudioTooLarge}
			}
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return domain.MediaItem{}, err
			}
			raw, err := io.ReadAll(file)
			if err != nil {
				return domain.MediaItem{}, err
			}
			return s.importAudio(ctx, path, conversationID, raw, audioMime)
		}
		if looksAudioName(path) {
			return domain.MediaItem{}, &Rejection{Code: CodeAudioUnsupported}
		}
		return domain.MediaItem{}, sniffErr
	}
	if info.Size() > MaxImageBytes {
		return domain.MediaItem{}, &Rejection{Code: CodeTooLarge}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return domain.MediaItem{}, err
	}
	raw, err := io.ReadAll(file)
	if err != nil {
		return domain.MediaItem{}, err
	}
	img, err := decode(mime, bytes.NewReader(raw))
	if err != nil {
		return domain.MediaItem{}, &Rejection{Code: CodeUnsupported}
	}

	var encoded []byte
	outMIME := mime
	if mime == "image/gif" {
		// Only the first frame is imported; PNG keeps it lossless.
		encoded, err = pngBytes(img)
		outMIME = "image/png"
	} else if maxEdge(img) > MaxImageEdge {
		img = downscale(img)
		encoded, err = reencode(mime, img)
	} else {
		encoded = raw
	}
	if err != nil {
		return domain.MediaItem{}, err
	}

	sum := sha256.Sum256(encoded)
	hash := hex.EncodeToString(sum[:])
	if existing, err := s.store.GetMediaItemByHash(ctx, hash); err == nil {
		return *existing, nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.MediaItem{}, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path(hash)), 0o700); err != nil {
		return domain.MediaItem{}, err
	}
	if err := os.WriteFile(s.path(hash), encoded, 0o600); err != nil {
		return domain.MediaItem{}, err
	}
	item := domain.MediaItem{
		ID: hash, Hash: hash, Kind: "image", MIME: outMIME, Size: int64(len(encoded)),
		Width: img.Bounds().Dx(), Height: img.Bounds().Dy(),
		Name: filepath.Base(path), ConversationID: conversationID, CreatedAt: time.Now().UTC(),
	}
	if err := s.store.CreateMediaItem(ctx, &item); err != nil {
		_ = os.Remove(s.path(hash)) // clean up only what this import wrote
		return domain.MediaItem{}, err
	}
	return item, nil
}

func decode(mime string, r io.Reader) (image.Image, error) {
	switch mime {
	case "image/png":
		return png.Decode(r)
	case "image/jpeg":
		return jpeg.Decode(r)
	case "image/gif":
		return gif.Decode(r)
	case "image/webp":
		return webp.Decode(r)
	default:
		return nil, fmt.Errorf("unsupported image type %q", mime)
	}
}

func maxEdge(img image.Image) int {
	b := img.Bounds()
	if b.Dx() > b.Dy() {
		return b.Dx()
	}
	return b.Dy()
}

// downscale computes integer dimensions that keep the long edge at 2048 and
// never round a short edge to zero. x/image/draw is pure Go (CGO_ENABLED=0).
func downscale(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w >= h {
		h = max(1, h*MaxImageEdge/w)
		w = MaxImageEdge
	} else {
		w = max(1, w*MaxImageEdge/h)
		h = MaxImageEdge
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Over, nil)
	return out
}

func reencode(mime string, img image.Image) ([]byte, error) {
	if mime == "image/jpeg" {
		var buf bytes.Buffer
		err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
		return buf.Bytes(), err
	}
	return pngBytes(img)
}

func pngBytes(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}
