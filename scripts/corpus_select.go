//go:build ignore

// Picks, out of big corpora of real .sql files, the smallest set of statements that reaches the
// same code of the formatter as all of them, and writes it as the corpus of the option sweep
// (internal/sweep/testdata/corpus). Run it again after a big change of the formatter, not after
// every change.
//
// Every statement is formatted — bare and wrapped in DO $$ … $$ — with the pairwise config set of
// the sweep and the shipped templates; the blocks of code it executes are read from the coverage
// counters of this (instrumented) program; a greedy set cover then keeps the statements that
// add blocks nobody before them did (shorter statements first).
//
//	P=github.com/heptau/pg_procrustes
//	go build -cover -covermode=atomic -coverpkg=$P/formatter,$P/internal/layout,$P/config,command-line-arguments \
//	  -o /tmp/corpus_select scripts/corpus_select.go
//	GOCOVERDIR=$(mktemp -d) /tmp/corpus_select [-o internal/sweep/testdata/corpus] [-j 8] label=dir ...
//
// (or `make corpus-select DIRS="label=dir …"`). The program itself must be in -coverpkg
// (command-line-arguments), else the Go runtime has no coverage meta data to write.
//
// Source files that contain data of a customer must not be committed: the selected statements go to
// <out>/<label>.sql, so check them before they are added to the repository.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/coverage"
	"sort"
	"strings"
	"sync"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
	"github.com/heptau/pg_procrustes/internal/sweep"
)

type stmt struct {
	label, text string
	blocks      []int32 // ids of the covered blocks
}

