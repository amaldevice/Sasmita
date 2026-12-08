package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/skills"
)

// Skill output bounds. Bodies stay metadata-light: oversized output never
// leaves the registry, it becomes an artifact plus a short summary.
const (
	skillOutputCap       = 4096
	skillResourceMaxRead = 16 * 1024
)

// SkillLookup resolves one skill by name with the same trust gate and
// collision priority as the list path. Implementations fail closed: unknown
// or invisible names return an error and the tool reports them as unknown.
type SkillLookup interface {
	GetSkill(ctx context.Context, projectID, name string) (skills.Entry, error)
}

type activateSkillTool struct {
	lookup SkillLookup
}

const activateSkillInputSchema = `{"type":"object","additionalProperties":false,"required":["name"],` +
	`"properties":{"name":{"type":"string","minLength":1,"maxLength":64}}}`

func (activateSkillTool) Spec() Spec {
	return Spec{
		Name: "activate_skill",
		Description: "Load one custom SKILL.md instruction pack by name. " +
			"Returns the skill body wrapped in <skill_content> plus its Tier 3 resource list. " +
			"Use the available_skills catalog from context for names; unknown names fail.",
		InputSchema: json.RawMessage(activateSkillInputSchema),
		Risk:        RiskReadOnly, Timeout: 5 * time.Second, MaxOutputBytes: skillOutputCap,
	}
}

func (t activateSkillTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return "", fmt.Errorf("name is required")
	}
	if t.lookup == nil {
		return "", fmt.Errorf("skill index is not configured")
	}
	var projectID string
	if scope, ok := ScopeFrom(ctx); ok {
		projectID = scope.ProjectID
	}
	entry, err := t.lookup.GetSkill(ctx, projectID, name)
	if err != nil {
		return "", fmt.Errorf("unknown skill %q", name)
	}
	var out strings.Builder
	out.WriteString("<skill_content name=\"" + entry.Name + "\">\n")
	out.WriteString(entry.Body)
	out.WriteString("\n</skill_content>")
	if res := skills.ListResources(entry.Dir); len(res) > 0 {
		out.WriteString("\nskill_resources: " + strings.Join(res, ", "))
	}
	return out.String(), nil
}

type readSkillResourceTool struct {
	lookup SkillLookup
}

const readSkillResourceInputSchema = `{"type":"object","additionalProperties":false,"required":["skill","path"],` +
	`"properties":{"skill":{"type":"string","minLength":1,"maxLength":64},` +
	`"path":{"type":"string","minLength":1,"maxLength":260}}}`

func (readSkillResourceTool) Spec() Spec {
	return Spec{
		Name: "read_skill_resource",
		Description: "Read one file under a skill's references/, scripts/ or assets/ subtree. " +
			"Paths stay inside the skill directory; symlinks escaping it fail.",
		InputSchema: json.RawMessage(readSkillResourceInputSchema),
		Risk:        RiskReadOnly, Timeout: 5 * time.Second, MaxOutputBytes: skillOutputCap,
	}
}

func (t readSkillResourceTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Skill string `json:"skill"`
		Path  string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	skillName := strings.TrimSpace(in.Skill)
	rel := strings.TrimSpace(in.Path)
	if skillName == "" || rel == "" {
		return "", fmt.Errorf("skill and path are required")
	}
	if t.lookup == nil {
		return "", fmt.Errorf("skill index is not configured")
	}
	cleaned, err := cleanSkillResourcePath(rel)
	if err != nil {
		return "", err
	}
	var projectID string
	if scope, ok := ScopeFrom(ctx); ok {
		projectID = scope.ProjectID
	}
	entry, err := t.lookup.GetSkill(ctx, projectID, skillName)
	if err != nil {
		return "", fmt.Errorf("unknown skill %q", skillName)
	}
	target, err := containSkillPath(entry.Dir, cleaned)
	if err != nil {
		return "", err
	}
	file, err := os.Open(target)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, skillResourceMaxRead+1))
	if err != nil {
		return "", err
	}
	if len(data) > skillResourceMaxRead {
		return "", fmt.Errorf("skill resource exceeds %d bytes", skillResourceMaxRead)
	}
	return string(data), nil
}

// cleanSkillResourcePath keeps Tier 3 reads inside references/, scripts/ and
// assets/. Absolute paths, .. segments, hidden entries and SKILL.md itself
// fail closed.
func cleanSkillResourcePath(rel string) (string, error) {
	if filepath.IsAbs(rel) || filepath.IsAbs(filepath.FromSlash(rel)) {
		return "", fmt.Errorf("skill resource path must be relative")
	}
	slashed := filepath.ToSlash(strings.TrimSpace(rel))
	slashed = strings.TrimPrefix(slashed, "./")
	if slashed == "" || slashed == "SKILL.md" || slashed == "skill.md" {
		return "", fmt.Errorf("skill resource path is not readable")
	}
	parts := strings.Split(slashed, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("skill resource path must not contain %q", part)
		}
	}
	switch parts[0] {
	case "references", "scripts", "assets":
	default:
		return "", fmt.Errorf("skill resource must be under references/, scripts/ or assets/")
	}
	return filepath.FromSlash(slashed), nil
}

// containSkillPath resolves symlinks on both sides before containment is
// checked, mirroring fileTool.resolve. The skill directory itself is the only
// allowed root.
func containSkillPath(skillDir, rel string) (string, error) {
	if strings.TrimSpace(skillDir) == "" {
		return "", fmt.Errorf("skill directory is not configured")
	}
	candidate := filepath.Join(skillDir, rel)
	target, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("skill resource %q is not readable", rel)
	}
	base, err := filepath.EvalSymlinks(skillDir)
	if err != nil {
		return "", fmt.Errorf("skill directory is not readable")
	}
	relToBase, err := filepath.Rel(base, target)
	if err != nil || relToBase == ".." || strings.HasPrefix(relToBase, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("skill resource %q escapes the skill directory", rel)
	}
	if info, err := os.Stat(target); err != nil || info.IsDir() {
		return "", fmt.Errorf("skill resource %q is not readable", rel)
	}
	return target, nil
}
