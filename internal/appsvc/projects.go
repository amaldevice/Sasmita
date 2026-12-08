package appsvc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/tools"
)

// Project document caps for v1 (ticket #177, ADR-0010). The per-file byte cap
// is enforced again by each extractor; the count cap keeps one project inside
// the single-writer SQLite budget.
const (
	maxProjectDocsPerProject = 50
	maxProjectDocNameRunes   = 200
)

// supportedProjectDocFormats is the import allow-list, matching read_document.
var supportedProjectDocFormats = map[string]bool{
	".pdf": true, ".docx": true, ".pptx": true,
	".md": true, ".markdown": true, ".txt": true,
}

// CreateProject validates the name and assigns the ID and timestamps.
func (s *Service) CreateProject(ctx context.Context, name string) (*domain.Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, domain.ErrInvalidArgument
	}
	now := s.cfg.Now()
	project := &domain.Project{
		ID: s.cfg.NewID(), Name: name, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.CreateProject(ctx, project); err != nil {
		return nil, err
	}
	return project, nil
}

// GetProject returns one project including its instructions.
func (s *Service) GetProject(ctx context.Context, id string) (*domain.Project, error) {
	return s.store.GetProject(ctx, id)
}

// UpdateProject renames a project and replaces its instructions and root URI.
func (s *Service) UpdateProject(ctx context.Context, id, name, rootURI, instructions string) (*domain.Project, error) {
	if strings.TrimSpace(id) == "" {
		return nil, domain.ErrInvalidArgument
	}
	if err := s.store.UpdateProject(ctx, id, name, rootURI, instructions, s.cfg.Now()); err != nil {
		return nil, err
	}
	return s.store.GetProject(ctx, id)
}

// DeleteProject removes the project while preserving its chats (reassigned to
// NoProjectID) and drops the managed docs directory after the commit.
func (s *Service) DeleteProject(ctx context.Context, id string) error {
	if err := s.store.DeleteProject(ctx, id, s.cfg.Now()); err != nil {
		return err
	}
	if dir := s.projectDocsDir(); dir != "" {
		_ = os.RemoveAll(filepath.Join(dir, id))
	}
	return nil
}

// ListProjectDocuments returns a project's reference documents, newest first
// as stored. Callers verify project membership through the project itself.
func (s *Service) ListProjectDocuments(ctx context.Context, projectID string) ([]repositories.ProjectDocument, error) {
	if _, err := s.store.GetProject(ctx, projectID); err != nil {
		return nil, err
	}
	return s.store.ListProjectDocuments(ctx, projectID)
}

// GetProjectDocument returns one reference document by ID.
func (s *Service) GetProjectDocument(ctx context.Context, id string) (repositories.ProjectDocument, error) {
	return s.store.GetProjectDocument(ctx, id)
}

// projectDocSearchAdapter bridges the repository index to the tool seam: the
// hit shapes differ, so *repositories.Store cannot satisfy the interface
// directly and no tool talks to SQL.
type projectDocSearchAdapter struct {
	store *repositories.Store
}

func (a projectDocSearchAdapter) SearchProjectDocs(ctx context.Context, projectID, query, pathPrefix string, limit int) ([]tools.ProjectDocHit, error) {
	hits, err := a.store.SearchProjectDocs(ctx, projectID, query, pathPrefix, limit)
	if err != nil {
		return nil, err
	}
	out := make([]tools.ProjectDocHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, tools.ProjectDocHit{
			RelPath: h.RelPath, Format: h.Format, Title: h.Title,
			PartIndex: h.PartIndex, Anchor: h.Anchor, IndexedAt: h.IndexedAt,
			Snippet: h.Snippet, Score: h.Score,
		})
	}
	return out, nil
}

// projectNoteLines builds the project brief for the context-note tail:
// instructions plus the reference-document list, both bounded so the note
// stays metadata-light. Empty outside a project.
func (s *Service) projectNoteLines(ctx context.Context, projectID string) []string {
	if strings.TrimSpace(projectID) == "" {
		return nil
	}
	project, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return nil
	}
	var lines []string
	brief := project.Name
	if instructions := strings.TrimSpace(project.Instructions); instructions != "" {
		brief += " — " + truncateNote(instructions, 300)
	}
	lines = append(lines, brief)
	docs, err := s.store.ListProjectDocuments(ctx, projectID)
	if err != nil || len(docs) == 0 {
		return lines
	}
	titles := make([]string, 0, len(docs))
	for _, d := range docs {
		name := strings.TrimSpace(d.RelPath)
		if name == "" {
			name = d.Title
		}
		titles = append(titles, name+" ("+d.Status+")")
	}
	const maxListedDocs = 10
	summary := strings.Join(titles[:min(len(titles), maxListedDocs)], ", ")
	if len(titles) > maxListedDocs {
		summary += fmt.Sprintf(", +%d more", len(titles)-maxListedDocs)
	}
	lines = append(lines, fmt.Sprintf("reference docs (%d): %s", len(docs), summary))
	return lines
}

