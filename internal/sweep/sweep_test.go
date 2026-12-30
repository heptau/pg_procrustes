package sweep_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/internal/sweep"
)

// The option sweep formats a small corpus of statements (testdata/corpus, chosen by
// scripts/corpus_select.go so that it reaches all the code the big real-world corpora reach)
// with sets of configs that cover the option space, and checks the output: it parses, it is
// idempotent, string constants are untouched and (for configs that only change the layout) the
// parse tree is the same. A failure is shrunk to a minimal statement and config and saved in
// testdata/failures, where TestSweepFailures keeps it as a regression case.
//
//	go test ./internal/sweep/                  # pairwise cover of the options (seconds)
//	go test ./internal/sweep/ -short           # same, one pass less: pairwise only
//	go test ./internal/sweep/ -run FailuresOnly -v   # only the saved cases after a fix
var (
	saveFailures = flag.Bool("save", true, "save shrunk failures to testdata/failures")
	maxFailures  = flag.Int("max-failures", 8, "stop a sweep after this many failures")
)

const (
	corpusDir   = "testdata/corpus"
	failuresDir = "testdata/failures"
	refConfig   = "../../.pg_procrustes.yaml"
)

type namedCfg struct {
	name string
	a    sweep.Assignment
	cfg  *config.Config
}

func loadSpace(t *testing.T) *sweep.Space {
	t.Helper()
	s, err := sweep.LoadSpace(refConfig)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Keys) < 80 { // the comments of the reference config are the source of truth
		t.Fatalf("only %d options found in %s: did its comment format change?", len(s.Keys), refConfig)
	}
	return s
}

func build(t *testing.T, as []sweep.Assignment, prefix string) []namedCfg {
	t.Helper()
	out := make([]namedCfg, len(as))
	for i, a := range as {
		cfg, err := a.Config()
		if err != nil {
			t.Fatalf("%s%d (%s): %v", prefix, i, a.Describe(), err)
		}
		out[i] = namedCfg{fmt.Sprintf("%s%03d", prefix, i), a, cfg}
	}
	return out
}

func corpus(t *testing.T) []string {
	t.Helper()
	stmts, err := sweep.LoadCorpus(corpusDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) == 0 {
		t.Skip("no corpus in " + corpusDir + " (go run -cover scripts/corpus_select.go …)")
	}
	return stmts
}

// run checks every statement, bare and wrapped in DO $$ … $$, with every config.
func run(t *testing.T, stmts []string, cfgs []namedCfg) {
	t.Helper()
	var failed atomic.Int32
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for _, st := range stmts {
		wg.Add(1)
		sem <- struct{}{}
		go func(st string) {
			defer wg.Done()
			defer func() { <-sem }()
			for _, c := range cfgs {
				if int(failed.Load()) >= *maxFailures {
					return
				}
				for _, in := range sweep.Variants(st) {
					kind := sweep.Check(c.cfg, true, in)
					if kind == "" || kind == sweep.Skip {
						continue
					}
					if int(failed.Add(1)) > *maxFailures {
						return
					}
					a, min := sweep.Shrink(c.a, in, kind, true)
					msg := fmt.Sprintf("%s [%s]\n--- config: %s\n--- statement:\n%s", kind, c.name, a.Describe(), min)
					mu.Lock()
					if *saveFailures {
						if base, err := sweep.Save(failuresDir, kind, a, min); err == nil {
							msg += "\n--- saved: " + base + ".{sql,yaml}"
						}
					}
					t.Error(msg)
					mu.Unlock()
				}
			}
		}(st)
	}
	wg.Wait()
	if n := failed.Load(); int(n) >= *maxFailures {
		t.Logf("stopped after %d failures (-max-failures)", *maxFailures)
	}
}

func TestSweepPairwise(t *testing.T) {
	space := loadSpace(t)
	cfgs := append(build(t, space.Pairwise(1), "p"), build(t, space.TokenRules().Pairwise(1), "t")...)
	run(t, corpus(t), cfgs)
}

func TestSweepOneFactor(t *testing.T) {
	if testing.Short() {
		t.Skip("every single option value: use without -short")
	}
	cfgs := build(t, loadSpace(t).OneFactor(), "o")
	run(t, corpus(t), cfgs)
}

// TestSweepFailuresOnly checks the cases saved by earlier sweeps (shrunk statement + the options
// that matter). They stay as regression tests after the fix.
func TestSweepFailuresOnly(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(failuresDir, "*.sql"))
	for _, f := range files {
		base := strings.TrimSuffix(f, ".sql")
		t.Run(filepath.Base(base), func(t *testing.T) {
			cfg, err := config.Load(base + ".yaml")
			if err != nil {
				t.Fatal(err)
			}
			in, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if kind := sweep.Check(cfg, true, string(in)); kind != "" && kind != sweep.Skip {
				t.Errorf("%s\n%s", kind, in)
			}
		})
	}
}
