//go:build ignore

// Runs every single statement of the .sql files below <dir> through several configs, bare and
// wrapped in DO $$ BEGIN … END $$;, and reports output that does not parse, is not idempotent,
// changes a string constant or (for configs given as fp:<file>) changes the parse tree. Single
// statements make small test cases. The checks are those of the option sweep (internal/sweep).
// Usage: go run scripts/stmt_matrix.go <dir> <max-reports> <config.yaml|templates/x.yaml|fp:config.yaml>...
//
//	go run scripts/stmt_matrix.go -check <config> <file.sql>   prints what is wrong with one file, or "ok"
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
	"github.com/heptau/pg_procrustes/internal/sweep"
)

func check(cfgPath, file string) {
	c, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("config-error")
		return
	}
	b, _ := os.ReadFile(file)
	switch kind := sweep.Check(c, true, string(b)); kind {
	case "":
		fmt.Println("ok")
	case sweep.Skip:
		fmt.Println("input-error")
	default:
		fmt.Println(kind)
	}
}

func main() {
	if os.Args[1] == "-check" {
		check(os.Args[2], os.Args[3])
		return
	}
	dir := os.Args[1]
	max, _ := strconv.Atoi(os.Args[2])
	cfgs := map[string]*config.Config{}
	fpCfg := map[string]bool{} // "fp:file.yaml": the output must keep the parse tree (configs that rewrite no tokens)
	var names []string
	for _, p := range os.Args[3:] {
		if strings.HasPrefix(p, "fp:") {
			p = strings.TrimPrefix(p, "fp:")
			fpCfg[p] = true
		}
		c, err := config.Load(p)
		if err != nil {
			panic(err)
		}
		cfgs[p] = c
		names = append(names, p)
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".sql") {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	type job struct{ file, text string }
	var jobs []job
	seen := map[string]bool{}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, t := range sweep.Statements(string(b)) {
			k := strings.Join(strings.Fields(t), " ")
			if seen[k] {
				continue
			}
			seen[k] = true
			jobs = append(jobs, job{f, t})
		}
	}
	fmt.Printf("%d statements, %d configs\n", len(jobs), len(names))
	var mu sync.Mutex
	counts := map[string]int{}
	reports := 0
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			for _, n := range names {
				for w, in := range sweep.Variants(j.text) {
					kind := sweep.Check(cfgs[n], fpCfg[n] && w == 0, in)
					if kind == "" || kind == sweep.Skip {
						continue
					}
					mu.Lock()
					counts[kind+" "+filepath.Base(n)]++
					if reports < max {
						reports++
						out, _ := formatForReport(cfgs[n], in)
						fmt.Printf("=== %s [%s] wrap=%v  %s\n--- in\n%s--- out\n%s\n", kind, n, w == 1, j.file, in, out)
					}
					mu.Unlock()
				}
			}
		}(j)
	}
	wg.Wait()
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%6d  %s\n", counts[k], k)
	}
	if len(keys) == 0 {
		fmt.Println("no problems")
	}
}

func formatForReport(c *config.Config, in string) (string, error) {
	return formatter.Format(in, c)
}
