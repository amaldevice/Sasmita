package appsvc

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/amaldevice/sasmita/internal/artifacts"
	ctxlayout "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// reportExportMarker tags the stable export artifact reference inside the
// existing artifact_ids_json column, so no migration is needed for #87.
const reportExportMarker = "export:"

// ReportExport is the JSON-safe result of one export: a stable artifact
// reference plus the immutable version written for this export.
type ReportExport struct {
	ArtifactID string `json:"artifactId"`
	Ref        string `json:"ref"`
	URI        string `json:"uri"`
	Version    int    `json:"version"`
	SHA256     string `json:"sha256,omitempty"`
}

// editableSection resolves a finished (or already approved) section. Only
// finished work may be revised; a queued section belongs to the #86 drafter.
func (s *Service) editableSection(
	ctx context.Context, taskID, sectionID string,
) (*domain.GenerationTask, *domain.ReportSection, error) {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return nil, nil, err
	}
	// Only finished work may be revised: a queued section belongs to the #86
	// drafter, a drafting task is owned by its run goroutine, and a
	// cancelled task is terminal. Letting an edit through in those states
	// would race executeGeneration over UpdateGenerationTask.
	if !task.OutlineApproved || task.Status == domain.GenerationCancelled ||
		task.Status == domain.GenerationDrafting {
		return nil, nil, domain.ErrIllegalTransition
	}
	for i := range task.Sections {
		if task.Sections[i].ID != sectionID {
			continue
		}
		state := task.Sections[i].State
		if state != domain.SectionDone && state != domain.SectionApproved {
			return nil, nil, domain.ErrIllegalTransition
		}
		return task, &task.Sections[i], nil
	}
	return nil, nil, domain.ErrNotFound
}

// draftSectionText asks the model for a section turn. The active context stays
// bounded: the outline, a continuity summary, selected references and the
// current section's requirements, never an earlier section's paragraphs. The
// returned Usage is provider-reported (nil when the provider sent none) so
// callers can fold edit tokens into the task budget.
func (s *Service) draftSectionText(
	ctx context.Context, task *domain.GenerationTask, section *domain.ReportSection, directive string,
) (string, *model.Usage, error) {
	provider, _, err := s.providerForRun(ctx, task.ProviderID)
	if err != nil {
		return "", nil, err
	}
	if provider == nil {
		return "", nil, ErrProviderUnavailable
	}
	history := generationHistory(task, section)
	if text := strings.TrimSpace(directive); text != "" {
		history = append(history, domain.Message{Role: domain.RoleUser, Content: domain.TextContent(text)})
	}
	request := (ctxlayout.Builder{}).Build(task.ConversationID, task.ModelRef, task.CurrentRunID, history)
	var body strings.Builder
	var usage *model.Usage
	if err := provider.Stream(ctx, request, func(ev model.StreamEvent) {
		switch ev.Kind {
		case model.EventTextDelta:
			body.WriteString(ev.Text)
		case model.EventUsage:
			usage = ev.Usage
		}
	}); err != nil {
		return "", nil, err
	}
	text := strings.TrimSpace(body.String())
	if text == "" {
		return "", nil, errors.New("model returned an empty section")
	}
	return text, usage, nil
}

// saveSectionVersion writes content as a new immutable artifact version. The
// first call creates the section's artifact (version 1); every later call
// appends a version. No stored version is ever rewritten. An approved version
// therefore survives every later edit.
func (s *Service) saveSectionVersion(ctx context.Context, section *domain.ReportSection, content string) (int, error) {
	editor, err := s.artifactService()
	if err != nil {
		return 0, err
	}
	if section.ArtifactID != "" {
		if current, err := editor.Open(ctx, section.ArtifactID); err == nil {
			updated, err := editor.Rewrite(ctx, current.ID, artifacts.RewriteInput{
				Source: content, SourceKind: artifacts.SourceHTML,
			})
			if err != nil {
				return 0, err
			}
			latest, err := updated.Latest()
			if err != nil {
				return 0, err
			}
			return latest.Number, nil
		}
	}
	created, err := editor.Create(ctx, artifacts.CreateInput{
		Source: content, SourceKind: artifacts.SourceHTML,
	})
	if err != nil {
		return 0, err
	}
	section.ArtifactID = created.ID
	return 1, nil
}

