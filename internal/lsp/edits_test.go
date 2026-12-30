package lsp

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf16"
)

// applyEdits does what an editor does with the edits: positions are lines and UTF-16 columns.
func applyEdits(src string, edits []textEdit) string {
	offset := func(p position) int {
		off := 0
		for _, l := range splitLines(src)[:min(p.Line, len(splitLines(src)))] {
			off += len(l)
		}
		units := utf16.Encode([]rune(src[off:]))
		return off + len(string(utf16.Decode(units[:min(p.Character, len(units))])))
	}
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		src = src[:offset(e.Range.Start)] + e.NewText + src[offset(e.Range.End):]
	}
	return src
}

func TestMinimalEditsGiveTheFormattedText(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	parts := []string{"a", "b", " ", "č", "😀", "\n", "\n", "\r\n", "\r", "select"}
	text := func() string {
		var b strings.Builder
		for range r.Intn(9) {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		return b.String()
	}
	for range 200000 {
		head, tail := text(), text()
		src, out := head+text()+tail, head+text()+tail
		if got := applyEdits(src, minimalEdits(src, out)); got != out {
			t.Fatalf("%q -> %q: the edits %+v give %q", src, out, minimalEdits(src, out), got)
		}
	}
}
