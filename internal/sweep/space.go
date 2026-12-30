package sweep

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/heptau/pg_procrustes/config"
)

// Space is the set of options and their values. It is read from the inline comments of the
// reference config ("# preserve | add | remove"), so a new option is covered as soon as it is
// documented there.
type Space struct {
	Keys   []string         // dotted option paths, in file order
	Values map[string][]any // the values of each option
}

var (
	lineRE = regexp.MustCompile(`^(\s*)([A-Za-z_]+):\s*("[^"]*"|[^\s#]*)\s*(#\s*(.*))?$`)
	altRE  = regexp.MustCompile(`^((?:"[^"]*"|[A-Za-z0-9_:\-\.]+)(?:\s*\|\s*(?:"[^"]*"|[A-Za-z0-9_:\-\.]+))+)`)
)

// skipped options: they change the parse tree / the line ends on purpose, or are fixed by Base.
// output_check stays on (its default) in every config: it is the check the sweep relies on for the tree.
var skipped = map[string]bool{
	"data_types.form": true, "syntax_errors": true, "line_endings": true, "schema_qualification": true,
	"output_check": true,
	"layout.mode":  true, // (Nested: format as soon as a layout option is set)
}

// LoadSpace reads the option space from the reference config.
func LoadSpace(path string) (*Space, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	s := &Space{Values: map[string][]any{}}
	type level struct {
		ind int
		key string
	}
	var stack []level
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		m := lineRE.FindStringSubmatch(strings.TrimRight(sc.Text(), "\r\n"))
		if m == nil {
			continue
		}
		ind, key, val, cm := len(m[1]), m[2], strings.Trim(m[3], `"`), m[5]
		for len(stack) > 0 && stack[len(stack)-1].ind >= ind {
			stack = stack[:len(stack)-1]
		}
		if val == "" {
			stack = append(stack, level{ind, key})
			continue
		}
		mm := altRE.FindString(cm)
		if mm == "" {
			continue
		}
		var vals []any
		for _, v := range strings.Split(mm, "|") {
			vals = append(vals, strings.Trim(strings.TrimSpace(v), `"`))
		}
		if len(vals) < 2 {
			continue
		}
		parts := make([]string, 0, len(stack)+1)
		for _, l := range stack {
			parts = append(parts, l.key)
		}
		parts = append(parts, key)
		path := strings.Join(parts, ".")
		if _, dup := s.Values[path]; !dup {
			s.Keys = append(s.Keys, path)
		}
		s.Values[path] = vals
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	// numeric options the comments do not enumerate
	s.set("layout.line_length", 40, 60, 80, 120, 200)
	s.set("layout.indent.size", 2, 3, 4, 8)
	kept := s.Keys[:0]
	for _, k := range s.Keys {
		if !skipped[k] {
			kept = append(kept, k)
		}
	}
	s.Keys = kept
	return s, nil
}

func (s *Space) set(key string, vals ...any) {
	if _, ok := s.Values[key]; !ok {
		s.Keys = append(s.Keys, key)
	}
	s.Values[key] = vals
}

// Assignment gives some options a value (dotted path → value); the others keep their defaults.
type Assignment map[string]any

// Nested turns the assignment into a config document. Besides the options it fixes the two
// settings the sweep needs: the types keep their form (it would change the parse tree) and a
// statement with a syntax error is copied as it is. The layout
// is formatted when an option of it is set; a value that does not go with that is left out.
func (a Assignment) Nested() map[string]any {
	d := map[string]any{"data_types": map[string]any{"form": "preserve"}, "syntax_errors": "skip", "output_check": "fail"}
	mode := config.LayoutPreserve
	for k := range a {
		if strings.HasPrefix(k, "layout.") && k != "layout.mode" {
			mode = config.LayoutFormat
		}
	}
	if m, ok := a["layout.mode"]; ok {
		mode = config.LayoutMode(fmt.Sprint(m))
	}
	d["layout"] = map[string]any{"mode": string(mode)}
	for k, v := range a {
		if config.CheckValue(mode, k, fmt.Sprint(v)) != nil {
			continue
		}
		parts := strings.Split(k, ".")
		m := d
		for _, p := range parts[:len(parts)-1] {
			n, ok := m[p].(map[string]any)
			if !ok {
				n = map[string]any{}
				m[p] = n
			}
			m = n
		}
		m[parts[len(parts)-1]] = v
	}
	return d
}

