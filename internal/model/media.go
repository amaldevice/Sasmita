package model

// MediaSource resolves an opaque media ID to the bytes and MIME type stored in
// the app-owned media store. Bytes cross this port only on the way to an
// adapter's wire encoding, never through SQLite or IPC.
type MediaSource interface {
	MediaBytes(id string) ([]byte, string, error)
}
