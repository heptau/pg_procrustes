package sweep

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Shrink reduces a failing case: it drops options from the assignment, then lines from the SQL,
// as long as the check still reports the same kind. fp is as in Check.
func Shrink(a Assignment, sql, kind string, fp bool) (Assignment, string) {
	still := func(a Assignment, sql string) bool {
		cfg, err := a.Config()
		return err == nil && Check(cfg, fp, sql) == kind
	}
	cur := Assignment{}
	for k, v := range a {
		cur[k] = v
	}
	for changed := true; changed; {
		changed = false
		keys := make([]string, 0, len(cur))
		for k := range cur {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			next := Assignment{}
			for k2, v := range cur {
				if k2 != k {
					next[k2] = v
				}
			}
			if still(next, sql) {
				cur, changed = next, true
			}
		}
	}
	lines := strings.Split(sql, "\n")
	for size := len(lines) / 2; size >= 1; size /= 2 {
		for i := 0; i+size <= len(lines); {
			cand := append(append([]string{}, lines[:i]...), lines[i+size:]...)
			if len(cand) > 0 && still(cur, strings.Join(cand, "\n")) {
				lines = cand
			} else {
				i += size
			}
		}
	}
	return cur, strings.Join(lines, "\n")
}

// Save writes a failing case as <dir>/<kind>-<hash>.sql and .yaml and returns the base path
// (an identical case is written once).
func Save(dir, kind string, a Assignment, sql string) (string, error) {
	h := sha1.Sum([]byte(kind + "\x00" + string(a.YAML()) + "\x00" + sql))
	base := filepath.Join(dir, fmt.Sprintf("%s-%s", kind, hex.EncodeToString(h[:])[:8]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(base+".sql", []byte(strings.TrimRight(sql, "\n")+"\n"), 0o644); err != nil {
		return "", err
	}
	return base, os.WriteFile(base+".yaml", a.YAML(), 0o644)
}
