// Package canon computes the layout (layout.mode: format). It never edits text: a script is a list of tokens that come out exactly as they went in, and
// the engine only decides what stands between them — nothing, a blank, or a line break and an indent.
// Those decisions depend on the tokens, the comments and the config, never on the line breaks and
// indents of the input. Two things follow from that, whatever the statement and the options are:
//
//   - the layout cannot change what the SQL means (the tokens and their order are the same);
//   - formatting the result again gives the same result (the second run sees the same tokens).
//
// The work is done in three steps, none of which looks back at an earlier one:
//
//  1. Flatten (flatten.go) takes the line breaks out of every statement of the input;
//  2. the token rules of the formatter package set case, spelling and the blanks inside a line;
//  3. Layout breaks the statements into lines and indents them (print.go, query.go, ddl.go, plpgsql.go).
package canon

import (
	"strings"
	"unicode/utf8"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
)

// comment is a comment with its place relative to the code.
type comment struct {
	text string
	line bool // a -- comment: nothing may follow it on its line
	own  bool // starts a line (not: follows code on its line)
	nl   int  // line breaks in front of it
}

// tok is a token of code. Comments are no tokens here: they hang on the code they stand at, so the
// code that looks for clauses and lists never meets one.
type tok struct {
	text, low string
	kind      pg_query.KeywordKind
	lead      []comment // comments on lines of their own above the token
	trail     []comment // comments after the token on its line
	nl        int       // line breaks in front of the token (after its lead comments)
	sp        bool      // a blank in front of the token when both stand on one line
	hard      bool      // the line break in front must stay ('a' ⏎ 'b' is one string constant)
	start     int       // byte offset in the text
}

func isComment(s string) bool { return strings.HasPrefix(s, "--") || strings.HasPrefix(s, "/*") }

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// isString reports whether a token is a quoted string constant (with its prefix, if any).
func isString(s string) bool {
	i := strings.IndexByte(s, '\'')
	return i >= 0 && i <= 2 && strings.HasSuffix(s, "'")
}

// scan splits text into its tokens and the end of the text (a token without text that carries the
// comments behind the last one). midLine says that text continues a line: a comment it starts with
// belongs to that line.
func scan(text string, midLine bool, cfg *config.LayoutConfig) ([]tok, error) {
	res, err := pg_query.Scan(text)
	if err != nil {
		return nil, err
	}
	toks := make([]tok, 0, len(res.Tokens)+1)
	var lead []comment
	pos := 0
	add := func(t tok, gap string) {
		t.nl = strings.Count(gap, "\n")
		t.sp = gap != ""
		if n := len(toks); n > 0 && t.text != "" && (t.nl > 0 || len(lead) > 0 || len(toks[n-1].trail) > 0) {
			// (a line break or a comment stands there: the blank is the one a line would have)
			t.sp = lineGap(&toks[n-1], &t, "\n", cfg.ParenSpacing == config.ParenSpacingAdd, cfg.CommaSpacing == config.CommaSpacingCompact) != ""
		}
		t.lead = lead
		lead = nil
		toks = append(toks, t)
	}
	for _, r := range res.Tokens {
		s := text[r.Start:r.End]
		gap := text[pos:r.Start]
		start := int(r.Start)
		pos = int(r.End)
		if isComment(s) {
			nl := strings.Count(gap, "\n")
			c := comment{text: strings.TrimRight(s, " \t\r\n"), line: s[0] == '-', nl: nl}
			c.own = nl > 0 || len(toks) == 0 && !midLine && len(lead) == 0
			if !c.own && len(lead) == 0 && len(toks) > 0 {
				last := &toks[len(toks)-1]
				last.trail = append(last.trail, c)
			} else {
				lead = append(lead, c)
			}
			continue
		}
		t := tok{text: s, low: strings.ToLower(s), kind: r.KeywordKind, start: start}
		if n := len(toks); n > 0 && len(lead) == 0 && strings.Contains(gap, "\n") && isString(s) && isString(toks[n-1].text) {
			t.hard = true
		}
		add(t, gap)
	}
	add(tok{start: len(text)}, text[pos:])
	return toks, nil
}