func main() {
	out := flag.String("o", "internal/sweep/testdata/corpus", "output directory")
	jobs := flag.Int("j", runtime.NumCPU(), "parallel `go tool covdata` runs")
	ref := flag.String("ref", ".pg_procrustes.yaml", "reference config (option space)")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: corpus_select [-o dir] label=dir ...")
		os.Exit(2)
	}

	// configs
	space, err := sweep.LoadSpace(*ref)
	check(err)
	var cfgs []*config.Config
	for _, a := range space.Pairwise(1) {
		c, err := a.Config()
		check(err)
		cfgs = append(cfgs, c)
	}
	for _, t := range []string{"postgresql", "ai", "modern"} {
		c, err := config.Load("templates/" + t + ".yaml")
		check(err)
		cfgs = append(cfgs, c)
	}

	// statements: distinct by text, then one (the shortest) per token skeleton
	bySkel := map[string]*stmt{}
	seen := map[string]bool{}
	for _, arg := range flag.Args() {
		label, dir, ok := strings.Cut(arg, "=")
		if !ok {
			label, dir = filepath.Base(arg), arg
		}
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(p), ".sql") {
				return nil
			}
			b, _ := os.ReadFile(p)
			for _, t := range sweep.Statements(string(b)) {
				last := t[strings.LastIndexByte(t, '\n')+1:]
				if strings.Contains(last, "--") { // a ';' after it would be part of the comment
					continue
				}
				k := strings.Join(strings.Fields(t), " ")
				if seen[k] {
					continue
				}
				seen[k] = true
				sk := skeleton(t)
				if old, ok := bySkel[sk]; !ok || len(t) < len(old.text) {
					bySkel[sk] = &stmt{label: label, text: t}
				}
			}
			return nil
		})
	}
	var stmts []*stmt
	for _, s := range bySkel {
		stmts = append(stmts, s)
	}
	sort.Slice(stmts, func(i, j int) bool { return stmts[i].text < stmts[j].text })
	fmt.Printf("%d distinct statements, %d distinct skeletons, %d configs\n", len(seen), len(stmts), len(cfgs))

	// coverage of every statement
	tmp, err := os.MkdirTemp("", "corpus_select")
	check(err)
	defer os.RemoveAll(tmp)
	meta := filepath.Join(tmp, "meta")
	check(os.MkdirAll(meta, 0o755))
	check(coverage.WriteMetaDir(meta))
	metaFiles, _ := filepath.Glob(filepath.Join(meta, "covmeta.*"))
	if len(metaFiles) != 1 {
		fmt.Fprintln(os.Stderr, "no coverage meta data: run with `go run -cover -coverpkg=…` (see the top of this file)")
		os.Exit(1)
	}
	var (
		ids   = map[string]int32{}
		idsMu sync.Mutex
		wg    sync.WaitGroup
		work  = make(chan int, 64)
	)
	for w := 0; w < *jobs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				dir := filepath.Join(tmp, fmt.Sprint("c", i))
				prof := dir + ".txt"
				c := exec.Command("go", "tool", "covdata", "textfmt", "-pkg=github.com/heptau/pg_procrustes/...", "-i="+dir, "-o="+prof)
				if o, err := c.CombinedOutput(); err != nil {
					fmt.Fprintln(os.Stderr, "covdata:", err, string(o))
					os.Exit(1)
				}
				f, err := os.Open(prof)
				check(err)
				sc := bufio.NewScanner(f)
				idsMu.Lock()
				for sc.Scan() {
					line := sc.Text()
					if !strings.HasPrefix(line, "github.com/heptau/pg_procrustes/") || strings.HasSuffix(line, " 0") {
						continue
					}
					id, ok := ids[line[:strings.LastIndexByte(line, ' ')]]
					if !ok {
						id = int32(len(ids))
						ids[line[:strings.LastIndexByte(line, ' ')]] = id
					}
					stmts[i].blocks = append(stmts[i].blocks, id)
				}
				idsMu.Unlock()
				f.Close()
				os.RemoveAll(dir)
				os.Remove(prof)
			}
		}()
	}
	for i, s := range stmts {
		check(coverage.ClearCounters())
		for _, c := range cfgs {
			for _, in := range sweep.Variants(s.text) {
				formatter.Format(in, c)
			}
		}
		dir := filepath.Join(tmp, fmt.Sprint("c", i))
		check(os.MkdirAll(dir, 0o755))
		check(coverage.WriteCountersDir(dir))
		check(os.Symlink(metaFiles[0], filepath.Join(dir, filepath.Base(metaFiles[0]))))
		work <- i
		if i%200 == 0 {
			fmt.Printf("  %d/%d\n", i, len(stmts))
		}
	}
	close(work)
	wg.Wait()

	// greedy set cover
	total := map[int32]bool{}
	for _, s := range stmts {
		for _, b := range s.blocks {
			total[b] = true
		}
	}
	covered := map[int32]bool{}
	var picked []*stmt
	for len(covered) < len(total) {
		var best *stmt
		bestGain := 0
		for _, s := range stmts {
			g := 0
			for _, b := range s.blocks {
				if !covered[b] {
					g++
				}
			}
			if g > bestGain || g == bestGain && g > 0 && len(s.text) < len(best.text) {
				best, bestGain = s, g
			}
		}
		for _, b := range best.blocks {
			covered[b] = true
		}
		picked = append(picked, best)
	}
	fmt.Printf("%d code blocks reached; %d statements cover them all\n", len(total), len(picked))

	// write
	byLabel := map[string][]string{}
	for _, s := range picked {
		byLabel[s.label] = append(byLabel[s.label], s.text)
	}
	check(os.MkdirAll(*out, 0o755))
	old, _ := filepath.Glob(filepath.Join(*out, "*.sql"))
	for _, f := range old {
		os.Remove(f)
	}
	for label, list := range byLabel {
		sort.Strings(list)
		var sb strings.Builder
		for _, t := range list {
			sb.WriteString(t + "\n;\n\n")
		}
		check(os.WriteFile(filepath.Join(*out, label+".sql"), []byte(sb.String()), 0o644))
		fmt.Printf("  %s: %d statements\n", label, len(list))
	}
}

// skeleton is the statement with its identifiers, numbers and strings replaced by their kind:
// statements of the same shape have one.
func skeleton(sql string) string {
	res, err := pg_query.Scan(sql)
	if err != nil {
		return sql
	}
	var sb strings.Builder
	for _, t := range res.Tokens {
		if t.KeywordKind != pg_query.KeywordKind_NO_KEYWORD {
			sb.WriteString(strings.ToLower(sql[t.Start:t.End]))
		} else if tx := sql[t.Start:t.End]; len(tx) == 1 && !strings.ContainsAny(tx, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789") {
			sb.WriteString(tx)
		} else {
			sb.WriteString(t.Token.String())
		}
		sb.WriteByte(' ')
	}
	return sb.String()
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
