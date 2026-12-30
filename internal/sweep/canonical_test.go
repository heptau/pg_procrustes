package sweep_test

import (
	"math/rand"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
	"github.com/heptau/pg_procrustes/internal/sweep"
)

// The canonical engine computes the layout from the SQL alone: the same statement typed with other
// line breaks and blanks comes out the same, and a single pass is enough.
func TestCanonicalIgnoresInputLayout(t *testing.T) {
	var cfgs []*config.Config
	for _, name := range []string{"ai", "modern", "postgresql"} {
		c, err := config.Load("../../templates/" + name + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		cfgs = append(cfgs, c)
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for n, st := range corpus(t) {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r := rand.New(rand.NewSource(int64(n)))
			for _, c := range cfgs {
				for _, in := range sweep.Variants(st) {
					if kind := sweep.Check(c, false, in); kind != "" {
						if kind != sweep.Skip {
							t.Errorf("%s:\n%s", kind, in)
						}
						continue
					}
					if strings.Contains(in, "--") || strings.Contains(in, "/*") || strings.Contains(in, "\n'") {
						continue // (the place of a comment is kept; 'a' ⏎ 'b' is one constant)
					}
					other := sweep.Scramble(in, r, false)
					x, e1 := formatter.Format(in, c)
					y, e2 := formatter.Format(other, c)
					if e1 != nil || e2 != nil || sweep.NoBlankLines(x) != sweep.NoBlankLines(y) {
						t.Errorf("%v %v\n--- input\n%s\n--- as\n%s\n--- typed as\n%s\n--- as\n%s", e1, e2, in, x, other, y)
					}
				}
			}
		}()
	}
	wg.Wait()
}