// persistEditedSection commits the section and recomputes the derived
// continuity summary. The edit loaded its task snapshot before the LLM call,
// so this merges into a freshly reloaded task: progress, references and
// artifact IDs committed concurrently (e.g. an export marker) survive, and an
// edit that lands after a settle is rejected instead of overwriting it.
func (s *Service) persistEditedSection(
	ctx context.Context, taskID string, section *domain.ReportSection, usedDelta int64,
) error {
	fresh, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return err
	}
	if !fresh.OutlineApproved || fresh.Status == domain.GenerationCancelled ||
		fresh.Status == domain.GenerationDrafting {
		return domain.ErrIllegalTransition
	}
	found := false
	for i := range fresh.Sections {
		if fresh.Sections[i].ID == section.ID {
			fresh.Sections[i] = *section
			found = true
			break
		}
	}
	if !found {
		return domain.ErrNotFound
	}
	// The section row is still committed through its own transition-guarded
	// write; a concurrent state change rejects here before the task moves.
	if err := s.store.UpdateGenerationSection(ctx, section); err != nil {
		return err
	}
	// Keep a section artifact this edit seeded (RewriteSelection on a section
	// whose artifact predates versioning) without dropping references a
	// concurrent write added.
	if section.ArtifactID != "" {
		known := false
		for _, id := range fresh.ArtifactIDs {
			if id == section.ArtifactID {
				known = true
				break
			}
		}
		if !known {
			fresh.ArtifactIDs = append(fresh.ArtifactIDs, section.ArtifactID)
		}
	}
	fresh.UsedTokens += usedDelta
	fresh.ContinuitySummary = continuitySummary(fresh)
	fresh.UpdatedAt = s.cfg.Now()
	return s.store.UpdateGenerationTask(ctx, fresh)
}

// ApproveSection records the writer's approval of the current version. It
// never rewrites the version: approval is a state on the section, while the
// approved bytes stay immutable in the section's artifact (TAD §12).
func (s *Service) ApproveSection(ctx context.Context, taskID, sectionID string) (*domain.ReportSection, error) {
	_, section, err := s.editableSection(ctx, taskID, sectionID)
	if err != nil {
		return nil, err
	}
	section.State = domain.SectionApproved
	section.UpdatedAt = s.cfg.Now()
	if err := s.store.UpdateGenerationSection(ctx, section); err != nil {
		return nil, err
	}
	return section, nil
}

// RegenerateSection writes a fresh model draft as a new version. The section
// returns to "done" because the new text has not been approved yet; the
// previously approved version remains readable in the artifact history.
func (s *Service) RegenerateSection(ctx context.Context, taskID, sectionID string) (*domain.ReportSection, error) {
	task, section, err := s.editableSection(ctx, taskID, sectionID)
	if err != nil {
		return nil, err
	}
	directive := fmt.Sprintf("REGENERATE SECTION %d: %s\nWrite a fresh version that still meets the requirements.",
		section.Position, section.Title)
	content, editUsage, err := s.draftSectionText(ctx, task, section, directive)
	if err != nil {
		return nil, err
	}
	version, err := s.saveSectionVersion(ctx, section, content)
	if err != nil {
		return nil, err
	}
	section.Content = content
	section.Version = version
	section.State = domain.SectionDone
	section.UpdatedAt = s.cfg.Now()
	var usedDelta int64
	if editUsage != nil {
		usedDelta = editUsage.InputTokens + editUsage.OutputTokens
	}
	if err := s.persistEditedSection(ctx, task.ID, section, usedDelta); err != nil {
		return nil, err
	}
	return section, nil
}

