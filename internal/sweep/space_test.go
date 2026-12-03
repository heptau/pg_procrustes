package sweep

import (
	"reflect"
	"testing"
)

func TestPairwiseCoversEveryPairDeterministically(t *testing.T) {
	s := &Space{Values: map[string][]any{}}
	for _, k := range []string{"a", "b", "c", "d", "e.f", "e.g"} {
		s.Keys = append(s.Keys, k)
	}
	s.Values["a"] = []any{"x", "y"}
	s.Values["b"] = []any{"x", "y", "z"}
	s.Values["c"] = []any{1, 2, 3, 4}
	s.Values["d"] = []any{"p", "q"}
	s.Values["e.f"] = []any{"u", "v", "w"}
	s.Values["e.g"] = []any{"m", "n"}
	got := s.Pairwise(1)
	if !reflect.DeepEqual(got, s.Pairwise(1)) {
		t.Error("not deterministic")
	}
	type pair struct {
		k1 string
		v1 any
		k2 string
		v2 any
	}
	seen := map[pair]bool{}
	for _, a := range got {
		for i, k1 := range s.Keys {
			for _, k2 := range s.Keys[i+1:] {
				seen[pair{k1, a[k1], k2, a[k2]}] = true
			}
		}
	}
	for i, k1 := range s.Keys {
		for _, k2 := range s.Keys[i+1:] {
			for _, v1 := range s.Values[k1] {
				for _, v2 := range s.Values[k2] {
					if !seen[pair{k1, v1, k2, v2}] {
						t.Errorf("pair %s=%v %s=%v not covered", k1, v1, k2, v2)
					}
				}
			}
		}
	}
	if len(got) > 12 {
		t.Errorf("%d assignments for 4x3x2x... options: cover is far from minimal", len(got))
	}
}

func TestNestedKeepsFixedSettings(t *testing.T) {
	n := Assignment{"layout.indent.size": 4}.Nested()
	if n["syntax_errors"] != "skip" || n["layout"].(map[string]any)["indent"].(map[string]any)["size"] != 4 {
		t.Errorf("%v", n)
	}
}
