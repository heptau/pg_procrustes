// Package sweep is the machinery behind the option sweep: the space of config options (read from
// the comments of the reference config), small sets of configs that cover it (pairwise / one
// factor at a time), the checks one formatted statement must pass, and the shrinking of a failing
// case to a minimal statement and config. It is used by the tests of this package and by
// scripts/stmt_matrix.go and scripts/corpus_select.go.
package sweep

import (
	"errors"
	"slices"
	"sort"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// Failure kinds returned by Check.
const (
	Unparseable   = "unparseable"    // the output is no valid SQL
	NotIdempotent = "not-idempotent" // the second run gives another text
	DataChanged   = "data-changed"   // a string constant changed
	TreeChanged   = "tree-changed"   // the parse tree changed (output_check, which Format does itself)
	CommentLost   = "comment-lost"   // a comment is missing, has another text or was joined with its neighbour
	Skip          = "skip"           // the input is not a case (does not parse, Format refuses it)
)

// Check formats in with cfg and returns "" when the result is fine, else the kind of the problem.
// With fp the parse tree of the output must equal that of the input (for configs that rewrite no
// tokens; not applied to inputs with dollar-quoted text, whose code is formatted).
func Check(cfg *config.Config, fp bool, in string) string {
	if _, err := pg_query.Parse(in); err != nil {
		return Skip
	}
	out, err := format(in, cfg)
	var changed *formatter.OutputChangedError
	if errors.As(err, &changed) {
		return TreeChanged // (output_check: the parse tree of the result is not that of the input)
	}
	if err != nil {
		return Skip
	}
	if _, err := pg_query.Parse(out); err != nil {
		return Unparseable
	}
	if out2, err := format(out, cfg); err != nil || out2 != out {
		return NotIdempotent
	}
	if !SameConstants(in, out) {
		return DataChanged
	}
	if !sameComments(in, out) {
		return CommentLost
	}
	if fp && !strings.Contains(in, "$") {
		a, e1 := pg_query.Fingerprint(in)
		b, e2 := pg_query.Fingerprint(out)
		if e1 == nil && e2 == nil && a != b {
			return TreeChanged
		}
	}
	return ""
}

// format is a single pass: the result has to be stable after it. Format would hide a rule that needs a
// second one, because it repeats an unstable pass until it settles.
func format(sql string, cfg *config.Config) (string, error) {
	return formatter.FormatOnce(sql, cfg)
}

// Variants returns the forms in which a statement is checked: as it is, and wrapped in DO $$ BEGIN … END $$;
// (a PL/pgSQL body is formatted by other code than a top-level statement).
func Variants(stmt string) []string {
	tag := "$$"
	if strings.Contains(stmt, "$$") {
		tag = "$w$" // (the statement has dollar-quoted text of its own)
	}
	return []string{stmt + ";\n", "DO " + tag + "\nBEGIN\n" + stmt + ";\nEND\n" + tag + ";\n"}
}

// Statements splits a script into the statements the sweep uses: the ones that parse, are not
// DO blocks and not too long.
func Statements(sql string) []string {
	parts, err := pg_query.SplitWithParser(sql, true)
	if err != nil {
		return nil
	}
	var out []string
	for _, st := range parts {
		t := strings.TrimSpace(st)
		if t == "" || len(t) > 6000 || strings.HasPrefix(strings.ToUpper(t), "DO ") {
			continue
		}
		if _, err := pg_query.Parse(t); err != nil {
			continue
		}
		out = append(out, t)
	}
	return out
}

// Constants lists the string constants of sql as written (single-quoted strings, dollar-quoted
// texts that are no function body; the strings inside function bodies, which are code).
func Constants(sql string) []string {
	res, err := pg_query.Scan(sql)
	if err != nil {
		return nil
	}
	code := res.Tokens[:0:0] // (comments aside: AS /* c */ $$ … $$ is a function body too)
	for _, t := range res.Tokens {
		if s := sql[t.Start:t.End]; !strings.HasPrefix(s, "--") && !strings.HasPrefix(s, "/*") {
			code = append(code, t)
		}
	}
	res.Tokens = code
	word := func(i int) string {
		if i < 0 || i >= len(res.Tokens) {
			return ""
		}
		return strings.ToLower(sql[res.Tokens[i].Start:res.Tokens[i].End])
	}
	var out []string
	for k, t := range res.Tokens {
		text := sql[t.Start:t.End]
		switch {
		case strings.HasPrefix(text, "$"):
			prev := word(k - 1)
			doLang := k >= 3 && word(k-2) == "language" && word(k-3) == "do"
			body := prev == "as" || prev == "do" || doLang
			if body {
				lo, hi := k, k
				for lo > 0 && word(lo-1) != ";" {
					lo--
				}
				for hi < len(res.Tokens) && word(hi) != ";" {
					hi++
				}
				for i := lo; i+1 < hi; i++ {
					if word(i) == "language" {
						l := strings.Trim(word(i+1), `'"`)
						body = l == "sql" || l == "plpgsql"
						break
					}
				}
			}
			if body {
				if i := strings.IndexByte(text[1:], '$'); i >= 0 {
					open := i + 2
					if end := len(text) - open; end > open {
						out = append(out, Constants(text[open:end])...)
					}
				}
			} else {
				out = append(out, text)
			}
		case strings.HasPrefix(text, "'") || len(text) > 1 && strings.ContainsRune("eEbBxXnN", rune(text[0])) && text[1] == '\'' || strings.HasPrefix(text, "U&'") || strings.HasPrefix(text, "u&'"):
			out = append(out, text)
		}
	}
	return out
}

// sameComments reports whether a and b hold the same comments, in any order (some options move them)
// and whatever their white space is.
func sameComments(a, b string) bool {
	x, y := comments(a), comments(b)
	sort.Strings(x)
	sort.Strings(y)
	return slices.Equal(x, y)
}

// comments lists the comments of sql, those inside dollar-quoted texts included.
func comments(sql string) []string {
	res, err := pg_query.Scan(sql)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range res.Tokens {
		switch s := sql[t.Start:t.End]; {
		case strings.HasPrefix(s, "--"):
			out = append(out, "--"+strings.Join(strings.Fields(s[2:]), " "))
		case strings.HasPrefix(s, "/*"):
			out = append(out, strings.Join(strings.Fields(s), " "))
		case strings.HasPrefix(s, "$"):
			if i := strings.IndexByte(s[1:], '$'); i >= 0 && len(s) >= 2*(i+2) {
				out = append(out, comments(s[i+2:len(s)-i-2])...)
			}
		}
	}
	return out
}

// SameConstants reports whether a and b contain the same string constants in the same order.
func SameConstants(a, b string) bool {
	x, y := Constants(a), Constants(b)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}
