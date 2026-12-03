package sweep

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadCorpus reads the .sql files below dir and returns their statements, without duplicates.
func LoadCorpus(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".sql") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	seen := map[string]bool{}
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for _, st := range Statements(string(b)) {
			k := strings.Join(strings.Fields(st), " ")
			if !seen[k] {
				seen[k] = true
				out = append(out, st)
			}
		}
	}
	return out, nil
}
