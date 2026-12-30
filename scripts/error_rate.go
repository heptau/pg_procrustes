//go:build ignore

// Measures how often the formatter fails on SQL and option combinations no test has seen: random
// statements of the .sql files below the given directories, each with a shipped template or a random
// value for EVERY option, as written or with its white space scrambled. The sample depends only on
// -seed, so two versions of the formatter can be compared on the same cases.
//
//	go run scripts/error_rate.go [-n 20000] [-seed 1] [-engine canonical] [-dep] [-show 3] [-save dir] <dir>...
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
	"github.com/heptau/pg_procrustes/internal/sweep"
)

type result struct {
	group, kind, name, in string
	a                     sweep.Assignment
}

// decided turns every "preserve" of an assignment into another value of the option.
func decided(a sweep.Assignment, sp *sweep.Space, r *rand.Rand) {
	for _, k := range sp.Keys {
		for a[k] == "preserve" || a[k] == "" || a[k] == "keep" {
			vals := sp.Values[k]
			a[k] = vals[r.Intn(len(vals))]
			if len(vals) == 1 {
				break
			}
		}
	}
}

// inputDependent reports whether the same SQL in other white space is formatted to another text.
func inputDependent(cfg *config.Config, in string, r *rand.Rand) bool {
	if strings.Contains(in, "--") || strings.Contains(in, "/*") || strings.Contains(in, "\n'") {
		return false
	}
	other := sweep.Scramble(in, r, false)
	x, e1 := formatter.Format(in, cfg)
	y, e2 := formatter.Format(other, cfg)
	return e1 == nil && e2 == nil && sweep.NoBlankLines(x) != sweep.NoBlankLines(y)
}

var final = flag.Bool("final", false, "count only what gets through to the user (Format, not a single pass)")

func check(cfg *config.Config, in string, fp bool) (kind string) {
	defer func() {
		if e := recover(); e != nil {
			kind = "panic"
		}
	}()
	kind = sweep.Check(cfg, fp, in)
	if kind != "" && kind != sweep.Skip && *final {
		// what the user gets: Format closes unstable passes and refuses changed trees
		out, err := formatter.Format(in, cfg)
		if err != nil {
			return kind
		}
		if again, err := formatter.Format(out, cfg); err == nil && again == out && kind == sweep.NotIdempotent {
			return ""
		}
	}
	return kind
}

func main() {
	n := flag.Int("n", 20000, "number of cases")
	seed := flag.Int64("seed", 1, "seed of the sample")
	show := flag.Int("show", 0, "failures to print per group (shrunk)")
	dep := flag.Bool("dep", false, "also check that the white space of the input does not change the result; no option is preserve")
	engine := flag.String("engine", "", "layout.engine for every config (classic | canonical)")
	save := flag.String("save", "", "directory for the shrunk failures that are shown")
	flag.Parse()

	space, err := sweep.LoadSpace(".pg_procrustes.yaml")
	if err != nil {
		panic(err)
	}
	r := rand.New(rand.NewSource(*seed))
	var stmts []string
	seen := map[string]bool{}
	for _, dir := range flag.Args() {
		var files []string
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".sql") {
				files = append(files, p)
			}
			return nil
		})
		sort.Strings(files)
		r.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
		if len(files) > 2500 {
			files = files[:2500]
		}
		for _, f := range files {
			b, _ := os.ReadFile(f)
			if len(b) > 1<<20 {
				continue
			}
			for _, s := range sweep.Statements(string(b)) {
				if k := strings.Join(strings.Fields(s), " "); !seen[k] {
					seen[k] = true
					stmts = append(stmts, s)
				}
			}
		}
	}
	type named struct {
		group, name string
		a           sweep.Assignment
		cfg         *config.Config
	}
	var cfgs []named
	for _, t := range []string{"postgresql", "ai", "modern"} {
		c, err := config.Load("templates/" + t + ".yaml")
		if err != nil {
			panic(err)
		}
		c.OutputCheck = config.OutputCheckFail
		if *engine != "" {
			c.Layout.Engine = config.LayoutEngine(*engine)
		}
		cfgs = append(cfgs, named{"template", t, nil, c})
	}
	for i := 0; i < 200; i++ {
		a := sweep.Assignment{}
		for _, k := range space.Keys {
			v := space.Values[k]
			a[k] = v[r.Intn(len(v))]
		}
		if *dep {
			decided(a, space, r)
		}
		if *engine != "" {
			a["layout.engine"] = *engine
		}
		c, err := a.Config()
		if err != nil {
			panic(err)
		}
		cfgs = append(cfgs, named{"random", fmt.Sprintf("r%03d", i), a, c})
	}
	type job struct {
		c  named
		in string
		g  string
		// dep: also check that the result does not depend on the white space of the input
		dep bool
	}
	jobs := make(chan job, 64)
	go func() {
		for i := 0; i < *n; i++ {
			c := cfgs[r.Intn(3)]
			if i%2 == 1 {
				c = cfgs[3+r.Intn(200)]
			}
			s := stmts[r.Intn(len(stmts))]
			g := "as written"
			if i%4 >= 2 {
				s, g = sweep.Scramble(s, r, i%8 >= 4), []string{"scrambled", "scrambled + comments"}[i%8/4]
			}
			v := sweep.Variants(s)
			w := 0
			if !strings.Contains(s, "$") {
				w = r.Intn(2)
			}
			jobs <- job{c, v[w], c.group + ", " + g, *dep}
		}
		close(jobs)
	}()
	var mu sync.Mutex
	total, bad := map[string]int{}, map[string]map[string]int{}
	var fails []result
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				kind := check(j.c.cfg, j.in, j.c.a != nil)
				if kind == "" && j.dep && inputDependent(j.c.cfg, j.in, rand.New(rand.NewSource(int64(len(j.in))))) {
					kind = "input-dependent"
				}
				if kind == sweep.Skip {
					continue
				}
				mu.Lock()
				total[j.g]++
				if kind != "" {
					if bad[j.g] == nil {
						bad[j.g] = map[string]int{}
					}
					bad[j.g][kind]++
					fails = append(fails, result{j.g, kind, j.c.name, j.in, j.c.a})
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	fmt.Printf("%d statements, %d cases, %s\n", len(stmts), *n, time.Since(start).Round(time.Second/10))
	var gs []string
	for g := range total {
		gs = append(gs, g)
	}
	sort.Strings(gs)
	for _, g := range gs {
		sum := 0
		for _, k := range bad[g] {
			sum += k
		}
		fmt.Printf("%-34s %6d cases  %5d failures  %6.2f %%  %v\n", g, total[g], sum, 100*float64(sum)/float64(total[g]), bad[g])
	}
	sort.Slice(fails, func(i, j int) bool { return len(fails[i].in) < len(fails[j].in) })
	shown := map[string]int{}
	for _, f := range fails {
		if shown[f.group+f.kind] >= *show {
			continue
		}
		shown[f.group+f.kind]++
		in, a := f.in, f.a
		if a != nil && f.kind != "input-dependent" && f.kind != "panic" {
			a, in = sweep.Shrink(a, in, f.kind, true)
		}
		fmt.Printf("=== %s: %s [%s] %s\n%s\n", f.group, f.kind, f.name, a.Describe(), in)
		if *save != "" && a != nil {
			_, _ = sweep.Save(*save, f.kind, a, in)
		}
	}
}
