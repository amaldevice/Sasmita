package appsvc

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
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
	provider, kind, err := s.providerForRun(ctx, task.ProviderID)
	if err != nil {
		return "", nil, err
	}
	if provider == nil {
		return "", nil, ErrProviderUnavailable
	}
	if kind == domain.ProviderACP {
		return "", nil, domain.ErrUnsupportedProviderForReports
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

// persistEditedSection commits a section edit that carries the revision it
// read (#276). The version check and the section write happen in one
// transaction (Store.UpdateEditedSection): if another edit or approval landed
// while the model was working, the stored revision no longer matches and the
// write is rejected with domain.ErrSectionConflict, leaving the newer content
// intact. Only after the section write succeeds are the edit's token delta
// and artifact reference folded into the task row; the token delta is added
// atomically so a concurrent writer's usage is not erased.
func (s *Service) persistEditedSection(
	ctx context.Context, taskID string, section *domain.ReportSection, expectedRevision int, usedDelta int64,
) error {
	if err := s.store.UpdateEditedSection(ctx, taskID, section, expectedRevision); err != nil {
		return err
	}
	if usedDelta != 0 {
		if err := s.store.AddTaskUsedTokens(ctx, taskID, usedDelta); err != nil {
			return err
		}
	}
	// Keep a section artifact this edit seeded (RewriteSelection on a section
	// whose artifact predates versioning) without dropping references a
	// concurrent write added.
	if section.ArtifactID != "" {
		if err := s.store.AppendTaskArtifactID(ctx, taskID, section.ArtifactID); err != nil {
			return err
		}
	}
	// Only the derived summary is written: a full-row write from a snapshot
	// would erase a budget addition or export marker landing meanwhile (#277).
	return s.store.RefreshContinuitySummary(ctx, taskID, continuitySummary, s.cfg.Now())
}

// recordEditUsage files provider-reported edit tokens into usage_records so a
// Regenerate/Continue stays visible in Diagnostics like drafting does
// (spec #175 pt.2, R-10). Edits run outside a generation run, so they are
// attributed to the task's last run; without one there is nothing to attach
// the row to and the tokens already landed in UsedTokens above.
func (s *Service) recordEditUsage(ctx context.Context, task *domain.GenerationTask, editUsage *model.Usage) {
	if editUsage == nil || task.CurrentRunID == "" {
		return
	}
	s.persistUsage(ctx, &domain.Run{ID: task.CurrentRunID}, editUsage, 0, 0)
}

// recordRejectedEditUsage keeps the tokens a model turn already spent even
// when its result was rejected as a stale edit (#276): the delta is added to
// the task total and, when the task has a run to hang it off, filed in
// usage_records. It never touches the section.
func (s *Service) recordRejectedEditUsage(ctx context.Context, task *domain.GenerationTask, editUsage *model.Usage) {
	if editUsage == nil {
		return
	}
	_ = s.store.AddTaskUsedTokens(ctx, task.ID, editUsage.InputTokens+editUsage.OutputTokens)
	s.recordEditUsage(ctx, task, editUsage)
}

// ApproveSection records the writer's approval of the current version. It
// never rewrites the version: approval is a state on the section, while the
// approved bytes stay immutable in the section's artifact (TAD §12). The
// approval carries the revision the writer saw (expectedRevision, from the
// client); a stale revision is rejected with ErrSectionConflict and never
// restores older content (#276).
func (s *Service) ApproveSection(ctx context.Context, taskID, sectionID string, expectedRevision int) (*domain.ReportSection, error) {
	task, section, err := s.editableSection(ctx, taskID, sectionID)
	if err != nil {
		return nil, err
	}
	section.State = domain.SectionApproved
	section.UpdatedAt = s.cfg.Now()
	if err := s.store.UpdateEditedSection(ctx, task.ID, section, expectedRevision); err != nil {
		return nil, err
	}
	return section, nil
}

// RegenerateSection writes a fresh model draft as a new version. The section
// returns to "done" because the new text has not been approved yet; the
// previously approved version remains readable in the artifact history. The
// edit carries the revision it read (expectedRevision, from the client); if
// the section changed while the model worked, the result is rejected with
// ErrSectionConflict but its tokens are still recorded (#276).
func (s *Service) RegenerateSection(ctx context.Context, taskID, sectionID string, expectedRevision int) (*domain.ReportSection, error) {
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
	if err := s.persistEditedSection(ctx, task.ID, section, expectedRevision, usedDelta); err != nil {
		if errors.Is(err, domain.ErrSectionConflict) {
			s.recordRejectedEditUsage(ctx, task, editUsage)
		}
		return nil, err
	}
	s.recordEditUsage(ctx, task, editUsage)
	return section, nil
}

// RewriteSelection applies one exact-match replacement as a new version. The
// old text must occur exactly once; otherwise the artifact edit protocol
// rejects the call and no version is written, so the writer can retry with a
// longer unique selection. Two rewrites from the same revision race at the
// version check: one commits, the other gets ErrSectionConflict (#276).
func (s *Service) RewriteSelection(
	ctx context.Context, taskID, sectionID, old, new string, expectedRevision int,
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
	if err := s.persistEditedSection(ctx, task.ID, section, expectedRevision, 0); err != nil {
		return nil, err
	}
	return section, nil
}

// ContinueSection appends a model-written continuation as a new version. The
// existing body is joined on our side, so it is not repeated in active context.
// The edit carries the revision it read (expectedRevision, from the client); a
// section that changed while the model worked is rejected with
// ErrSectionConflict and its tokens are still recorded (#276).
func (s *Service) ContinueSection(
	ctx context.Context, taskID, sectionID, instruction string, expectedRevision int,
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
	if err := s.persistEditedSection(ctx, task.ID, section, expectedRevision, usedDelta); err != nil {
		if errors.Is(err, domain.ErrSectionConflict) {
			s.recordRejectedEditUsage(ctx, task, editUsage)
		}
		return nil, err
	}
	s.recordEditUsage(ctx, task, editUsage)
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
		// Link the marker atomically (#273): install-if-absent inside one
		// transaction. A concurrent first export that won keeps its marker;
		// this call then versions the winner's artifact and returns that
		// same ID instead of its own unlinked artifact.
		winner, installed, err := s.store.InstallExportMarkerIfAbsent(ctx, taskID, reportExportMarker+artifact.ID, s.cfg.Now())
		if err != nil {
			return nil, err
		}
		if !installed {
			orphanID := artifact.ID
			winnerID := exportMarkerID([]string{winner})
			loserSource := source
			if current, oerr := editor.Open(ctx, winnerID); oerr == nil {
				if latest, lerr := current.Latest(); lerr == nil {
					loserSource = renderReport(task, latest.Number+1)
				}
			}
			artifact, err = editor.Rewrite(ctx, winnerID, artifacts.RewriteInput{
				Source: loserSource, SourceKind: artifacts.SourceHTML,
			})
			if err != nil {
				return nil, err
			}
			// Cheap orphan avoidance: this call's created artifact never
			// linked to the task, and no other caller can know its ID.
			// Best-effort: if removal fails the orphan stays unlinked on
			// disk, which the ticket allows.
			if editor.Store != nil && orphanID != winnerID {
				_ = editor.Store.Remove(orphanID)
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
		out.WriteString(renderMarkdown(section.Content))
		out.WriteString("</section>")
	}
	out.WriteString("</body></html>")
	return out.String()
}

// renderMarkdown converts a model-written section body to safe HTML. Only a
// small block subset is supported (headings, lists, fenced code, paragraphs)
// with inline code/emphasis/links; everything unrecognized stays an escaped
// paragraph, so we render structure without ever injecting raw HTML (R-13).
func renderMarkdown(content string) string {
	var out strings.Builder
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	flushList := func(kind string) {
		if kind != "" {
			out.WriteString("</" + kind + ">")
		}
	}
	listKind := ""
	inFence := false
	var fence strings.Builder
	para := func(text string) {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			out.WriteString("<p>")
			out.WriteString(renderInline(trimmed))
			out.WriteString("</p>")
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if inFence {
				out.WriteString("<pre><code>")
				out.WriteString(html.EscapeString(fence.String()))
				out.WriteString("</code></pre>")
				fence.Reset()
				inFence = false
			} else {
				inFence = true
			}
			continue
		}
		if inFence {
			fence.WriteString(line)
			fence.WriteString("\n")
			continue
		}
		if trimmed == "" {
			flushList(listKind)
			listKind = ""
			continue
		}
		if level, text, ok := parseHeading(trimmed); ok {
			flushList(listKind)
			listKind = ""
			fmt.Fprintf(&out, "<h%d>", level)
			out.WriteString(renderInline(text))
			fmt.Fprintf(&out, "</h%d>", level)
			continue
		}
		if text, ok := parseListItem(trimmed, "-*+"); ok {
			if listKind != "ul" {
				flushList(listKind)
				out.WriteString("<ul>")
				listKind = "ul"
			}
			out.WriteString("<li>")
			out.WriteString(renderInline(text))
			out.WriteString("</li>")
			continue
		}
		if text, ok := parseListItem(trimmed, "123456789"); ok {
			if listKind != "ol" {
				flushList(listKind)
				out.WriteString("<ol>")
				listKind = "ol"
			}
			out.WriteString("<li>")
			out.WriteString(renderInline(text))
			out.WriteString("</li>")
			continue
		}
		flushList(listKind)
		listKind = ""
		para(line)
	}
	flushList(listKind)
	if inFence {
		out.WriteString("<pre><code>")
		out.WriteString(html.EscapeString(fence.String()))
		out.WriteString("</code></pre>")
	}
	return out.String()
}

// parseHeading accepts "# " through "###### " prefixes.
func parseHeading(line string) (int, string, bool) {
	level := 0
	for level < len(line) && line[level] == '#' && level < 6 {
		level++
	}
	if level == 0 || level >= len(line) || line[level] != ' ' {
		return 0, "", false
	}
	if text := strings.TrimSpace(line[level+1:]); text != "" {
		return level, text, true
	}
	return 0, "", false
}

// parseListItem accepts unordered markers ("-*+") or an ordered "N. " prefix,
// controlled by which marker set is passed: digit-led lines only match when
// the caller passes the ordered set.
func parseListItem(line, markers string) (string, bool) {
	if line == "" {
		return "", false
	}
	ordered := strings.ContainsAny(markers, "0123456789")
	if !ordered {
		if strings.ContainsRune(markers, rune(line[0])) {
			if len(line) > 1 && line[1] == ' ' {
				if text := strings.TrimSpace(line[2:]); text != "" {
					return text, true
				}
			}
		}
		return "", false
	}
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(line) && line[i] == '.' && line[i+1] == ' ' {
		if text := strings.TrimSpace(line[i+2:]); text != "" {
			return text, true
		}
	}
	return "", false
}

var (
	inlineCodePattern  = regexp.MustCompile("`([^`\\n]+)`")
	inlineBoldPattern  = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	inlineItalicPatter = regexp.MustCompile(`\*([^*]+)\*`)
	inlineLinkPattern  = regexp.MustCompile(`\[([^\]]+)\]\(([^()\s]*(?:\([^()]*\)[^()\s]*)*)\)`)
)

// renderInline escapes raw HTML first, then applies inline code, emphasis and
// http(s) links. Links with any other scheme render as plain text.
func renderInline(text string) string {
	escaped := html.EscapeString(text)
	escaped = inlineCodePattern.ReplaceAllString(escaped, "<code>$1</code>")
	escaped = inlineBoldPattern.ReplaceAllString(escaped, "<strong>$1</strong>")
	escaped = inlineItalicPatter.ReplaceAllString(escaped, "<em>$1</em>")
	return inlineLinkPattern.ReplaceAllStringFunc(escaped, func(match string) string {
		parts := inlineLinkPattern.FindStringSubmatch(match)
		if len(parts) != 3 {
			return match
		}
		if !strings.HasPrefix(parts[2], "http://") && !strings.HasPrefix(parts[2], "https://") {
			return parts[1]
		}
		return `<a href="` + parts[2] + `">` + parts[1] + `</a>`
	})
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
