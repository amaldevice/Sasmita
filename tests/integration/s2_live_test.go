//go:build live

package integration_test

// S2 live cache gate (docs/spike-plan.md): a 30-turn conversation through the
// real application service and OpenAI-compatible adapter against a live
// provider. Gate: >=80% of input tokens served from cache from turn 3.
//
// Paid API calls. Run explicitly:
//
//	SASMITA_S2_BASE_URL=https://api.orvix.id/v1 SASMITA_S2_KEY_ENV=ORVIX_API_KEY \
//	SASMITA_S2_MODEL=orvix/deepseek-v4.1-flash \
//	go test -tags live -run TestS2LiveCacheHit -count=1 -v -timeout 30m ./tests/integration/

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Realistic follow-ups on one topic, so history grows the way a user's does.
var s2Questions = []string{
	"Jelaskan alur training neural network secara singkat.",
	"Apa itu forward pass?",
	"Bagaimana loss dihitung untuk klasifikasi?",
	"Apa beda cross-entropy dan mean squared error?",
	"Jelaskan backpropagation dengan analogi sederhana.",
	"Apa peran learning rate?",
	"Apa yang terjadi kalau learning rate terlalu besar?",
	"Apa itu optimizer Adam?",
	"Bandingkan Adam dengan SGD biasa.",
	"Apa itu batch dan mini-batch?",
	"Apa itu epoch?",
	"Bagaimana tahu model mulai overfitting?",
	"Apa itu data validasi?",
	"Jelaskan early stopping.",
	"Apa itu regularisasi L2?",
	"Apa itu dropout?",
	"Kenapa normalisasi input penting?",
	"Apa itu batch normalization?",
	"Apa itu vanishing gradient?",
	"Bagaimana ReLU membantu vanishing gradient?",
	"Apa beda ReLU dan GELU?",
	"Apa itu inisialisasi bobot?",
	"Jelaskan transfer learning.",
	"Kapan fine-tuning lebih baik daripada training dari nol?",
	"Apa itu learning rate schedule?",
	"Apa itu warmup?",
	"Bagaimana memilih ukuran batch?",
	"Apa hubungan ukuran batch dan learning rate?",
	"Ringkas semua langkah training tadi dalam lima poin.",
	"Apa satu kesalahan paling umum pemula saat training?",
}

func TestS2LiveCacheHit(t *testing.T) {
	baseURL := os.Getenv("SASMITA_S2_BASE_URL")
	modelRef := os.Getenv("SASMITA_S2_MODEL")
	key := os.Getenv(os.Getenv("SASMITA_S2_KEY_ENV"))
	if baseURL == "" || modelRef == "" || key == "" {
		t.Skip("set SASMITA_S2_BASE_URL, SASMITA_S2_MODEL and SASMITA_S2_KEY_ENV")
	}
	turns := len(s2Questions)
	if n, err := strconv.Atoi(os.Getenv("SASMITA_S2_TURNS")); err == nil && n > 0 && n < turns {
		turns = n
	}

	ctx := context.Background()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "s2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	// Same shape as the shell's production config: built-in tools on, so the
	// frozen tool list is part of the cached prefix.
	svc := appsvc.New(store, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: baseURL, APIKey: key, ProviderID: "s2"},
		DefaultModel: modelRef,
		EnableTools:  true,
		ArtifactsDir: filepath.Join(dir, "artifacts"),
	})
	conv, err := svc.CreateConversation(ctx, "", "S2 live", "chat")
	if err != nil {
		t.Fatal(err)
	}

	var gateInput, gateRead int64
	t.Logf("%-5s %8s %8s %8s %7s  %s", "turn", "input", "cached", "output", "hit", "status")
	for i := range turns {
		h, err := svc.StartRun(ctx, domain.StartRunRequest{ConversationID: conv.ID, Text: s2Questions[i], ModelRef: modelRef})
		if err != nil {
			t.Fatalf("turn %d: %v", i+1, err)
		}
		status := liveDrain(t, h)
		usage, err := store.ListUsage(ctx, h.RunID)
		if err != nil {
			t.Fatal(err)
		}
		var in, read, out int64
		for _, u := range usage {
			in += u.InputTokens
			read += u.CacheReadTokens
			out += u.OutputTokens
		}
		hit := 0.0
		if in > 0 {
			hit = float64(read) / float64(in)
		}
		t.Logf("%-5d %8d %8d %8d %6.1f%%  %s", i+1, in, read, out, hit*100, status)
		if status != domain.EventRunCompleted {
			t.Fatalf("turn %d ended with %s", i+1, status)
		}
		if i+1 >= 3 {
			gateInput += in
			gateRead += read
		}
	}
	if gateInput == 0 {
		t.Fatal("provider reported no input tokens")
	}
	rate := float64(gateRead) / float64(gateInput)
	t.Logf("turns 3-%d: %d of %d input tokens from cache = %.1f%% (gate >= 80%%)", turns, gateRead, gateInput, rate*100)
	if rate < 0.80 {
		t.Errorf("cache hit %.1f%% is below the 80%% gate", rate*100)
	}
}

// liveDrain waits for a terminal event with a live-provider deadline.
func liveDrain(t *testing.T, h *appsvc.RunHandle) string {
	t.Helper()
	deadline := time.After(3 * time.Minute)
	last := ""
	for {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				return last
			}
			if domain.IsImportantEvent(ev.Type) {
				last = ev.Type
				if ev.Type == domain.EventRunFailed {
					t.Logf("run failed: %s", json.RawMessage(ev.Payload))
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for run %s", h.RunID)
		}
	}
}
