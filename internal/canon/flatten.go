package canon

import (
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
)

// Flatten writes every statement of text on one line, as far as its comments allow, so that all the
// steps after it see the same text however the input was broken into lines. What stays: the blank
// lines between statements, whether a comment has a line of its own or follows code, and the line
// break between two string constants (which makes them one). Function bodies are flattened as well.
//
// Comments are put on the side of a separator the layout writes them at (settle) here already,
// for the token rules look at what stands next to a token. midLine says that text continues a line.
func Flatten(text string, cfg *config.Config, midLine bool) string {
	res, err := pg_query.Scan(text)
	if err != nil {
		return text
	}
	var toks []tok // (with the comments: the gaps on both sides of them matter here)
	for _, r := range res.Tokens {
		s := text[r.Start:r.End]
		toks = append(toks, tok{text: s, low: strings.ToLower(s), kind: r.KeywordKind, start: int(r.Start)})
	}
	var code []tok
	for _, t := range toks {
		if !isComment(t.text) {
			code = append(code, t)
		}
	}
	var b strings.Builder
	b.Grow(len(text))
	pos, ci := 0, -1
	first, tables := true, false // at the start of a statement; in one that lists tables with columns
	for i, t := range toks {
		if !isComment(t.text) {
			if first {
				tables = listsTables(code[ci+1:])
			}
			first = t.text == ";" || blockOpeners[t.low]
		}
		gap := text[pos:t.start]
		pos = t.start + len(t.text)
		if i == 0 {
			b.WriteString(leadGap(gap))
		} else if t.text == "(" && isCall(toks, i, tables) && (cfg.CallParenSpacing == config.ParenSpacingAdd || cfg.CallParenSpacing == config.ParenSpacingRemove || strings.Contains(gap, "\n")) {
			if cfg.CallParenSpacing == config.ParenSpacingAdd {
				b.WriteByte(' ')
			} // (else no gap: f (a) and f ⏎ (a) read f(a))
		} else {
			b.WriteString(flatGap(&toks[i-1], &t, gap, cfg))
		}
		if isComment(t.text) {
			b.WriteString(hangComment(text, t, midLine))
			continue
		}
		ci++
		if delim, body, lang, ok := codeBody(code, ci); ok {
			b.WriteString(delim)
			b.WriteString(flattenBody(body, lang, cfg))
			b.WriteString(delim)
			continue
		}
		b.WriteString(t.text)
	}
	b.WriteString(leadGap(text[pos:]))
	if len(code) == len(toks) {
		return b.String()
	}
	return settleText(b.String(), &cfg.Layout, midLine)
}

