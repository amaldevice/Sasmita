package media_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newStore(t *testing.T) (*media.Store, *repositories.Store, string, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "conv-1", Title: "First"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "media")
	return media.NewStore(dir, store), store, dir, db
}

func writePNG(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportStoresBytesOutsideSQLiteAndRecordsMetadata(t *testing.T) {
	ctx := context.Background()
	mediaStore, store, dir, _ := newStore(t)
	path := filepath.Join(t.TempDir(), "photo.png")
	original := writePNG(t, path, 7, 5)

	item, err := mediaStore.Import(ctx, path, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(original)
	hash := hex.EncodeToString(sum[:])
	if item.ID != hash || item.Hash != hash {
		t.Fatalf("media ids = %q/%q, want sha256 %q", item.ID, item.Hash, hash)
	}
	if item.Kind != "image" || item.MIME != "image/png" || item.Name != "photo.png" || item.ConversationID != "conv-1" {
		t.Fatalf("metadata = %+v", item)
	}
	if item.Width != 7 || item.Height != 5 || item.Size != int64(len(original)) {
		t.Fatalf("size/dimensions = %d, %dx%d; want %d, 7x5", item.Size, item.Width, item.Height, len(original))
	}

	// The content-addressed store is beside the DB, never inside SQLite.
	storedPath := filepath.Join(dir, hash[:2], hash)
	onDisk, err := os.ReadFile(storedPath)
	if err != nil || !bytes.Equal(onDisk, original) {
		t.Fatalf("stored bytes at %s: %v; bytes differ from source", storedPath, err)
	}

	// A fresh Store over the same DB still resolves the media by ID.
	fresh := media.NewStore(dir, store)
	loaded, err := fresh.Get(ctx, item.ID)
	if err != nil || loaded.Name != "photo.png" || loaded.MIME != "image/png" {
		t.Fatalf("media after restart = %+v (err %v)", loaded, err)
	}
	bytesOut, mime, err := fresh.MediaBytes(item.ID)
	if err != nil || mime != "image/png" || !bytes.Equal(bytesOut, original) {
		t.Fatalf("MediaBytes = %d bytes, %q (err %v)", len(bytesOut), mime, err)
	}
}

func TestImportDownscalesOnceAndSniffsContentNotExtension(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	// A .jpg name containing a wide PNG: classification must use the bytes.
	path := filepath.Join(t.TempDir(), "mislabelled.jpg")
	original := writePNG(t, path, 3000, 1000)

	item, err := mediaStore.Import(ctx, path, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if item.MIME != "image/png" {
		t.Fatalf("MIME = %q, want image/png from sniffed content", item.MIME)
	}
	if item.Width != 2048 || item.Height != 682 {
		t.Fatalf("dimensions = %dx%d, want 2048x682", item.Width, item.Height)
	}
	stored, _, err := mediaStore.MediaBytes(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(stored, original) {
		t.Fatal("downscaled image was stored verbatim")
	}
	decoded, err := png.Decode(bytes.NewReader(stored))
	if err != nil || decoded.Bounds().Dx() != 2048 || decoded.Bounds().Dy() != 682 {
		t.Fatalf("stored image bounds = %v (err %v)", decoded, err)
	}
}

func TestImportConvertsGifFirstFrame(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	path := filepath.Join(t.TempDir(), "clip.gif")
	first := image.NewRGBA(image.Rect(0, 0, 4, 4))
	first.Set(0, 0, color.RGBA{R: 255, A: 255})
	second := image.NewRGBA(image.Rect(0, 0, 4, 4))
	second.Set(0, 0, color.RGBA{B: 255, A: 255})
	gifImage := &gif.GIF{Image: []*image.Paletted{mustPaletted(first), mustPaletted(second)}, Delay: []int{10, 10}}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, gifImage); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	item, err := mediaStore.Import(ctx, path, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	if item.MIME != "image/png" || item.Width != 4 || item.Height != 4 {
		t.Fatalf("GIF import = %+v, want first-frame PNG", item)
	}
	stored, _, err := mediaStore.MediaBytes(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(stored))
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := decoded.At(0, 0).RGBA()
	if r>>8 != 255 {
		t.Fatalf("first-frame pixel red = %d, want 255", r>>8)
	}
}

func mustPaletted(img image.Image) *image.Paletted {
	bounds := img.Bounds()
	p := image.NewPaletted(bounds, color.Palette{color.RGBA{}, color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}})
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			p.SetColorIndex(x, y, uint8(p.Palette.Index(img.At(x, y))))
		}
	}
	return p
}

func TestImportRefusesHeicUnsupportedAndOversized(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, dir, db := newStore(t)
	cases := []struct {
		name string
		data []byte
		want media.Code
	}{
		{"heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00heicmif1"), media.CodeHEIC},
		{"unsupported", []byte("%PDF-1.7\nnot an image"), media.CodeUnsupported},
		{"oversized", bytes.Repeat([]byte("x"), media.MaxImageBytes+1), media.CodeTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			if err := os.WriteFile(path, tc.data, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := mediaStore.Import(ctx, path, "conv-1")
			var rejection *media.Rejection
			if !errors.As(err, &rejection) || rejection.Code != tc.want {
				t.Fatalf("Import error = %v, want rejection %q", err, tc.want)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM media_items`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("media_items rows after refusal = %d (err %v)", count, err)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 0 {
				t.Fatalf("refused file left %d entries in media store", len(entries))
			}
		})
	}
}

func TestSniffRecognisesSupportedHeaders(t *testing.T) {
	headers := []struct {
		data []byte
		want string
	}{
		{[]byte("\x89PNG\r\n\x1a\n"), "image/png"},
		{[]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), "image/jpeg"},
		{[]byte("GIF89a\x01\x00\x01\x00"), "image/gif"},
		{[]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp"},
	}
	for _, tc := range headers {
		mime, err := media.Sniff(tc.data)
		if err != nil || mime != tc.want {
			t.Errorf("Sniff(%q) = %q (err %v), want %q", tc.data, mime, err, tc.want)
		}
	}
}

func TestServiceKeepsDocumentsOnPathFlow(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "photo.png")
	writePNG(t, pngPath, 5, 3)
	docPath := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(docPath, []byte("plain text notes"), 0o600); err != nil {
		t.Fatal(err)
	}

	items, err := media.NewService(mediaStore).ImportPaths(ctx, "conv-1", []string{docPath, pngPath})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("attachments = %+v, want two", items)
	}
	if items[0].Kind != "document" || items[0].ID != docPath || items[0].Path != docPath || items[0].MediaRef != "" {
		t.Fatalf("document attachment = %+v, want the path flow", items[0])
	}
	if items[1].Kind != "image" || items[1].MediaRef != "media://"+items[1].ID || items[1].Path != "" {
		t.Fatalf("image attachment = %+v, want an opaque media ID", items[1])
	}
}

func TestHandlerServesReadOnlyMediaByID(t *testing.T) {
	ctx := context.Background()
	mediaStore, _, _, _ := newStore(t)
	path := filepath.Join(t.TempDir(), "photo.png")
	original := writePNG(t, path, 3, 2)
	item, err := mediaStore.Import(ctx, path, "conv-1")
	if err != nil {
		t.Fatal(err)
	}
	handler := media.NewHandler(mediaStore)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, media.Scheme+"://"+item.ID+"/", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), original) {
		t.Fatalf("GET media = %d, %d bytes (err body %q)", rec.Code, rec.Body.Len(), rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", got)
	}

	for _, tc := range []struct {
		method, url string
		want        int
	}{
		{http.MethodPost, media.Scheme + "://" + item.ID + "/", http.StatusMethodNotAllowed},
		{http.MethodGet, media.Scheme + "://../etc/passwd/", http.StatusBadRequest},
		{http.MethodGet, media.Scheme + "://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/", http.StatusNotFound},
	} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.url, nil))
		if rec.Code != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.url, rec.Code, tc.want)
		}
	}
}
