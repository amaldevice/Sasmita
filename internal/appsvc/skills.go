package appsvc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/skills"
)

// App-setting keys for the skill source switch and the project-root trust
// gate (ticket #179). Values are plain strings: "1"/"0" and a JSON array.
const (
	skillSettingIncludeAgents = "skills.include_global_agents"
	skillSettingTrustedRoots  = "skills.trusted_roots"
)

// SkillSettings is the UI-facing source configuration: whether the global
// ~/.agents/skills tree is scanned alongside ~/.sasmita/skills, and which
// project roots passed the trust gate.
type SkillSettings struct {
	IncludeGlobalAgents bool
	TrustedRoots        []string
}

// skillsCacheTTL bounds how long a scan result may be reused. The drawer,
// the "/" picker and every send consult ListSkills, so rescanning every root
// per call made toggling the global tree feel frozen. Mutations made through
// this service invalidate immediately; edits made directly on disk in another
// tool become visible within the TTL.
const skillsCacheTTL = 30 * time.Second

type skillsScanCache struct {
	key    string
	at     time.Time
	report skills.Report
}

// ListSkills scans every visible skill root: the user's own trees plus each
// known project's trees that passed the trust gate. Untrusted project roots
// surface in Report.NeedsTrust so the UI can prompt instead of hiding them.
// Results are cached per roots signature; see skillsCacheTTL.
func (s *Service) ListSkills(ctx context.Context) (skills.Report, error) {
	roots, err := s.skillRoots(ctx)
	if err != nil {
		return skills.Report{}, err
	}
	key := skillsCacheKey(roots)
	s.skillsMu.Lock()
	defer s.skillsMu.Unlock()
	if s.skillsCache != nil && s.skillsCache.key == key && time.Since(s.skillsCache.at) < skillsCacheTTL {
		return cloneSkillReport(s.skillsCache.report), nil
	}
	report := skills.Scan(roots)
	s.skillsCache = &skillsScanCache{key: key, at: time.Now(), report: cloneSkillReport(report)}
	return report, nil
}

// invalidateSkillsCache drops the memoized scan after a mutation this service
// performed (save, delete, trust or source-toggle), so the next ListSkills
// rescans even inside the TTL.
func (s *Service) invalidateSkillsCache() {
	s.skillsMu.Lock()
	s.skillsCache = nil
	s.skillsMu.Unlock()
}

func skillsCacheKey(roots skills.Roots) string {
	var b strings.Builder
	b.WriteString(roots.UserSasmita)
	b.WriteByte(0)
	b.WriteString(roots.UserAgents)
	for _, p := range roots.Projects {
		b.WriteByte(0)
		b.WriteString(p.Root)
		b.WriteByte(0)
		b.WriteString(p.SasmitaDir)
		b.WriteByte(0)
		b.WriteString(p.AgentsDir)
		b.WriteByte(0)
		trusted := roots.IsTrusted != nil && roots.IsTrusted(filepath.Clean(p.Root))
		b.WriteString(strconv.FormatBool(trusted))
	}
	return b.String()
}

func cloneSkillReport(report skills.Report) skills.Report {
	out := skills.Report{
		NeedsTrust:   append([]string(nil), report.NeedsTrust...),
		LoadWarnings: append([]string(nil), report.LoadWarnings...),
	}
	if report.Skills != nil {
		out.Skills = make(map[string]skills.Entry, len(report.Skills))
		for name, entry := range report.Skills {
			out.Skills[name] = entry
		}
	}
	return out
}

// GetSkill resolves one skill by name with the same collision priority as
// the list. Unknown names fail closed.
func (s *Service) GetSkill(ctx context.Context, name string) (skills.Entry, error) {
	if strings.TrimSpace(name) == "" {
		return skills.Entry{}, fmt.Errorf("%w: skill name is required", domain.ErrInvalidArgument)
	}
	report, err := s.ListSkills(ctx)
	if err != nil {
		return skills.Entry{}, err
	}
	entry, ok := report.Skills[name]
	if !ok {
		return skills.Entry{}, fmt.Errorf("%w: skill %q", domain.ErrNotFound, name)
	}
	return entry, nil
}

