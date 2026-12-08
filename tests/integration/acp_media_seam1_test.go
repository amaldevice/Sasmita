package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	omniflowacp "github.com/Omniflow-id/Omniflow-ACP/pkg/acp"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model"
	acpwrap "github.com/amaldevice/sasmita/internal/model/adapters/acp"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// acpRawHistory returns canonical history carrying OpenAI/Anthropic wire
// payloads plus image/audio/video parts, as stored before a provider switch.
func acpRawHistory() []domain.Message {
	return []domain.Message{{
		Role: domain.RoleUser,
		Content: []domain.ContentPart{
			{Type: "text", Text: "summarize"},
			{
				Type: "text", Text: "ha",
				Raw: json.RawMessage(`{"type":"thinking","text":"ha"}`),
			},
			{
				Type: "tool_use",
				Raw:  json.RawMessage(`{"type":"tool_use","id":"c1","name":"search","input":{},"signature":"sig"}`),
			},
			{Type: "image", MediaID: "img-1", MIME: "image/png", Name: "board.png"},
			{Type: "audio", MediaID: "aud-1", MIME: "audio/wav", Name: "note.wav"},
			{Type: "video", MediaID: "vid-1", MIME: "video/mp4", Name: "clip.mp4"},
		},
	}}
}

// Seam 1: switching to acp drops every Raw wire payload, keeps text and
// images intact, and degrades audio/video to one-line notes — without
// modifying canonical history.
func TestSeam1ACPSwitchStripsRawAndDegradesMedia(t *testing.T) {
	history := acpRawHistory()
	imageOnly := func(kind string) bool { return kind == "image" }
	view := modes.ActiveHistory(history, modes.Mode{}, domain.ProviderACP, imageOnly)
	if len(view) != 1 {
		t.Fatalf("view has %d messages, want 1", len(view))
	}
	for _, part := range view[0].Content {
		if len(part.Raw) > 0 {
			t.Fatalf("raw block leaked to acp active context: %s", string(part.Raw))
		}
	}
	var texts []string
	var sawImage bool
	for _, part := range view[0].Content {
		switch part.Type {
		case "text":
			texts = append(texts, part.Text)
		case "image":
			sawImage = true
		default:
			t.Fatalf("unexpected part type %q in acp view", part.Type)
		}
	}
	joined := strings.Join(texts, "\n")
	if !strings.Contains(joined, "summarize") {
		t.Fatalf("text lost in switch: %q", joined)
	}
	if strings.Contains(joined, "ha") && strings.Contains(joined, "thinking") {
		t.Fatalf("reasoning leaked as text: %q", joined)
	}
	for _, want := range []string{"audio", "note.wav", "video", "clip.mp4"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("media note missing %q: %q", want, joined)
		}
	}
	if strings.Contains(joined, "not supported by this model") == false {
		t.Fatalf("degraded notes must name the limitation: %q", joined)
	}
	if !sawImage {
		t.Fatal("image must survive the switch to acp")
	}
	if len(history[0].Content) != 6 {
		t.Fatalf("canonical history was mutated: %+v", history[0].Content)
	}
}

// mapMediaSource is a fake MediaSource keyed by media ID.
type mapMediaSource struct {
	files map[string]struct {
		data []byte
		mime string
	}
}

func (m mapMediaSource) MediaBytes(id string) ([]byte, string, error) {
	f, ok := m.files[id]
	if !ok {
		return nil, "", errors.New("unknown media " + id)
	}
	return f.data, f.mime, nil
}