// RewriteSelection applies one exact-match replacement as a new version. The
// old text must occur exactly once; otherwise the artifact edit protocol
// rejects the call and no version is written, so the writer can retry with a
// longer unique selection.
func (s *Service) RewriteSelection(
	ctx context.Context, taskID, sectionID, old, new string,
) (*domain.ReportSection, error) {
	task, section, err := s.editableSection(ctx, taskID, sectionID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(old) == "" {
		return nil, domain.ErrInvalidArgument
	}
	editor, err := s.artifactService()
	if err != nil {
		return nil, err
	}
	// A #86 section may not have an artifact yet; seed version 1 from its
	// stored body before applying the edit as version 2.
	if section.ArtifactID == "" {
		if _, err := s.saveSectionVersion(ctx, section, section.Content); err != nil {
			return nil, err
		}
	} else if _, err := editor.Open(ctx, section.ArtifactID); err != nil {
		if _, err := s.saveSectionVersion(ctx, section, section.Content); err != nil {
			return nil, err
		}
	}
	updated, err := editor.Edit(ctx, section.ArtifactID, []artifacts.Edit{{Old: old, New: new}})
	if err != nil {
		return nil, err
	}
	latest, err := updated.Latest()
	if err != nil {
		return nil, err
	}
	section.Content = latest.Source
	section.Version = latest.Number
	section.State = domain.SectionDone
	section.UpdatedAt = s.cfg.Now()
	if err := s.persistEditedSection(ctx, task.ID, section, 0); err != nil {
		return nil, err
	}
	return section, nil
}

// ContinueSection appends a model-written continuation as a new version. The
// existing body is joined on our side, so it is not repeated in active context.
func (s *Service) ContinueSection(
	ctx context.Context, taskID, sectionID, instruction string,
) (*domain.ReportSection, error) {
	task, section, err := s.editableSection(ctx, taskID, sectionID)
	if err != nil {
		return nil, err
	}
	directive := fmt.Sprintf("CONTINUE SECTION %d: %s\nWrite only the text that follows the existing section.",
		section.Position, section.Title)
	if text := strings.TrimSpace(instruction); text != "" {
		directive += "\nWriter instruction: " + text
	}
	continuation, editUsage, err := s.draftSectionText(ctx, task, section, directive)
	if err != nil {
		return nil, err
	}
	content := strings.TrimRight(section.Content, "\n") + "\n\n" + continuation
	version, err := s.saveSectionVersion(ctx, section, content)
	if err != nil {
		return nil, err
	}
	section.Content = content
	section.Version = version
	section.State = domain.SectionDone
	section.UpdatedAt = s.cfg.Now()
	var usedDelta int64
	if editUsage != nil {
		usedDelta = editUsage.InputTokens + editUsage.OutputTokens
	}
	if err := s.persistEditedSection(ctx, task.ID, section, usedDelta); err != nil {
		return nil, err
	}
	return section, nil
}

// ExportReport renders the report to a versioned artifact. The export artifact
// is stable across calls: each export appends a version, and earlier exports
// (like approved section versions) are never overwritten.
func (s *Service) ExportReport(ctx context.Context, taskID string) (*ReportExport, error) {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if !task.OutlineApproved || len(task.Sections) == 0 {
		return nil, domain.ErrIllegalTransition
	}
	editor, err := s.artifactService()
	if err != nil {
		return nil, err
	}
	// Re-resolve the stable export against durable state: an export that
	// committed concurrently already owns the history, so this call must
	// version that artifact instead of forking a duplicate.
	if fresh, err := s.store.GetGenerationTask(ctx, taskID); err == nil {
		task = fresh
	}
	exportID := exportMarkerID(task.ArtifactIDs)
	// Each export carries its own sequence marker so a second export of an
	// unchanged report is still a distinct immutable version.
	exportNumber := 1
	if exportID != "" {
		if current, err := editor.Open(ctx, exportID); err == nil {
			if latest, err := current.Latest(); err == nil {
				exportNumber = latest.Number + 1
			}
		}
	}
	source := renderReport(task, exportNumber)
	var artifact artifacts.Artifact
	if exportID == "" {
		artifact, err = editor.Create(ctx, artifacts.CreateInput{
			Source: source, SourceKind: artifacts.SourceHTML,
		})
		if err != nil {
			return nil, err
		}
		// Link the marker against a fresh snapshot: a concurrent edit may
		// have moved the task since this call loaded it. If a concurrent
		// export won first, its marker stands and the history stays single.
		fresh, err := s.store.GetGenerationTask(ctx, taskID)
		if err != nil {
			return nil, err
		}
		if exportMarkerID(fresh.ArtifactIDs) == "" {
			fresh.ArtifactIDs = append(fresh.ArtifactIDs, reportExportMarker+artifact.ID)
			fresh.UpdatedAt = s.cfg.Now()
			if err := s.store.UpdateGenerationTask(ctx, fresh); err != nil {
				return nil, err
			}
		}
	} else {
		artifact, err = editor.Rewrite(ctx, exportID, artifacts.RewriteInput{
			Source: source, SourceKind: artifacts.SourceHTML,
		})
		if err != nil {
			return nil, err
		}
	}
	latest, err := artifact.Latest()
	if err != nil {
		return nil, err
	}
	return &ReportExport{
		ArtifactID: artifact.ID, Ref: artifact.Ref, URI: artifact.URI,
		Version: latest.Number, SHA256: latest.SHA256,
	}, nil
}

// exportMarkerID returns the stable export artifact ID tagged inside a task's
// artifact list, or "" when the report has never been exported.
func exportMarkerID(ids []string) string {
	for _, ref := range ids {
		if strings.HasPrefix(ref, reportExportMarker) {
			return strings.TrimPrefix(ref, reportExportMarker)
		}
	}
	return ""
}
// renderReport is a plain, escaped HTML document. Each section body is split
// on blank lines so every paragraph becomes its own block; a body without
// blank lines still renders as a single block. It records each section's
// version number so a reader can tell which immutable version was exported.
func renderReport(task *domain.GenerationTask, exportNumber int) string {
	var out strings.Builder
	out.WriteString("<!doctype html><html><head><meta charset=\"utf-8\">")
	fmt.Fprintf(&out, "<meta name=\"sasmita-export\" content=\"%d\"><title>", exportNumber)
	out.WriteString(html.EscapeString(task.Title))
	out.WriteString("</title></head><body><h1>")
	out.WriteString(html.EscapeString(task.Title))
	out.WriteString("</h1>")
	for _, section := range task.Sections {
		if section.State != domain.SectionDone && section.State != domain.SectionApproved {
			continue
		}
		fmt.Fprintf(&out, "<section data-version=\"%d\"><h2>%d. %s</h2>",
			section.Version, section.Position, html.EscapeString(section.Title))
		for _, paragraph := range splitParagraphs(section.Content) {
			out.WriteString("<p>")
			out.WriteString(html.EscapeString(paragraph))
			out.WriteString("</p>")
		}
		out.WriteString("</section>")
	}
	out.WriteString("</body></html>")
	return out.String()
}

// splitParagraphs cuts a section body on blank lines. A body without blank
// lines is one paragraph; empty fragments from extra newlines are dropped so
// they never become empty blocks.
func splitParagraphs(content string) []string {
	raw := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return []string{strings.TrimSpace(content)}
	}
	return out
}
