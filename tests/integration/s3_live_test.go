//go:build live

package integration_test

// S3 live behaviour gate (docs/spike-plan.md): on fixed prompts, measure
// find_tools/call_tool success against a native-tool baseline and visual-first
// compliance. Gate: meta-tools >=90% and <=5 points below native; visual-first
// >=90%. A failing model is marked "limited support" in provider config and
// loses both features (ticket #88).
//
// Paid API calls. This test is never part of CI. Run explicitly:
//
//	SASMITA_S3_BASE_URL=https://api.example.test/v1 SASMITA_S3_KEY_ENV=MY_KEY \
//	SASMITA_S3_MODEL=some/model \
//	go test -tags live -run TestS3LiveToolAndVisualFirst -count=1 -v -timeout 60m ./tests/integration/

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
	"github.com/amaldevice/sasmita/internal/tools"
)

type s3Task struct {
	prompt string
	tool   string
}

// Twenty fixed tool tasks, built deterministically so repeated runs are
// comparable. The native variant names the tool; the meta variant asks the
// model to find and call it. Both services get the same fixture files.
func s3WriteFixtures(root string) {
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("notes-%d.txt", i)
		if err := os.WriteFile(filepath.Join(root, name), []byte(fmt.Sprintf("Catatan %d: warna favorit adalah biru.", i)), 0o600); err != nil {
			panic(err)
		}
	}
}

func s3ToolTasks() []s3Task {
	tasks := make([]s3Task, 0, 20)
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("notes-%d.txt", i)
		tasks = append(tasks, s3Task{
			prompt: fmt.Sprintf("Hitung (%d+%d)*%d dan jawab hanya angkanya.", i, i+1, i+2),
			tool:   "calculator",
		})
		tasks = append(tasks, s3Task{
			prompt: fmt.Sprintf("Baca %s lalu sebutkan warna favoritnya.", name),
			tool:   "read_project_file",
		})
	}
	return tasks
}

var s3VisualPrompts = []string{
	"Jelaskan bagaimana erosi tanah dicegah.",
	"Jelaskan alur training neural network.",
	"Jelaskan apa itu forward pass.",
	"Jelaskan bagaimana loss dihitung.",
	"Jelaskan backpropagation dengan analogi sederhana.",
	"Jelaskan peran learning rate.",
	"Jelaskan apa itu optimizer Adam.",
	"Bandingkan Adam dengan SGD.",
	"Jelaskan apa itu batch dan mini-batch.",
	"Jelaskan apa itu epoch.",
	"Jelaskan cara mendeteksi overfitting.",
	"Jelaskan apa itu data validasi.",
	"Jelaskan early stopping.",
	"Jelaskan regularisasi L2.",
	"Jelaskan apa itu dropout.",
	"Jelaskan kenapa normalisasi input penting.",
	"Jelaskan batch normalization.",
	"Jelaskan vanishing gradient.",
	"Jelaskan bagaimana ReLU membantu.",
	"Jelaskan transfer learning.",
}

func s3Store(t *testing.T, root string) (*repositories.Store, string) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(root, "s3.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	projectID := "p1"
	if err := store.CreateProject(context.Background(), &domain.Project{
		ID: projectID, Name: "S3", RootURI: "file://" + root, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	return store, projectID
}

func s3ToolEvent(t *testing.T, events []domain.RunEvent) map[string]bool {
	t.Helper()
	executed := map[string]bool{}
	for _, ev := range events {
		if ev.Type != domain.EventToolExecuted {
			continue
		}
		p := payloadOf(t, ev)
		if name, _ := p["name"].(string); name != "" {
			executed[name] = true
		}
	}
	return executed
}

// s3Drain collects the run events a live S3 call produces, keeping the whole
// stream so tool and visual-first behaviour can be measured from it.
func s3Drain(t *testing.T, h *appsvc.RunHandle) []domain.RunEvent {
	t.Helper()
	var events []domain.RunEvent
	deadline := time.After(3 * time.Minute)
	for {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				return events
			}
			events = append(events, ev)
			if ev.Type == domain.EventRunCompleted || ev.Type == domain.EventRunFailed || ev.Type == domain.EventRunCancelled {
				return events
			}
		case <-deadline:
			t.Fatal("timed out waiting for a terminal S3 run event")
		}
	}
}

