// Package skills parses portable SKILL.md instruction packs
// (agentskills.io / skills.sh) with progressive disclosure in mind.
//
// A skill is one directory holding a SKILL.md file: YAML frontmatter with at
// least name and description, then Markdown instructions. Parsing is pure Go
// (stdlib delimiter split + gopkg.in/yaml.v3) and lenient at runtime: a
// missing name or description rejects the file, while a mismatched directory
// name or an over-long name only warns and still loads. Control characters
// are stripped from every metadata string before it can reach a prompt or
// the UI.
package skills

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Bounds keep one hostile file from exhausting memory. The frontmatter cap
// covers metadata only; the file cap covers frontmatter plus instructions.
const (
	MaxFrontmatterBytes = 64 * 1024
	MaxSkillFileBytes   = 512 * 1024
	MaxDescriptionRunes = 1024
	MaxNameRunes        = 64
)

var (
	// ErrNoFrontmatter means the file does not start with a strict YAML
	// document marker. Markers such as ---js or ---toml are rejected so a
	// non-YAML frontmatter can never be misread as metadata.
	ErrNoFrontmatter = errors.New("missing strict --- YAML frontmatter")
	// ErrTooLarge means a bound above was exceeded.
	ErrTooLarge = errors.New("skill file exceeds size bound")
	// ErrMissingField means a required frontmatter field is empty.
	ErrMissingField = errors.New("required frontmatter field is empty")
)

// SkillSource records which scan root a skill won from. Project roots beat
// user roots, and .sasmita beats .agents inside each level.
type SkillSource string

const (
	SourceProjectSasmita SkillSource = "project-sasmita"
	SourceProjectAgents  SkillSource = "project-agents"
	SourceUserSasmita    SkillSource = "user-sasmita"
	SourceUserAgents     SkillSource = "user-agents"
)

// Skill is one parsed SKILL.md: sanitized metadata plus the raw Markdown
// body. AllowedTools is a hint for the UI only; policy never reads it.
type Skill struct {
	Name                   string
	Description            string
	License                string
	Compatibility          string
	Metadata               map[string]string
	AllowedTools           []string
	Tags                   []string
	Version                string
	Author                 string
	DisableModelInvocation bool
	Internal               bool
	Body                   string
	Dir                    string
	Source                 SkillSource
}

// AllowedTools accepts the core spec's space-separated string
// ("Read Bash(git:*)") as well as a YAML sequence (["Read", "Bash"]).
type AllowedTools []string

// UnmarshalYAML implements yaml.Unmarshaler.
func (a *AllowedTools) UnmarshalYAML(value *yaml.Node) error {
	var single string
	if err := value.Decode(&single); err == nil {
		*a = splitTools(single)
		return nil
	}
	var list []any
	if err := value.Decode(&list); err != nil {
		return err
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s := stringifyScalar(item); s != "" {
			out = append(out, s)
		}
	}
	*a = out
	return nil
}

// StringList accepts either one scalar or a YAML sequence of scalars.
type StringList []string

// UnmarshalYAML implements yaml.Unmarshaler.
func (l *StringList) UnmarshalYAML(value *yaml.Node) error {
	var single any
	if err := value.Decode(&single); err != nil {
		return err
	}
	switch v := single.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := stringifyScalar(item); s != "" {
				out = append(out, s)
			}
		}
		*l = out
	default:
		if s := stringifyScalar(v); s != "" {
			*l = []string{s}
		}
	}
	return nil
}

// OptBool accepts a YAML bool as well as common truthy/falsy spellings, so a
// hand-written disable-model-invocation: "true" still parses.
type OptBool bool

// UnmarshalYAML implements yaml.Unmarshaler.
func (b *OptBool) UnmarshalYAML(value *yaml.Node) error {
	var direct bool
	if err := value.Decode(&direct); err == nil {
		*b = OptBool(direct)
		return nil
	}
	var raw any
	if err := value.Decode(&raw); err != nil {
		return err
	}
	*b = OptBool(parseTruth(stringifyScalar(raw)))
	return nil
}