// settle moves the comments around separators to the side where they are written: with the
// separator at the end of the line `a -- c ⏎ , b` reads `a, -- c ⏎ b`, with the separator at the start
// `a, -- c ⏎ b` reads `a -- c ⏎ , b`. Only comments move, over a comma, a semicolon, AND or OR,
// and they keep their order.
// It reports whether it moved any.
func settle(toks []tok, cfg *config.LayoutConfig) bool {
	commaStart := cfg.Content.CommaPosition == config.CommaStart
	logicStart := cfg.Content.LogicalOperatorPosition != config.LogicalOperatorEnd
	moved := false
	for i := 1; i+1 < len(toks); i++ {
		t, prev, next := &toks[i], &toks[i-1], &toks[i+1]
		toEnd := false
		switch {
		case t.text == ";":
			toEnd = true
		case t.text == ",":
			toEnd = !commaStart
		case (t.low == "and" || t.low == "or") && prev.text != "." && prev.low != "as":
			toEnd = !logicStart
		default:
			continue
		}
		if toEnd {
			was := len(next.lead)
			var rest []comment
			if len(t.trail) > 0 && (endsLine(prev.trail) || len(t.lead) > 0) {
				rest, t.trail = ownLines(t.trail), nil
			}
			if endsLine(prev.trail) {
				t.trail = append(prev.trail, t.trail...)
				prev.trail = nil
				t.nl, next.nl, moved = 0, max(next.nl, 1), true
			}
			if len(t.lead) > 0 {
				next.lead = append(t.lead, next.lead...)
				if t.text == ";" && next.lead[0].nl == 0 {
					next.lead[0].nl = 1
				}
				t.lead = nil
				t.nl, moved = 0, true
			}
			if len(rest) > 0 {
				next.lead = append(next.lead[:len(next.lead)-was:len(next.lead)-was], append(rest, next.lead[len(next.lead)-was:]...)...)
				next.nl, moved = max(next.nl, 1), true
			}
			continue
		}
		if endsLine(t.trail) && (endsLine(prev.trail) || len(t.lead) > 0) {
			t.lead = append(t.lead, ownLines(t.trail)...)
			t.trail = nil
			t.nl, moved = max(t.nl, 1), true
		} else if endsLine(t.trail) {
			prev.trail = append(prev.trail, t.trail...)
			t.trail = nil
			t.nl, moved = max(t.nl, 1), true
		}
		if len(next.lead) > 0 {
			t.lead = append(t.lead, next.lead...)
			next.lead = nil
			moved = true
		}
	}
	return moved
}

// ownLines gives the comments that cannot stay behind the code, where others stand already, a line of
// their own: two -- comments on one line would be a single one.
func ownLines(cs []comment) []comment {
	for i := range cs {
		cs[i].own, cs[i].nl = true, max(cs[i].nl, 1)
	}
	return cs
}

// endsLine reports whether the comments hold a -- comment, after which a line has to end.
func endsLine(cs []comment) bool {
	for _, c := range cs {
		if c.line {
			return true
		}
	}
	return false
}

// width is the number of columns text takes up to its first line break.
func width(text string) int {
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		text = text[:i]
	}
	return utf8.RuneCountInString(text)
}

// matches returns, for every token that opens a group — "(", "[", CASE —, the index of the token
// that closes it, and -1 for all others (also for one that is never closed). own are words that are no
// part of an expression.
func matches(toks []tok, own map[int]bool) []int {
	m := make([]int, len(toks))
	for i := range m {
		m[i] = -1
	}
	var stack []int
	pop := func(open string, i int) {
		if n := len(stack); n > 0 && toks[stack[n-1]].low == open {
			m[stack[n-1]] = i
			stack = stack[:n-1]
		}
	}
	for i := range toks {
		switch t := &toks[i]; t.low {
		case "(", "[":
			stack = append(stack, i)
		case ")":
			pop("(", i)
		case "]":
			pop("[", i)
		case "case":
			if !own[i] && !isName(toks, i) {
				stack = append(stack, i)
			}
		case "end":
			if !own[i] && !isName(toks, i) {
				pop("case", i)
			}
		}
	}
	return m
}

// isName reports whether the keyword at i is spelled like one but is a name: behind a dot or AS.
func isName(toks []tok, i int) bool {
	return i > 0 && (toks[i-1].text == "." || toks[i-1].low == "as")
}

// codeBody returns the parts of the dollar-quoted token at i — its delimiter and the text in
// between — and whether it is the body of a function or DO block in SQL or PL/pgSQL.
func codeBody(toks []tok, i int) (delim, body, lang string, ok bool) {
	s := toks[i].text
	if len(s) < 4 || s[0] != '$' {
		return
	}
	n := strings.IndexByte(s[1:], '$')
	if n < 0 || len(s) < 2*(n+2) {
		return
	}
	delim = s[:n+2]
	body = s[n+2 : len(s)-n-2]
	low := func(k int) string {
		if k < 0 || k >= len(toks) {
			return ""
		}
		return toks[k].low
	}
	do := low(i-1) == "do" || low(i-2) == "language" && low(i-3) == "do"
	if !do && low(i-1) != "as" {
		return delim, body, "", false
	}
	lo, hi := i, i
	for lo > 0 && toks[lo-1].text != ";" {
		lo--
	}
	for hi < len(toks) && toks[hi].text != ";" {
		hi++
	}
	if do {
		lang = "plpgsql"
	}
	for k := lo; k+1 < hi; k++ {
		if toks[k].low == "language" {
			lang = strings.Trim(toks[k+1].low, `'"`)
			break
		}
	}
	return delim, body, lang, lang == "sql" || lang == "plpgsql"
}
