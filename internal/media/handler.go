package media

import (
	"context"
	"net/http"
	"regexp"
	"strconv"

	"github.com/amaldevice/sasmita/internal/domain"
)

// Scheme is the app-owned, read-only route previews load from. The WebView
// addresses media by ID; it never receives the full image as base64.
const Scheme = "media"

var mediaIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validID(id string) bool { return mediaIDPattern.MatchString(id) }

// Handler serves media://<id>/ responses. Every branch reads stored bytes and
// writes an HTTP response; there is no write path through this route.
type Handler struct {
	Store *Store
}

func NewHandler(store *Store) http.Handler { return &Handler{Store: store} }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "media:// is read-only", http.StatusMethodNotAllowed)
		return
	}
	if h.Store == nil {
		http.Error(w, "media store is not configured", http.StatusServiceUnavailable)
		return
	}
	id := r.URL.Host
	if !validID(id) || (r.URL.Path != "" && r.URL.Path != "/") {
		http.Error(w, "invalid media id", http.StatusBadRequest)
		return
	}
	item, err := h.Store.store.GetMediaItem(context.Background(), id)
	if err != nil {
		if err == domain.ErrNotFound {
			http.Error(w, "media not found", http.StatusNotFound)
		} else {
			http.Error(w, "media unavailable", http.StatusInternalServerError)
		}
		return
	}
	data, _, err := h.Store.MediaBytes(id)
	if err != nil {
		http.Error(w, "media unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", item.MIME)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
}