type frontmatter struct {
	Name                   string         `yaml:"name"`
	Description            string         `yaml:"description"`
	License                any            `yaml:"license"`
	Compatibility          any            `yaml:"compatibility"`
	Metadata               map[string]any `yaml:"metadata"`
	AllowedTools           AllowedTools   `yaml:"allowed-tools"`
	Tags                   StringList     `yaml:"tags"`
	Version                any            `yaml:"version"`
	Author                 any            `yaml:"author"`
	DisableModelInvocation OptBool        `yaml:"disable-model-invocation"`
}

// SplitFrontmatter cuts data into its YAML frontmatter and Markdown body. The
// file must start with a line holding exactly ---; anything else on that
// line (---js, ---toml) is rejected. The first later line holding exactly
// --- closes the frontmatter, so Markdown horizontal rules in the body are
// safe.
func SplitFrontmatter(data []byte) (front, body []byte, err error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.SplitAfter(text, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], "\n") != "---" {
		return nil, nil, ErrNoFrontmatter
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(strings.TrimRight(lines[i], "\n")) == "---" {
			front = []byte(strings.Join(lines[1:i], ""))
			rest := strings.Join(lines[i+1:], "")
			body = []byte(strings.TrimPrefix(rest, "\n"))
			if len(front) > MaxFrontmatterBytes {
				return nil, nil, fmt.Errorf("%w: frontmatter", ErrTooLarge)
			}
			return front, body, nil
		}
	}
	return nil, nil, ErrNoFrontmatter
}

// ReadSkillFile reads dir/SKILL.md with byte caps and parses it. dirName is
// the skill directory base name used for the mismatch-directory warning.
func ReadSkillFile(dir string) (Skill, []string, error) {
	f, err := os.Open(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return Skill{}, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSkillFileBytes+1))
	if err != nil {
		return Skill{}, nil, err
	}
	if len(data) > MaxSkillFileBytes {
		return Skill{}, nil, fmt.Errorf("%w: SKILL.md", ErrTooLarge)
	}
	return Parse(filepath.Base(dir), data)
}

// Parse validates and sanitizes one SKILL.md document. dirName is the
// containing directory base name. It returns warnings alongside the skill;
// warnings never block loading.
func Parse(dirName string, data []byte) (Skill, []string, error) {
	data = stripBOM(data)
	if len(data) > MaxSkillFileBytes {
		return Skill{}, nil, fmt.Errorf("%w: SKILL.md", ErrTooLarge)
	}
	front, body, err := SplitFrontmatter(data)
	if err != nil {
		return Skill{}, nil, err
	}
	var fm frontmatter
	front = stripFrontmatterControls(front)
	if err := yaml.Unmarshal(front, &fm); err != nil {
		// Lenient fallback for one common hand-authoring mistake: an
		// unquoted colon inside a single-line description. Quote that line
		// and retry once instead of dropping the skill.
		quoted, ok := quoteDescriptionLine(string(front))
		if !ok {
			return Skill{}, nil, fmt.Errorf("frontmatter: %w", err)
		}
		if err := yaml.Unmarshal([]byte(quoted), &fm); err != nil {
			return Skill{}, nil, fmt.Errorf("frontmatter: %w", err)
		}
	}
	var warnings []string
	name := sanitizeSingleLine(fm.Name)
	if name == "" {
		return Skill{}, nil, fmt.Errorf("%w: name", ErrMissingField)
	}
	if name != dirName {
		warnings = append(warnings, fmt.Sprintf("name %q does not match directory %q", name, dirName))
	}
	if runeLen(name) > MaxNameRunes {
		warnings = append(warnings, fmt.Sprintf("name %q exceeds %d characters", name, MaxNameRunes))
	}
	if reason := invalidNameReason(name); reason != "" {
		warnings = append(warnings, fmt.Sprintf("name %q %s", name, reason))
	}
	description := sanitizeSingleLine(fm.Description)
	if description == "" {
		return Skill{}, nil, fmt.Errorf("%w: description", ErrMissingField)
	}
	if runeLen(description) > MaxDescriptionRunes {
		warnings = append(warnings, fmt.Sprintf("description exceeds %d characters; truncated", MaxDescriptionRunes))
		description = truncateRunes(description, MaxDescriptionRunes)
	}
	metadata := make(map[string]string, len(fm.Metadata)+2)
	for k, v := range fm.Metadata {
		key := sanitizeSingleLine(k)
		if key == "" {
			continue
		}
		if s := stringifyScalar(v); s != "" {
			metadata[key] = sanitizeSingleLine(s)
		}
	}
	version := sanitizeSingleLine(stringifyScalar(fm.Version))
	if version == "" {
		version = metadata["version"]
	} else if metadata["version"] == "" {
		metadata["version"] = version
	}
	author := sanitizeSingleLine(stringifyScalar(fm.Author))
	if author == "" {
		author = metadata["author"]
	} else if metadata["author"] == "" {
		metadata["author"] = author
	}
	skill := Skill{
		Name:                   name,
		Description:            description,
		License:                sanitizeSingleLine(stringifyScalar(fm.License)),
		Compatibility:          sanitizeSingleLine(stringifyScalar(fm.Compatibility)),
		Metadata:               metadata,
		AllowedTools:           sanitizeList([]string(fm.AllowedTools), 64, 128),
		Tags:                   sanitizeList([]string(fm.Tags), 32, 64),
		Version:                version,
		Author:                 author,
		DisableModelInvocation: bool(fm.DisableModelInvocation),
		Internal:               parseTruth(metadata["internal"]),
		Body:                   strings.TrimSpace(string(body)),
		Dir:                    dirName,
	}
	return skill, warnings, nil
}