func acpBlock(t *testing.T, typ, mediaID, mime string) json.RawMessage {
	t.Helper()
	raw, err := model.MarshalDeterministic(struct {
		Type    string
		MediaID string
		Mime    string
		Name    string
	}{Type: typ, MediaID: mediaID, Mime: mime, Name: mediaID + ".png"})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// imageCaptureStub records the Images request like an acp-stdio backend that
// reads its image files during the turn.
type imageCaptureStub struct {
	transport     omniflowacp.Transport
	images        []string
	missingDuring []string
	contents      map[string][]byte
}

func (s *imageCaptureStub) Name() string { return "stub-images" }

func (s *imageCaptureStub) Capabilities() omniflowacp.Capabilities {
	return omniflowacp.Capabilities{Transport: s.transport, SupportsToolApproval: s.transport == omniflowacp.TransportACPStdio}
}

func (s *imageCaptureStub) Doctor(ctx context.Context) omniflowacp.HealthStatus {
	return omniflowacp.HealthStatus{Adapter: s.Name(), Available: true}
}

func (s *imageCaptureStub) InitSession(_ context.Context, opts omniflowacp.SessionOptions) (*omniflowacp.Session, error) {
	return &omniflowacp.Session{ID: "sess-img", Adapter: s.Name(), WorkDir: opts.WorkDir, Model: opts.Model}, nil
}

func (s *imageCaptureStub) SendPrompt(_ context.Context, sess *omniflowacp.Session, req omniflowacp.Request) (<-chan omniflowacp.Event, error) {
	s.images = append([]string(nil), req.Images...)
	for _, p := range req.Images {
		data, err := os.ReadFile(p)
		if err != nil {
			s.missingDuring = append(s.missingDuring, p)
			continue
		}
		if s.contents == nil {
			s.contents = map[string][]byte{}
		}
		s.contents[p] = data
	}
	ch := make(chan omniflowacp.Event, 2)
	ch <- omniflowacp.Event{Type: omniflowacp.EventMessageDelta, SessionID: sess.ID, Text: "seen"}
	ch <- omniflowacp.Event{Type: omniflowacp.EventSessionCompleted, SessionID: sess.ID}
	close(ch)
	return ch, nil
}

func (s *imageCaptureStub) Cancel(_ context.Context, _ string) error { return nil }

func (s *imageCaptureStub) CloseSession(_ context.Context, _ string) error { return nil }

// Seam 1: acp-stdio runs resolve final-turn images into temp files passed via
// Request.Images; the files carry the exact bytes and are deleted after the
// prompt finishes. Earlier-turn images are never forwarded.
func TestSeam1ACPStdioForwardsFinalImagesAndCleansUp(t *testing.T) {
	ctx := context.Background()
	stub := &imageCaptureStub{transport: omniflowacp.TransportACPStdio}
	a := acpwrap.NewWithInner(stub, "")
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d}
	src := mapMediaSource{files: map[string]struct {
		data []byte
		mime string
	}{"img-final": {data: png, mime: "image/png"}}}
	err := a.Stream(ctx, model.StreamRequest{
		Messages: []model.Message{
			{Role: "user", Content: "first", Blocks: []json.RawMessage{acpBlock(t, "image", "img-early", "image/png")}},
			{Role: "user", Content: "look", Blocks: []json.RawMessage{acpBlock(t, "image", "img-final", "image/png")}},
		},
		Media: src,
	}, func(model.StreamEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(stub.images) != 1 {
		t.Fatalf("images = %v, want exactly the final-turn image", stub.images)
	}
	if !strings.HasSuffix(stub.images[0], ".png") {
		t.Fatalf("image path %q must carry the png extension", stub.images[0])
	}
	if len(stub.missingDuring) > 0 {
		t.Fatalf("images unreadable during SendPrompt: %v", stub.missingDuring)
	}
	if got := stub.contents[stub.images[0]]; string(got) != string(png) {
		t.Fatal("temp file bytes do not match the media store")
	}
	if _, err := os.Stat(stub.images[0]); !os.IsNotExist(err) {
		t.Fatalf("temp image %q was not deleted", stub.images[0])
	}
}

// Seam 1: cli transports never receive image files, even with image parts.
func TestSeam1ACPCLINeverForwardsImages(t *testing.T) {
	ctx := context.Background()
	stub := &imageCaptureStub{transport: omniflowacp.TransportCLI}
	a := acpwrap.NewWithInner(stub, "")
	src := mapMediaSource{files: map[string]struct {
		data []byte
		mime string
	}{"img-1": {data: []byte{1, 2, 3}, mime: "image/png"}}}
	err := a.Stream(ctx, model.StreamRequest{
		Messages: []model.Message{
			{Role: "user", Content: "look", Blocks: []json.RawMessage{acpBlock(t, "image", "img-1", "image/png")}},
		},
		Media: src,
	}, func(model.StreamEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(stub.images) != 0 {
		t.Fatalf("cli images = %v, want none", stub.images)
	}
}

// Seam 1: image parts with no media source fail closed instead of silently
// dropping user data.
func TestSeam1ACPImagesWithoutMediaFailClosed(t *testing.T) {
	ctx := context.Background()
	stub := &imageCaptureStub{transport: omniflowacp.TransportACPStdio}
	a := acpwrap.NewWithInner(stub, "")
	err := a.Stream(ctx, model.StreamRequest{
		Messages: []model.Message{
			{Role: "user", Content: "look", Blocks: []json.RawMessage{acpBlock(t, "image", "img-1", "image/png")}},
		},
	}, func(model.StreamEvent) {})
	if err == nil {
		t.Fatal("expected an error when images have no media source")
	}
}

// Seam 1: when no scratch directory can be created, Stream fails closed
// instead of running the agent in an unknown directory.
func TestSeam1ACPScratchFailureFailsClosed(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", blocker)
	a := acpwrap.NewWithInner(&recordingCLIStub{}, "")
	err := a.Stream(context.Background(), model.StreamRequest{
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	}, func(model.StreamEvent) {})
	if err == nil {
		t.Fatal("expected an error when no scratch directory can be created")
	}
}

// Seam 1: an acp run carrying media records no egress event (local
// subscription agent, no base URL) in the stream or in storage.
func TestSeam1ACPRunWithMediaOmitsEgress(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	conv := &domain.Conversation{ID: "conv-acp-media", ProjectID: "p1", Title: "ACP media", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	imagePath := filepath.Join(dir, "board.png")
	writeSeamPNG(t, imagePath)
	item, err := mediaStore.Import(ctx, imagePath, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	providers := appsvc.NewProviderService(store, appsvc.ProviderServiceConfig{
		Secrets: &memorySecrets{values: map[string]string{}}, Now: func() time.Time { return now }, NewAdapter: mockACPFactory(t),
	})
	svc := appsvc.New(store, appsvc.Config{
		Provider: openai.Adapter{BaseURL: "http://unused.test", ProviderID: "default"},
		Media:    mediaStore, DefaultModel: "mock-fast", NewID: newIDGenerator(),
	})
	svc.SetProviderResolver(providers.AdapterFor)
	profile, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP mock", ACPAdapter: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	handle, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "what is this?", ModelRef: "mock-fast",
		ModeID: "chat", ProviderID: profile.ID, MediaIDs: []string{item.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, handle)
	if last := events[len(events)-1].Type; last != domain.EventRunCompleted {
		t.Fatalf("terminal event = %q, want completed", last)
	}
	for _, ev := range events {
		if ev.Type == domain.EventRunEgress {
			t.Fatalf("streamed egress event for a local acp run: %+v", ev)
		}
	}
	stored, err := store.ListRunEvents(ctx, handle.RunID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range stored {
		if ev.Type == domain.EventRunEgress {
			t.Fatalf("persisted egress event for a local acp run: %+v", ev)
		}
	}
}