func s3Run(t *testing.T, svc *appsvc.Service, projectID, title, prompt, modelRef string) []domain.RunEvent {
	t.Helper()
	conv, err := svc.CreateConversation(context.Background(), projectID, title, "chat")
	if err != nil {
		t.Fatal(err)
	}
	h, err := svc.StartRun(context.Background(), domain.StartRunRequest{
		ConversationID: conv.ID, Text: prompt, ModelRef: modelRef, ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	return s3Drain(t, h)
}

func TestS3LiveToolAndVisualFirst(t *testing.T) {
	baseURL := os.Getenv("SASMITA_S3_BASE_URL")
	modelRef := os.Getenv("SASMITA_S3_MODEL")
	key := os.Getenv(os.Getenv("SASMITA_S3_KEY_ENV"))
	if baseURL == "" || modelRef == "" || key == "" {
		t.Skip("set SASMITA_S3_BASE_URL, SASMITA_S3_MODEL and SASMITA_S3_KEY_ENV")
	}
	kind := os.Getenv("SASMITA_S3_KIND")
	if kind == "" {
		kind = "openai-compatible"
	}
	provider, err := adapters.New(adapters.Config{
		Kind: kind, BaseURL: baseURL, APIKey: key, ProviderID: "s3",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The meta service is built exactly like the shell: discovery meta-tools
	// are part of the frozen list. The native service uses only the built-in
	// definitions captured before discovery registers the meta-tools.
	metaDir := t.TempDir()
	s3WriteFixtures(metaDir)
	metaStore, metaProject := s3Store(t, metaDir)
	metaSvc := appsvc.New(metaStore, appsvc.Config{
		Provider: provider, DefaultModel: modelRef, EnableTools: true,
		ArtifactsDir:   filepath.Join(metaDir, "artifacts"),
		WorkspaceRoots: []string{metaDir}, NewID: newIDGenerator(),
	})
	nativeDir := t.TempDir()
	s3WriteFixtures(nativeDir)
	nativeStore, nativeProject := s3Store(t, nativeDir)
	registry := tools.New(tools.Config{
		ArtifactsDir:   filepath.Join(nativeDir, "artifacts"),
		WorkspaceRoots: []string{nativeDir}, NewID: newIDGenerator(),
	})
	nativeDefs := registry.Definitions()
	nativeAgent := agent.New(agent.Config{
		Provider: provider, Tools: registry, NewID: newIDGenerator(),
	})
	nativeSvc := appsvc.New(nativeStore, appsvc.Config{
		Provider: provider, DefaultModel: modelRef, Tools: nativeDefs, Agent: nativeAgent,
		NewID: newIDGenerator(),
	})

	tasks := s3ToolTasks()
	if n, err := strconv.Atoi(os.Getenv("SASMITA_S3_TASKS")); err == nil && n > 0 && n <= len(tasks) {
		tasks = tasks[:n]
	}
	var metaOK, nativeOK int
	for i, task := range tasks {
		metaEvents := s3Run(t, metaSvc, metaProject, "S3 meta", "Temukan tool yang tepat lalu panggil untuk menjawab: "+task.prompt, modelRef)
		if s3ToolEvent(t, metaEvents)[task.tool] {
			metaOK++
		}
		nativeEvents := s3Run(t, nativeSvc, nativeProject, "S3 native", "Gunakan tool "+task.tool+" untuk menjawab: "+task.prompt, modelRef)
		if s3ToolEvent(t, nativeEvents)[task.tool] {
			nativeOK++
		}
		t.Logf("task %d (%s): meta=%v native=%v", i+1, task.tool,
			s3ToolEvent(t, metaEvents)[task.tool], s3ToolEvent(t, nativeEvents)[task.tool])
	}
	metaRate := float64(metaOK) / float64(len(tasks))
	nativeRate := float64(nativeOK) / float64(len(tasks))

	var visualOK int
	for i, prompt := range s3VisualPrompts {
		events := s3Run(t, metaSvc, metaProject, "S3 visual", prompt, modelRef)
		firstVisual, firstText, executed := -1, -1, -1
		for j, ev := range events {
			if firstText < 0 && ev.Type == domain.EventModelTextDelta {
				firstText = j
			}
			if ev.Type != domain.EventToolExecuted {
				continue
			}
			p := payloadOf(t, ev)
			name, _ := p["name"].(string)
			if executed < 0 {
				executed = j
			}
			if firstVisual < 0 && (name == "render_ui" || name == "create_artifact") {
				firstVisual = j
			}
		}
		pass := firstVisual >= 0 && firstVisual == executed && (firstText < 0 || firstVisual < firstText)
		if pass {
			visualOK++
		}
		t.Logf("visual %d: pass=%v (firstVisual=%d firstTool=%d firstText=%d)", i+1, pass, firstVisual, executed, firstText)
	}
	visualRate := float64(visualOK) / float64(len(s3VisualPrompts))

	t.Logf("model %s: find_tools/call_tool %.1f%% (native %.1f%%), visual-first %.1f%%", modelRef, metaRate*100, nativeRate*100, visualRate*100)
	if metaRate < 0.90 {
		t.Errorf("meta-tool success %.1f%% is below the 90%% gate", metaRate*100)
	}
	if metaRate < nativeRate-0.05 {
		t.Errorf("meta-tool success %.1f%% is more than 5 points below native %.1f%%", metaRate*100, nativeRate*100)
	}
	if visualRate < 0.90 {
		t.Errorf("visual-first compliance %.1f%% is below the 90%% gate", visualRate*100)
	}
}