func truncateNote(s string, max int) string {
	if runes := []rune(s); len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return s
}

// ProjectConversationCount feeds the workspace cards (#178).
func (s *Service) ProjectConversationCount(ctx context.Context, projectID string) (int, error) {
	return s.store.CountProjectConversations(ctx, projectID)
}

// ProjectDocumentCount feeds the workspace cards (#178).
func (s *Service) ProjectDocumentCount(ctx context.Context, projectID string) (int, error) {
	return s.store.CountProjectDocuments(ctx, projectID)
}

// ImportProjectDocument copies srcPath into the managed docs directory and
// indexes it. The shell owns the file dialog and passes one absolute path;
// containment is rechecked here so a malicious absolute path can never escape
// the project directory.
func (s *Service) ImportProjectDocument(ctx context.Context, projectID, srcPath string) (repositories.ProjectDocument, error) {
	var empty repositories.ProjectDocument
	if _, err := s.store.GetProject(ctx, projectID); err != nil {
		return empty, err
	}
	base := filepath.Base(srcPath)
	if !validDocName(base) {
		return empty, fmt.Errorf("%w: document name %q", domain.ErrInvalidArgument, base)
	}
	ext := strings.ToLower(filepath.Ext(base))
	if !supportedProjectDocFormats[ext] {
		return empty, fmt.Errorf("%w: only PDF, DOCX, PPTX, Markdown and text documents are supported", domain.ErrInvalidArgument)
	}
	info, err := os.Stat(srcPath)
	if err != nil || info.IsDir() {
		if err == nil {
			err = fmt.Errorf("not a file: %s", base)
		}
		return empty, err
	}
	docs, err := s.store.ListProjectDocuments(ctx, projectID)
	if err != nil {
		return empty, err
	}
	if len(docs) >= maxProjectDocsPerProject {
		return empty, fmt.Errorf("%w: a project holds at most %d documents", domain.ErrInvalidArgument, maxProjectDocsPerProject)
	}
	for _, d := range docs {
		if d.RelPath == base {
			return empty, fmt.Errorf("%w: %q is already imported; reindex instead", domain.ErrInvalidArgument, base)
		}
	}
	docsDir, err := s.ensureProjectDocsDir(projectID)
	if err != nil {
		return empty, err
	}
	dest := filepath.Join(docsDir, base)
	if err := copyFileLocked(srcPath, dest); err != nil {
		return empty, err
	}
	now := s.cfg.Now()
	doc := repositories.ProjectDocument{
		ID:        s.cfg.NewID(),
		ProjectID: projectID,
		RelPath:   base,
		Format:    strings.TrimPrefix(ext, "."),
		Title:     strings.TrimSuffix(base, filepath.Ext(base)),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.indexDocFile(ctx, docsDir, &doc, now); err != nil {
		// A corrupt or binary payload leaves no row and no orphan file;
		// no_text_layer is success-with-status and keeps both.
		_ = s.store.DeleteProjectDocument(ctx, doc.ID)
		_ = os.Remove(dest)
		return empty, err
	}
	return s.store.GetProjectDocument(ctx, doc.ID)
}

// ReindexProjectDocument re-extracts the stored file and replaces its chunks.
// A missing file marks the document as errored instead of deleting the row,
// so the UI can explain and the user can re-import.
func (s *Service) ReindexProjectDocument(ctx context.Context, id string) (repositories.ProjectDocument, error) {
	var empty repositories.ProjectDocument
	doc, err := s.store.GetProjectDocument(ctx, id)
	if err != nil {
		return empty, err
	}
	docsDir := s.projectDocsDirFor(doc.ProjectID)
	if _, err := os.Stat(filepath.Join(docsDir, doc.RelPath)); err != nil {
		doc.Status = repositories.ProjectDocError
		doc.ErrorMessage = "source file is missing from the project docs directory; delete and re-import"
		doc.UpdatedAt = s.cfg.Now()
		if upErr := s.store.UpsertProjectDocument(ctx, doc); upErr != nil {
			return empty, upErr
		}
		return doc, err
	}
	now := s.cfg.Now()
	if err := s.indexDocFile(ctx, docsDir, &doc, now); err != nil {
		errored, getErr := s.store.GetProjectDocument(ctx, id)
		if getErr != nil {
			return empty, getErr
		}
		return errored, err
	}
	return s.store.GetProjectDocument(ctx, id)
}

// DeleteProjectDocument drops the index rows and removes the managed file.
// The source file outside the docs directory is never touched.
func (s *Service) DeleteProjectDocument(ctx context.Context, id string) error {
	doc, err := s.store.GetProjectDocument(ctx, id)
	if err != nil {
		return err
	}
	if err := s.store.DeleteProjectDocument(ctx, id); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.projectDocsDirFor(doc.ProjectID), doc.RelPath))
	return nil
}

