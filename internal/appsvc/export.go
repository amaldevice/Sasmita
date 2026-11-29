package appsvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
)

// ConversationExport is the JSON-safe result of one export. All paths are
// absolute; the Markdown itself only uses relative links so the folder can be
// moved or shared without rewriting it.
type ConversationExport struct {
	ConversationID string `json:"conversationId"`
	Path           string `json:"path"`
	MarkdownPath   string `json:"markdownPath"`
	MediaCount     int    `json:"mediaCount"`
	ArtifactCount  int    `json:"artifactCount"`
}

// ExportConversation writes a Markdown view of the canonical history plus the
// media and artifacts it references into destDir. Nothing is deleted or
// rewritten: an export is a plain read of existing, immutable data (TAD §13).
func (s *Service) ExportConversation(ctx context.Context, conversationID, destDir string) (*ConversationExport, error) {
	if conversationID == "" || destDir == "" {
		return nil, domain.ErrInvalidArgument
	}
	conv, err := s.store.GetConversation(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	messages, err := s.store.ListMessages(ctx, conversationID, 0)
	if err != nil {
		return nil, err
	}

	mediaIDs := collectMediaIDs(messages)
	if stored, err := s.store.ListMediaItems(ctx, conversationID); err == nil {
		for _, item := range stored {
			mediaIDs[item.ID] = true
		}
	} else {
		return nil, err
	}
	artifactIDs, err := s.exportedArtifactIDs(ctx, messages, conversationID)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return nil, err
	}
	mediaLinks, err := s.copyMedia(ctx, mediaIDs, destDir)
	if err != nil {
		return nil, err
	}
	artifactLinks, err := s.copyArtifacts(ctx, artifactIDs, destDir)
	if err != nil {
		return nil, err
	}

	markdown := renderConversationMarkdown(conv.Title, conv.ActiveModeID, conv.CreatedAt, s.cfg.Now(), messages, mediaLinks, artifactLinks)
	markdownPath := filepath.Join(destDir, "conversation.md")
	if err := os.WriteFile(markdownPath, []byte(markdown), 0o600); err != nil {
		return nil, err
	}
	return &ConversationExport{
		ConversationID: conversationID, Path: destDir, MarkdownPath: markdownPath,
		MediaCount: len(mediaLinks), ArtifactCount: len(artifactLinks),
	}, nil
}

func collectMediaIDs(messages []domain.Message) map[string]bool {
	ids := make(map[string]bool)
	for _, m := range messages {
		for _, part := range m.Content {
			if part.Type == "image" && part.MediaID != "" {
				ids[part.MediaID] = true
			}
		}
	}
	return ids
}

// exportedArtifactIDs resolves artifact references from canonical history and
// the run stream to stable IDs. Artifacts are project-scoped in SQLite, so a
// conversation export cannot rely on a conversation foreign key: it follows
// the references the conversation actually produced instead.
func (s *Service) exportedArtifactIDs(ctx context.Context, messages []domain.Message, conversationID string) (map[string]bool, error) {
	refs := make(map[string]bool)
	for _, m := range messages {
		for _, part := range m.Content {
			if len(part.Raw) == 0 {
				continue
			}
			var value any
			if err := json.Unmarshal(part.Raw, &value); err != nil {
				continue // a malformed raw part must not break an export
			}
			collectArtifactRefs(value, refs)
		}
	}
	runs, err := s.store.ListRuns(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		events, err := s.store.ListRunEvents(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			var value any
			if err := json.Unmarshal(event.Payload, &value); err != nil {
				continue
			}
			collectArtifactRefs(value, refs)
		}
	}
	tasks, err := s.store.ListGenerationTasks(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	for _, task := range tasks {
		for _, id := range task.ArtifactIDs {
			addArtifactID(strings.TrimPrefix(id, "export:"), refs)
		}
		for _, section := range task.Sections {
			addArtifactID(section.ArtifactID, refs)
		}
	}
	return refs, nil
}

// collectArtifactRefs walks a JSON payload looking for artifact:// URLs and the
// artifactId / artifactRef fields carried by tool and generation events.
func collectArtifactRefs(value any, out map[string]bool) {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if (key == "artifactId" || key == "artifactRef") && child != nil {
				if str, ok := child.(string); ok {
					addArtifactID(str, out)
				}
			}
			collectArtifactRefs(child, out)
		}
	case []any:
		for _, child := range v {
			collectArtifactRefs(child, out)
		}
	case string:
		if strings.HasPrefix(v, artifacts.Scheme+"://") {
			addArtifactID(v, out)
		}
	}
}