// settleText is settle for a text.
func settleText(text string, cfg *config.LayoutConfig, midLine bool) string {
	toks, err := scan(text, midLine, cfg)
	if err != nil || !settle(toks, cfg) {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	must := false // (behind a -- comment)
	for i := range toks {
		t := &toks[i]
		for _, c := range t.lead {
			switch {
			case c.nl > 0:
				b.WriteString(strings.Repeat("\n", c.nl))
			case must || c.own && b.Len() > 0:
				b.WriteByte('\n')
			case b.Len() > 0 || midLine:
				b.WriteByte(' ')
			}
			b.WriteString(c.text)
			must = c.line
		}
		switch {
		case t.nl > 0:
			b.WriteString(strings.Repeat("\n", t.nl))
		case must && t.text != "":
			b.WriteByte('\n')
		case t.sp || len(t.lead) > 0 || i > 0 && len(toks[i-1].trail) > 0:
			if t.text != "" {
				b.WriteByte(' ')
			}
		}
		b.WriteString(t.text)
		must = false
		for _, c := range t.trail {
			b.WriteByte(' ')
			b.WriteString(c.text)
			must = c.line
		}
	}
	return b.String()
}

// callContext are the words and signs after which `name (` is a call or the name of a function. After
// others it may be a table with its columns: INSERT INTO t (a), REFERENCES t (a).
var callContext = map[string]bool{
	":=": true, "=": true, "(": true, ",": true, "+": true, "-": true, "*": true, "/": true, "||": true, "[": true,
	"<": true, ">": true, "<=": true, ">=": true, "<>": true, "!=": true, "and": true, "or": true, "not": true,
	"select": true, "from": true, "where": true, "having": true, "by": true, "case": true, "when": true, "then": true,
	"else": true, "if": true, "elsif": true, "elseif": true, "while": true, "return": true, "next": true,
	"perform": true, "call": true, "between": true, "lateral": true, "function": true, "procedure": true, "routine": true,
}

// listsTables reports whether the statement at the start of toks lists tables with their columns
// (ANALYZE a (x), b (y)): there a name after a comma is no function.
func listsTables(toks []tok) bool {
	switch toks[0].low {
	case "vacuum", "analyze", "analyse":
		return true
	case "create", "alter":
		return len(toks) > 1 && toks[1].low == "publication"
	}
	return false
}

// namesQuery reports whether the "(" at i opens the columns of a query of WITH: b (x) AS (SELECT …).
func namesQuery(toks []tok, i int) bool {
	next := func(k int) int {
		for k++; k < len(toks) && isComment(toks[k].text); k++ {
		}
		return k
	}
	low := func(k int) string {
		if k < len(toks) {
			return toks[k].low
		}
		return ""
	}
	for i < len(toks) && toks[i].text != ")" {
		if i = next(i); low(i) == "(" {
			return false // (a list of columns has no parentheses)
		}
	}
	if i = next(i); low(i) != "as" {
		return false
	}
	if i = next(i); low(i) == "not" {
		i = next(i)
	}
	if low(i) == "materialized" {
		i = next(i)
	}
	if low(i) != "(" {
		return false
	}
	switch low(next(i)) {
	case "select", "with", "values", "insert", "update", "delete", "merge", "table":
		return true
	}
	return false
}

// isCall reports whether the "(" at i follows the name of a function. tables: see listsTables.
func isCall(toks []tok, i int, tables bool) bool {
	open := i
	k := i - 1
	if toks[k].kind != pg_query.KeywordKind_NO_KEYWORD || !isWordByte(toks[k].text[0]) && toks[k].text[0] != '"' || toks[k].text[0] >= '0' && toks[k].text[0] <= '9' || toks[k].text[0] == '$' {
		return false
	}
	for k >= 2 && toks[k-1].text == "." {
		k -= 2
	}
	for k--; k >= 0 && isComment(toks[k].text); k-- {
	}
	return k >= 0 && callContext[toks[k].low] && (toks[k].text != "," || !tables && !namesQuery(toks, open))
}

func flattenBody(body, lang string, cfg *config.Config) string {
	if lang == "plpgsql" {
		toks, err := scan(body, false, &cfg.Layout)
		if err != nil || parseBody(toks) == nil {
			return body // (the layout does not understand it either and leaves it alone)
		}
	}
	return Flatten(body, cfg, false)
}

// leadGap is the gap at the start or end of a text: its line breaks, or a blank.
func leadGap(gap string) string {
	if n := strings.Count(gap, "\n"); n > 0 {
		return strings.Repeat("\n", n)
	}
	if gap != "" {
		return " "
	}
	return ""
}

// blockOpeners are the words of a PL/pgSQL body after which a statement starts.
var blockOpeners = map[string]bool{"begin": true, "declare": true, "then": true, "else": true, "loop": true, "exception": true, ">>": true, "atomic": true}

// flatGap is what stands between the tokens p and n once the line breaks are gone.
func flatGap(p, n *tok, gap string, cfg *config.Config) string {
	nl := strings.Count(gap, "\n")
	switch {
	case nl > 0 && (isComment(p.text) || isComment(n.text) || p.text == ";" || blockOpeners[p.low]):
		return strings.Repeat("\n", nl) // (the place of a comment, blank lines between statements)
	case nl > 0 && isString(p.text) && isString(n.text):
		return "\n"
	case nl > 1 && (n.low == "end" || n.low == "exception" || n.low == "elsif" || n.low == "else" || n.low == "begin"):
		return strings.Repeat("\n", nl)
	case isComment(p.text) || isComment(n.text):
		return " "
	}
	return lineGap(p, n, gap, cfg.ParenSpacing == config.ParenSpacingAdd, cfg.CommaSpacing == config.CommaSpacingCompact)
}

// lineGap is what stands between two tokens of code on one line. The places a line can be broken at
// have one spelling only, or a line that was broken would come back another way than it went in.
func lineGap(p, n *tok, gap string, parenAdd, commaCompact bool) string {
	paren := ""
	if parenAdd {
		paren = " "
	}
	switch {
	case p.text == "(" && n.text == ")":
		return ""
	case p.text == "(" || n.text == ")":
		return paren
	case n.text == "," || n.text == ";" || p.text == "[" || n.text == "]":
		return ""
	case p.text == ",":
		if commaCompact {
			return ""
		}
		return " "
	case p.text == ")" && n.text != "" && isWordByte(n.text[0]):
		return " "
	case p.text == "||" || n.text == "||": // (a long line is broken in front of it)
		return " "
	case n.low == "as" && p.text != "." && p.text != "": // ('x'AS y: aligned aliases put blanks in front of it)
		return " "
	case gap == "":
		return ""
	case p.text == "." && p.start > 0, n.text == "." && !endsInDigit(p.text), n.text == "[", p.text == "::", n.text == "::":
		return ""
	}
	return " "
}

func endsInDigit(s string) bool { c := s[len(s)-1]; return c >= '0' && c <= '9' }

// hangComment is the text of the comment t. The lines of a comment that spans several and starts a
// line are written relative to its first one, so that it can move as a whole.
func hangComment(text string, t tok, midLine bool) string {
	if !strings.Contains(t.text, "\n") {
		return t.text
	}
	ls := strings.LastIndexByte(text[:t.start], '\n') + 1
	lead := text[ls:t.start]
	if strings.Trim(lead, " \t") != "" || ls == 0 && midLine {
		return t.text
	}
	lines := strings.Split(t.text, "\n")
	for i := 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], lead) {
			lines[i] = lines[i][len(lead):]
		} else {
			lines[i] = strings.TrimLeft(lines[i], " \t")
		}
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	return strings.Join(lines, "\n")
}
