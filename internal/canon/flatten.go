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
	for i, t := range toks {
		gap := text[pos:t.start]
		pos = t.start + len(t.text)
		if i == 0 {
			b.WriteString(leadGap(gap))
		} else {
			b.WriteString(flatGap(&toks[i-1], &t, gap, cfg))
		}
		if isComment(t.text) {
			b.WriteString(hangComment(text, t))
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
func hangComment(text string, t tok) string {
	if !strings.Contains(t.text, "\n") {
		return t.text
	}
	ls := strings.LastIndexByte(text[:t.start], '\n') + 1
	lead := text[ls:t.start]
	if strings.Trim(lead, " \t") != "" {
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
