package formatter

import "strings"

// isGetDiagnosticsWord reports whether tokens[i] is a word of the PL/pgSQL statement
// GET [CURRENT | STACKED] DIAGNOSTICS (comments between the words are skipped).
func isGetDiagnosticsWord(tokens []rawToken, i int) bool {
	word := func(k int) string {
		if k < 0 || k >= len(tokens) {
			return ""
		}
		return strings.ToLower(tokens[k].text)
	}
	next := func(k int) int {
		for k++; k < len(tokens) && isCommentText(tokens[k].text); k++ {
		}
		return k
	}
	prev := func(k int) int {
		for k--; k >= 0 && isCommentText(tokens[k].text); k-- {
		}
		return k
	}
	switch word(i) {
	case "get":
		n := next(i)
		if w := word(n); w == "stacked" || w == "current" {
			n = next(n)
		}
		return word(n) == "diagnostics"
	case "stacked", "current":
		return word(prev(i)) == "get" && word(next(i)) == "diagnostics"
	case "diagnostics":
		p := prev(i)
		if w := word(p); w == "stacked" || w == "current" {
			p = prev(p)
		}
		return word(p) == "get"
	}
	return false
}

// isDeclarationWord reports whether tokens[i] is the CONSTANT or the ALIAS of a PL/pgSQL declaration
// (name CONSTANT type …; name ALIAS FOR $1;).
func isDeclarationWord(tokens []rawToken, i int) bool {
	w := strings.ToLower(tokens[i].text)
	if w != "constant" && w != "alias" {
		return false
	}
	near := func(k, step int) (int, string) {
		for k += step; k >= 0 && k < len(tokens); k += step {
			if !isCommentText(tokens[k].text) {
				return k, strings.ToLower(tokens[k].text)
			}
		}
		return k, ""
	}
	name, _ := near(i, -1)
	_, before := near(name, -1)
	_, after := near(i, 1)
	return (before == "declare" || before == ";") && (w == "constant" && after != ";" && after != ":=" && after != "=" && after != "." && after != "[" || after == "for")
}