// SaveSkill writes content to ~/.sasmita/skills/<name>/SKILL.md, creating the
// tree. The name is strict (kebab-case, bounded) and the content is parsed
// before anything is written, so a broken pack never lands a stray file.
func (s *Service) SaveSkill(ctx context.Context, name, content string) (skills.Skill, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len([]rune(trimmed)) > skills.MaxNameRunes {
		return skills.Skill{}, fmt.Errorf("%w: skill name must be 1-%d characters", domain.ErrInvalidArgument, skills.MaxNameRunes)
	}
	if reason := skills.InvalidNameReason(trimmed); reason != "" {
		return skills.Skill{}, fmt.Errorf("%w: skill name %s", domain.ErrInvalidArgument, reason)
	}
	if strings.TrimSpace(content) == "" || len(content) > skills.MaxSkillFileBytes {
		return skills.Skill{}, fmt.Errorf("%w: skill content is empty or too large", domain.ErrInvalidArgument)
	}
	parsed, _, err := skills.Parse(trimmed, []byte(content))
	if err != nil {
		return skills.Skill{}, fmt.Errorf("%w: %v", domain.ErrInvalidArgument, err)
	}
	if parsed.Name != trimmed {
		return skills.Skill{}, fmt.Errorf("%w: frontmatter name must match the skill name", domain.ErrInvalidArgument)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return skills.Skill{}, err
	}
	dir := filepath.Join(home, ".sasmita", "skills", trimmed)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return skills.Skill{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		return skills.Skill{}, err
	}
	parsed.Source = skills.SourceUserSasmita
	parsed.Dir = trimmed
	s.invalidateSkillsCache()
	return parsed, nil
}

// DeleteSkill removes a user-level skill pack. Project trees and the shared
// ~/.agents tree are never deleted from here: the user owns those folders
// and removes them directly.
func (s *Service) DeleteSkill(ctx context.Context, name string) error {
	entry, err := s.GetSkill(ctx, name)
	if err != nil {
		return err
	}
	if entry.Source != skills.SourceUserSasmita {
		return fmt.Errorf("%w: only skills under ~/.sasmita/skills can be deleted here", domain.ErrInvalidArgument)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	base := filepath.Join(home, ".sasmita", "skills")
	target, err := filepath.EvalSymlinks(entry.Dir)
	if err != nil {
		target = entry.Dir
	}
	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		resolvedBase = base
	}
	rel, err := filepath.Rel(resolvedBase, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.Contains(rel, string(filepath.Separator)) {
		return fmt.Errorf("%w: skill path escapes the user skills directory", domain.ErrInvalidArgument)
	}
	if err := os.RemoveAll(filepath.Join(resolvedBase, rel)); err != nil {
		return err
	}
	s.invalidateSkillsCache()
	return nil
}

// GetSkillSettings reads the source switch and the trusted project roots.
func (s *Service) GetSkillSettings(ctx context.Context) (SkillSettings, error) {
	var out SkillSettings
	if raw, ok, err := s.store.GetSetting(ctx, skillSettingIncludeAgents); err != nil {
		return out, err
	} else if ok && strings.TrimSpace(raw) == "1" {
		out.IncludeGlobalAgents = true
	}
	if raw, ok, err := s.store.GetSetting(ctx, skillSettingTrustedRoots); err != nil {
		return out, err
	} else if ok {
		var roots []string
		if err := json.Unmarshal([]byte(raw), &roots); err != nil {
			return out, fmt.Errorf("trusted skill roots are corrupt: %w", err)
		}
		out.TrustedRoots = roots
	}
	return out, nil
}

// SetSkillsIncludeGlobalAgents flips scanning of ~/.agents/skills.
func (s *Service) SetSkillsIncludeGlobalAgents(ctx context.Context, include bool) error {
	value := "0"
	if include {
		value = "1"
	}
	if err := s.store.SetSetting(ctx, skillSettingIncludeAgents, value); err != nil {
		return err
	}
	s.invalidateSkillsCache()
	return nil
}

// TrustSkillRoot approves one absolute project folder for skill scanning.
// The folder must exist so a typo cannot silently trust nothing.
func (s *Service) TrustSkillRoot(ctx context.Context, root string) error {
	cleaned := filepath.Clean(strings.TrimSpace(root))
	if !filepath.IsAbs(cleaned) {
		return fmt.Errorf("%w: skill root must be absolute", domain.ErrInvalidArgument)
	}
	if info, err := os.Stat(cleaned); err != nil || !info.IsDir() {
		return fmt.Errorf("%w: skill root is not a directory", domain.ErrInvalidArgument)
	}
	settings, err := s.GetSkillSettings(ctx)
	if err != nil {
		return err
	}
	for _, existing := range settings.TrustedRoots {
		if existing == cleaned {
			return nil
		}
	}
	settings.TrustedRoots = append(settings.TrustedRoots, cleaned)
	return s.storeTrustedRoots(ctx, settings.TrustedRoots)
}

// UntrustSkillRoot drops a project folder from the trust set.
func (s *Service) UntrustSkillRoot(ctx context.Context, root string) error {
	cleaned := filepath.Clean(strings.TrimSpace(root))
	settings, err := s.GetSkillSettings(ctx)
	if err != nil {
		return err
	}
	kept := settings.TrustedRoots[:0]
	for _, existing := range settings.TrustedRoots {
		if existing != cleaned {
			kept = append(kept, existing)
		}
	}
	return s.storeTrustedRoots(ctx, kept)
}

func (s *Service) storeTrustedRoots(ctx context.Context, roots []string) error {
	raw, err := json.Marshal(roots)
	if err != nil {
		return err
	}
	if err := s.store.SetSetting(ctx, skillSettingTrustedRoots, string(raw)); err != nil {
		return err
	}
	s.invalidateSkillsCache()
	return nil
}

// skillRoots resolves every visible skill directory: user trees from the
// home folder plus one entry per known project, sorted for stable collision
// priority. Untrusted project folders stay listed (the scanner reports them
// as needing trust) but are never read.
func (s *Service) skillRoots(ctx context.Context) (skills.Roots, error) {
	var roots skills.Roots
	home, err := os.UserHomeDir()
	if err != nil {
		return roots, err
	}
	roots.UserSasmita = filepath.Join(home, ".sasmita", "skills")
	settings, err := s.GetSkillSettings(ctx)
	if err != nil {
		return roots, err
	}
	if settings.IncludeGlobalAgents {
		roots.UserAgents = filepath.Join(home, ".agents", "skills")
	}
	trusted := make(map[string]bool, len(settings.TrustedRoots))
	for _, r := range settings.TrustedRoots {
		trusted[filepath.Clean(r)] = true
	}
	roots.IsTrusted = func(root string) bool { return trusted[filepath.Clean(root)] }
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return roots, err
	}
	seen := map[string]bool{}
	for _, p := range projects {
		root := projectRoot(p.RootURI)
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		roots.Projects = append(roots.Projects, skills.ProjectSkills{
			Root:       root,
			SasmitaDir: filepath.Join(root, ".sasmita", "skills"),
			AgentsDir:  filepath.Join(root, ".agents", "skills"),
		})
	}
	sort.Slice(roots.Projects, func(i, j int) bool { return roots.Projects[i].Root < roots.Projects[j].Root })
	return roots, nil
}