// indexDocFile stats, hashes, extracts and stores one managed file. The row
// always reflects the outcome: indexed, no_text_layer, or error.
func (s *Service) indexDocFile(ctx context.Context, docsDir string, doc *repositories.ProjectDocument, now time.Time) error {
	path := filepath.Join(docsDir, doc.RelPath)
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	sum, err := hashFile(path)
	if err != nil {
		return err
	}
	doc.SizeBytes = info.Size()
	doc.MtimeNS = info.ModTime().UnixNano()
	doc.SHA256 = sum
	doc.IndexedAt = now
	doc.UpdatedAt = now
	chunks, extractErr := tools.ExtractIndexChunks(path)
	switch {
	case errors.Is(extractErr, tools.ErrNoTextLayer):
		doc.Status = repositories.ProjectDocNoText
		doc.ErrorMessage = ""
		doc.PartCount = 0
	case extractErr != nil:
		doc.Status = repositories.ProjectDocError
		doc.ErrorMessage = extractErr.Error()
		doc.PartCount = 0
	default:
		doc.Status = repositories.ProjectDocIndexed
		doc.ErrorMessage = ""
		doc.PartCount = len(chunks)
	}
	if err := s.store.UpsertProjectDocument(ctx, *doc); err != nil {
		return err
	}
	stored := make([]repositories.ProjectDocChunk, 0, len(chunks))
	for i, c := range chunks {
		stored = append(stored, repositories.ProjectDocChunk{
			DocID: doc.ID, ProjectID: doc.ProjectID,
			PartIndex: i + 1, Anchor: c.Anchor, Heading: c.Heading, Content: c.Content,
		})
	}
	if err := s.store.ReplaceProjectDocChunks(ctx, doc.ID, doc.ProjectID, stored, now); err != nil {
		return err
	}
	// No-text content is success-with-status; anything else failed loudly so
	// callers can clean up (import) or surface retry (reindex).
	if doc.Status == repositories.ProjectDocError {
		return extractErr
	}
	return nil
}

// projectDocsDir is the managed base directory (<AppData>/projects). Empty
// when the shell did not configure one; document methods then fail closed.
func (s *Service) projectDocsDir() string {
	return strings.TrimSpace(s.cfg.ProjectDocsDir)
}

func (s *Service) projectDocsDirFor(projectID string) string {
	return filepath.Join(s.projectDocsDir(), projectID, "docs")
}

func (s *Service) ensureProjectDocsDir(projectID string) (string, error) {
	base := s.projectDocsDir()
	if base == "" {
		return "", fmt.Errorf("%w: project docs directory is not configured", domain.ErrInvalidArgument)
	}
	dir := filepath.Join(base, projectID, "docs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// validDocName accepts only a plain file name: no separators, no traversal,
// bounded length so it stays a safe single path element.
func validDocName(base string) bool {
	if base == "" || base == "." || len([]rune(base)) > maxProjectDocNameRunes {
		return false
	}
	return !strings.ContainsAny(base, "/\\\x00")
}

// copyFileLocked copies src to dst (created 0600) for regular files only:
// symlinks and directories are refused so a crafted picker path cannot escape
// into an unintended tree.
func copyFileLocked(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %s", filepath.Base(src))
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, io.LimitReader(in, tools.ProjectDocMaxFileBytes+1)); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
