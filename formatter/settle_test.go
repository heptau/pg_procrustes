package formatter

import "testing"

func TestSettle(t *testing.T) {
	step := func(next map[string]string) func(string) (string, bool) {
		return func(s string) (string, bool) { n, ok := next[s]; return n, ok }
	}
	for _, tc := range []struct {
		name string
		next map[string]string
		want string
		ok   bool
	}{
		{"fixed point", map[string]string{"a": "a"}, "a", true},
		{"settles later", map[string]string{"a": "b", "b": "c", "c": "c"}, "c", true},
		{"circle", map[string]string{"a": "c", "c": "b", "b": "c"}, "b", true},
		{"refused on the way", map[string]string{"a": "b"}, "", false},
	} {
		if got, ok := settle("a", step(tc.next)); got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %q, %v", tc.name, got, ok)
		}
	}
	// wherever a run enters the circle, it chooses the same text
	circle := step(map[string]string{"x": "z", "z": "y", "y": "x"})
	for _, s := range []string{"x", "y", "z"} {
		if got, _ := settle(s, circle); got != "x" {
			t.Errorf("circle entered at %s: %q", s, got)
		}
	}
	if _, ok := settle("", func(s string) (string, bool) { return s + "x", true }); ok {
		t.Error("a text that grows on every pass has no result")
	}
}
