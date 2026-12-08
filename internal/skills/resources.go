package skills

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// resourceDirs are the Tier 3 subtrees read on demand, never eagerly.
var resourceDirs = []string{"references", "scripts", "assets"}

// ListResources returns up to 32 relative paths under a skill's references/,
// scripts/ and assets/ subtrees (two levels deep, no hidden entries). The
// model reads them one by one through read_skill_resource; the catalog only
// names them.
func ListResources(dir string) []string {
	var out []string
	for _, sub := range resourceDirs {
		root := filepath.Join(dir, sub)
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if path != root && (strings.HasPrefix(name, ".") || depth(root, path) >= 2) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return nil
			}
			out = append(out, filepath.ToSlash(rel))
			if len(out) >= 32 {
				return filepath.SkipDir
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}