func addArtifactID(ref string, out map[string]bool) {
	id := strings.TrimPrefix(ref, artifacts.Scheme+"://")
	if i := strings.IndexAny(id, "/#?"); i >= 0 {
		id = id[:i]
	}
	if safeID(id) {
		out[id] = true
	}
}

// safeID keeps generated links inside the export folder; IDs are opaque but
// appear in persisted payloads, which are untrusted data.
func safeID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func (s *Service) copyMedia(ctx context.Context, ids map[string]bool, destDir string) (map[string]string, error) {
	links := make(map[string]string)
	if len(ids) == 0 || s.cfg.Media == nil {
		return links, nil
	}
	ordered := make([]string, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	for _, id := range ordered {
		item, err := s.cfg.Media.Get(ctx, id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				continue
			}
			return nil, err
		}
		data, mime, err := s.cfg.Media.MediaBytes(id)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				continue
			}
			return nil, err
		}
		name := id + mediaExtension(mime)
		if err := writeExportFile(destDir, filepath.Join("media", name), data); err != nil {
			return nil, err
		}
		links[id] = "media/" + name
	}
	return links, nil
}

func mediaExtension(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".bin"
	}
}

func (s *Service) copyArtifacts(ctx context.Context, ids map[string]bool, destDir string) (map[string]string, error) {
	links := make(map[string]string)
	if len(ids) == 0 || s.cfg.Artifacts == nil {
		return links, nil
	}
	ordered := make([]string, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	for _, id := range ordered {
		a, err := s.cfg.Artifacts.Open(ctx, id)
		if err != nil {
			if errors.Is(err, artifacts.ErrNotFound) || errors.Is(err, artifacts.ErrInvalidID) {
				continue
			}
			return nil, err
		}
		base := filepath.Join("artifacts", id)
		for _, v := range a.Versions {
			name := "v" + strconv.Itoa(v.Number)
			if err := writeExportFile(destDir, filepath.Join(base, name+".source"), []byte(v.Source)); err != nil {
				return nil, err
			}
			if err := writeExportFile(destDir, filepath.Join(base, name+".compiled"), []byte(v.Compiled)); err != nil {
				return nil, err
			}
		}
		meta, err := json.MarshalIndent(a, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := writeExportFile(destDir, filepath.Join(base, "meta.json"), meta); err != nil {
			return nil, err
		}
		latest, err := a.Latest()
		if err != nil {
			continue
		}
		links[id] = base + "/v" + strconv.Itoa(latest.Number) + ".source"
	}
	return links, nil
}

func writeExportFile(destDir, rel string, data []byte) error {
	path := filepath.Join(destDir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func renderConversationMarkdown(title, modeID string, createdAt, exportedAt time.Time, messages []domain.Message, mediaLinks, artifactLinks map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- Mode: %s\n", modeID)
	fmt.Fprintf(&b, "- Created: %s\n", createdAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- Exported: %s\n\n", exportedAt.UTC().Format(time.RFC3339))
	for _, m := range messages {
		label := "User"
		if m.Role == domain.RoleAssistant {
			label = "Assistant"
		} else if m.Role == domain.RoleSystem {
			label = "System"
		}
		fmt.Fprintf(&b, "## %s · %s\n\n", label, m.CreatedAt.UTC().Format(time.RFC3339))
		for _, part := range m.Content {
			if part.Type == "text" {
				b.WriteString(part.Text)
				b.WriteString("\n\n")
			}
			if part.Type == "image" && part.MediaID != "" {
				if link, ok := mediaLinks[part.MediaID]; ok {
					name := part.Name
					if name == "" {
						name = part.MediaID
					}
					fmt.Fprintf(&b, "![%s](%s)\n\n", name, link)
				}
			}
		}
	}
	if len(artifactLinks) > 0 {
		b.WriteString("## Artifacts\n\n")
		ids := make([]string, 0, len(artifactLinks))
		for id := range artifactLinks {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Fprintf(&b, "- [artifact %s](%s)\n", id, artifactLinks[id])
		}
		b.WriteString("\n")
	}
	return b.String()
}