// skillNoteLines builds progressive-disclosure lines for the context-note
// tail (ticket #179): a light catalog plus one <skill_content> block per
// active skill. The catalog excludes disable-model-invocation and internal
// skills; activation is explicit (request SkillIDs union mode SkillIDs) and
// visible packs are limited to the user's trees plus this conversation's
// project, so one project's packs never leak into another's context.
func (s *Service) skillNoteLines(ctx context.Context, projectID string, modeSkillIDs, reqSkillIDs []string) []string {
	report, err := s.ListSkills(ctx)
	if err != nil {
		return nil
	}
	var root string
	if strings.TrimSpace(projectID) != "" {
		if p, err := s.store.GetProject(ctx, projectID); err == nil {
			root = projectRoot(p.RootURI)
		}
	}
	var catalog []string
	for name, e := range report.Skills {
		if !s.skillVisible(e, root) || e.DisableModelInvocation || e.Internal {
			continue
		}
		catalog = append(catalog, name+" — "+truncateNote(e.Description, 200))
	}
	var lines []string
	if len(catalog) > 0 {
		sort.Strings(catalog)
		lines = append(lines, "available_skills: "+strings.Join(catalog, "; "))
	}
	wanted := map[string]bool{}
	for _, id := range append(append([]string(nil), modeSkillIDs...), reqSkillIDs...) {
		if n := strings.TrimSpace(id); n != "" {
			wanted[n] = true
		}
	}
	active := make([]string, 0, len(wanted))
	for n := range wanted {
		active = append(active, n)
	}
	sort.Strings(active)
	for _, n := range active {
		e, ok := report.Skills[n]
		if !ok || !s.skillVisible(e, root) {
			continue
		}
		block := "<skill_content name=\"" + e.Name + "\">\n" + e.Body + "\n</skill_content>"
		if res := skills.ListResources(e.Dir); len(res) > 0 {
			block += "\nskill_resources: " + strings.Join(res, ", ")
		}
		lines = append(lines, block)
	}
	return lines
}

// skillVisible limits a skill entry to the user's own trees plus the given
// project root. Project entries carry absolute skill dirs under their root;
// anything else fails closed.
func (s *Service) skillVisible(e skills.Entry, root string) bool {
	switch e.Source {
	case skills.SourceUserSasmita, skills.SourceUserAgents:
		return true
	}
	if strings.TrimSpace(root) == "" {
		return false
	}
	rel, err := filepath.Rel(root, e.Dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