// YAML renders the assignment as a config file.
func (a Assignment) YAML() []byte {
	b, _ := yaml.Marshal(a.Nested())
	return b
}

// Config loads the assignment as a config.
func (a Assignment) Config() (*config.Config, error) {
	f, err := os.CreateTemp("", "sweep-*.yaml")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, werr := f.Write(a.YAML())
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, werr
	}
	return config.Load(f.Name())
}

// TokenRules returns the options outside the layout: a config made of them keeps the layout as written.
func (s *Space) TokenRules() *Space {
	out := &Space{Values: s.Values}
	for _, k := range s.Keys {
		if !strings.HasPrefix(k, "layout.") {
			out.Keys = append(out.Keys, k)
		}
	}
	return out
}

// OneFactor returns one assignment per option value (all other options at their defaults), those
// outside the layout with and without a formatted layout.
func (s *Space) OneFactor() []Assignment {
	var out []Assignment
	for _, k := range s.Keys {
		for _, v := range s.Values[k] {
			out = append(out, Assignment{k: v})
			if !strings.HasPrefix(k, "layout.") {
				out = append(out, Assignment{k: v, "layout.mode": string(config.LayoutFormat)})
			}
		}
	}
	return out
}

// Pairwise returns a small set of assignments in which every pair of option values occurs together
// (a greedy pairwise cover: ~50 assignments for ~95 options). The result depends only on the
// space and the seed.
func (s *Space) Pairwise(seed int64) []Assignment {
	n := len(s.Keys)
	off := make([]int, n+1) // global index of the first value of option i
	for i, k := range s.Keys {
		off[i+1] = off[i] + len(s.Values[k])
	}
	total := off[n]
	owner := make([]int, total)
	for i := 0; i < n; i++ {
		for g := off[i]; g < off[i+1]; g++ {
			owner[g] = i
		}
	}
	unc := make([]bool, total*total) // unc[ga*total+gb], ga < gb: pair not covered yet
	left := 0
	for a := 0; a < total; a++ {
		for b := a + 1; b < total; b++ {
			if owner[a] != owner[b] {
				unc[a*total+b] = true
				left++
			}
		}
	}
	isUnc := func(ga, gb int) bool {
		if ga > gb {
			ga, gb = gb, ga
		}
		return unc[ga*total+gb]
	}
	rnd := rand.New(rand.NewSource(seed))
	var res []Assignment
	scanA, scanB := 0, 1
	for left > 0 {
		for !(owner[scanA] != owner[scanB] && unc[scanA*total+scanB]) { // first uncovered pair
			if scanB++; scanB == total {
				scanA++
				scanB = scanA + 1
			}
		}
		fa, fb := scanA, scanB
		var best []int
		bestCnt := -1
		for try := 0; try < 20; try++ {
			pick := make([]int, n) // global value index per option
			for i := range pick {
				pick[i] = off[i] + rnd.Intn(off[i+1]-off[i])
			}
			pick[owner[fa]], pick[owner[fb]] = fa, fb
			for pass := 0; pass < 2; pass++ {
				for i := 0; i < n; i++ {
					if i == owner[fa] || i == owner[fb] {
						continue
					}
					bv, bc := pick[i], -1
					for g := off[i]; g < off[i+1]; g++ {
						c := 0
						for j := 0; j < n; j++ {
							if j != i && isUnc(g, pick[j]) {
								c++
							}
						}
						if c > bc {
							bc, bv = c, g
						}
					}
					pick[i] = bv
				}
			}
			cnt := 0
			for i := 0; i < n; i++ {
				for j := i + 1; j < n; j++ {
					if isUnc(pick[i], pick[j]) {
						cnt++
					}
				}
			}
			if cnt > bestCnt {
				bestCnt, best = cnt, pick
			}
		}
		a := Assignment{}
		for i, g := range best {
			a[s.Keys[i]] = s.Values[s.Keys[i]][g-off[i]]
			for j := i + 1; j < n; j++ {
				lo, hi := g, best[j]
				if unc[lo*total+hi] {
					unc[lo*total+hi] = false
					left--
				}
			}
		}
		res = append(res, a)
	}
	return res
}

// Describe names an assignment for test output: its non-default options, sorted.
func (a Assignment) Describe() string {
	var ks []string
	for k, v := range a {
		ks = append(ks, fmt.Sprintf("%s=%v", k, v))
	}
	sort.Strings(ks)
	return strings.Join(ks, " ")
}
