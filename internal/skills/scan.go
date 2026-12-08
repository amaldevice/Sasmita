package skills

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Bounds keep discovery cheap and predictable: shallow walks, skipped vendor
// trees, and a hard cap on parsed packs per scan.
const (
	maxScanDepth  = 5
	maxSkillsScan = 200
	maxLoadWarns  = 50
)

// skipScanDirs mirrors the practical client rule: never descend into version
// control, dependency, build or cache trees, nor hidden directories.
var skipScanDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "build": true, "__pycache__": true,
}

// ProjectSkills names one project's two skill roots. Empty strings mean the
// directory is absent; Scan skips missing roots silently.
type ProjectSkills struct {
	Root       string
	SasmitaDir string
	AgentsDir  string
}

// Roots is the full scan input, already resolved to absolute directories.
// Project roots are trust-gated; user roots are the user's own tree.
type Roots struct {
	Projects    []ProjectSkills
	UserSasmita string
	UserAgents  string
	// IsTrusted reports whether a project root passed the trust gate. A nil
	// predicate trusts nothing, so external folders stay unscanned until
	// the user approves them.
	IsTrusted func(root string) bool
}

// Entry is one winning skill: parsed metadata plus where it came from.
type Entry struct {
	Skill
	Warnings []string
	Dir      string
}

// Report is the scan outcome. Skills holds the collision winners by name;
// NeedsTrust names project roots that hold skill directories but are not
// trusted yet, so the UI can prompt instead of silently hiding them.
type Report struct {
	Skills       map[string]Entry
	NeedsTrust   []string
	LoadWarnings []string
}

// Scan walks every root and returns the collision winners. Priority is
// project over user and .sasmita over .agents: the first name seen wins, so
// callers must pass Projects in a stable order (appsvc sorts by root).
func Scan(roots Roots) Report {
	out := Report{Skills: map[string]Entry{}}
	budget := maxSkillsScan
	scanOne := func(dir string, source SkillSource) {
		if dir == "" || budget <= 0 {
			return
		}
		entries, warns := scanDir(dir, source, &budget)
		out.LoadWarnings = append(out.LoadWarnings, warns...)
		for _, e := range entries {
			if _, taken := out.Skills[e.Skill.Name]; taken {
				continue
			}
			out.Skills[e.Skill.Name] = e
		}
	}
	for _, p := range roots.Projects {
		root := filepath.Clean(p.Root)
		if !roots.trusted(root) {
			if hasSkillDir(p.SasmitaDir) || hasSkillDir(p.AgentsDir) {
				out.NeedsTrust = append(out.NeedsTrust, root)
			}
			continue
		}
		scanOne(p.SasmitaDir, SourceProjectSasmita)
		scanOne(p.AgentsDir, SourceProjectAgents)
	}
	scanOne(roots.UserSasmita, SourceUserSasmita)
	scanOne(roots.UserAgents, SourceUserAgents)
	sort.Strings(out.NeedsTrust)
	return out
}

func (r Roots) trusted(root string) bool {
	return r.IsTrusted != nil && r.IsTrusted(root)
}

func hasSkillDir(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

// scanDir parses every SKILL.md under dir, bounded by depth, skip rules and
// the shared budget. A broken file never stops the walk; it is recorded in
// the package-level warning sink passed back through Report by the caller.
//
// The budget pointer is shared across roots so one giant tree cannot starve
// the others; scanDir decrements it per parsed pack.
func scanDir(dir string, source SkillSource, budget *int) (entries []Entry, warns []string) {
	rootInfo, err := os.Stat(dir)
	if err != nil || !rootInfo.IsDir() {
		return nil, nil
	}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || *budget <= 0 {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != dir {
				if skipScanDirs[name] || strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				if depth(dir, path) > maxScanDepth {
					return filepath.SkipDir
				}
			}
			if path != dir && hasSkillFile(path) {
				*budget--
				skill, warnings, err := ReadSkillFile(path)
				if err != nil {
					if len(warns) < maxLoadWarns {
						warns = append(warns, path+": "+err.Error())
					}
					return filepath.SkipDir
				}
				skill.Source = source
				entries = append(entries, Entry{Skill: skill, Warnings: warnings, Dir: path})
				return filepath.SkipDir
			}
			return nil
		}
		return nil
	})
	return entries, warns
}

// depth counts separators in path relative to root: the root itself is 0.
func depth(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return maxScanDepth + 1
	}
	if rel == "." {
		return 0
	}
	return len(strings.Split(rel, string(filepath.Separator)))
}

func hasSkillFile(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "SKILL.md"))
	return err == nil && !info.IsDir()
}