func stripBOM(data []byte) []byte {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:]
	}
	return data
}

// stripFrontmatterControls removes the C0 controls (and DEL) that YAML
// forbids in source text, except tab and newline which shape the document.
// Scalar sanitizing still runs after parsing; this only lets the parser see
// the file at all.
func stripFrontmatterControls(front []byte) []byte {
	return []byte(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, string(front)))
}

// quoteDescriptionLine single-quotes a bare single-line description value so
// one retry can survive "description: Use when: ...". It reports false when
// the value is already quoted, block-styled, or a collection.
func quoteDescriptionLine(front string) (string, bool) {
	lines := strings.Split(front, "\n")
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(trimmed, "description:") {
			continue
		}
		indent := line[:len(line)-len(trimmed)]
		value := strings.TrimSpace(strings.TrimPrefix(trimmed, "description:"))
		if value == "" || strings.HasPrefix(value, "'") || strings.HasPrefix(value, `"`) ||
			strings.HasPrefix(value, ">") || strings.HasPrefix(value, "|") || strings.HasPrefix(value, "[") {
			return "", false
		}
		lines[i] = indent + "description: '" + strings.ReplaceAll(value, "'", "''") + "'"
		return strings.Join(lines, "\n"), true
	}
	return "", false
}

// sanitizeSingleLine strips control characters and collapses the value to one
// whitespace-separated line, so prompt and UI strings stay printable.
func sanitizeSingleLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func sanitizeList(items []string, maxItems, maxRunes int) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s := sanitizeSingleLine(item); s != "" {
			if runeLen(s) > maxRunes {
				s = truncateRunes(s, maxRunes)
			}
			out = append(out, s)
			if len(out) >= maxItems {
				break
			}
		}
	}
	return out
}

func splitTools(s string) []string {
	return strings.Fields(sanitizeSingleLine(s))
}

// stringifyScalar mirrors skills-ref/parser.py: scalar metadata values become
// strings, keyed collections become JSON, nil becomes "".
func stringifyScalar(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", v)
	}
}

func parseTruth(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "on":
		return true
	}
	return false
}

// InvalidNameReason reports why a skill name breaks the kebab-case convention
// (lowercase alphanumeric plus interior single dashes). Empty means valid.
// Save paths reuse the parser's rule so written packs always scan back.
func InvalidNameReason(name string) string {
	return invalidNameReason(name)
}

// invalidNameReason reports why a skill name breaks the kebab-case convention
// (lowercase alphanumeric plus interior single dashes). Empty means valid.
func invalidNameReason(name string) string {
	if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") {
		return "must not start or end with '-'"
	}
	if strings.Contains(name, "--") {
		return "must not contain '--'"
	}
	for _, r := range name {
		if r == '-' {
			continue
		}
		if unicode.IsLetter(r) && !unicode.IsLower(r) {
			return "must be lowercase"
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return "must contain only letters, digits and '-'"
		}
	}
	return ""
}

func runeLen(s string) int { return len([]rune(s)) }

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
