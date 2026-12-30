package canon

import (
	"strings"

	"github.com/heptau/pg_procrustes/config"
)

// Layout breaks the statements of text into lines and indents them. text is the output of Flatten and
// the token rules; finish is applied to the finished text and to the one of every function body. midLine says that it continues a line of a script (it follows a semicolon).
func Layout(text string, cfg *config.LayoutConfig, midLine bool, finish func(string) string) string {
	return finish(script(text, cfg, midLine, "", finish))
}

func script(text string, cfg *config.LayoutConfig, midLine bool, ind string, finish func(string) string) string {
	toks, err := scan(text, midLine, cfg)
	if err != nil {
		return text
	}
	settle(toks, cfg)
	for i := range toks {
		if delim, body, lang, ok := codeBody(toks, i); ok {
			toks[i].text = delim + finish(layoutBody(body, lang, cfg, finish)) + delim
		}
	}
	p := newPrinter(toks, cfg)
	last := len(toks) - 1
	if midLine {
		// comments behind the statement before this text stay on its line
		t := &toks[0]
		for len(t.lead) > 0 && !t.lead[0].own {
			p.out.WriteString(" " + t.lead[0].text)
			t.lead = t.lead[1:]
		}
	}
	for from := 0; from <= last; {
		t := &toks[from]
		nl := t.nl
		if len(t.lead) > 0 {
			nl = t.lead[0].nl
		} else if from == last {
			break
		}
		if from > 0 {
			p.blank(nl - 1)
		} else {
			if midLine {
				nl = max(nl, 1)
			}
			p.out.WriteString(strings.Repeat("\n", nl))
		}
		p.keep = true
		p.nl(ind)
		if from == last {
			if !t.lead[0].own {
				p.pending, p.base = false, ind
			}
			p.emit(last)
			break
		}
		to := p.statementEnd(from, last)
		p.statement(from, to, ind)
		from = to
	}
	p.out.WriteString(strings.Repeat("\n", toks[last].nl))
	return p.out.String()
}

// statementEnd returns the index behind the semicolon that ends the statement at from.
func (p *printer) statementEnd(from, last int) int {
	atomic := false
	for i := from; i < last; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		switch p.toks[i].low {
		case "atomic":
			atomic = atomic || p.low(i-1) == "begin"
		case "end":
			atomic = atomic && isName(p.toks, i)
		case ";":
			if !atomic {
				return i + 1
			}
		}
	}
	return last
}

// layoutBody lays out the text between the $$ of a function body.
func layoutBody(body, lang string, cfg *config.LayoutConfig, finish func(string) string) string {
	dq := &cfg.DollarQuote
	size := newPrinter([]tok{{}}, cfg).unit
	var out string
	if lang == "plpgsql" {
		toks, err := scan(body, false, cfg)
		if err != nil {
			return body
		}
		b := parseBody(toks)
		if b == nil {
			return body
		}
		settle(toks, cfg)
		out = printBody(toks, b, cfg)
	} else {
		ind := size
		if dq.SQL.BodyIndent == config.BodyIndentNone {
			ind = ""
		}
		out = strings.Trim(script(strings.Trim(body, " \t\n"), cfg, false, ind, finish), "\n")
		if out == "" {
			return body
		}
		if !strings.Contains(out, "\n") && !strings.Contains(out, "--") && dq.NewlineAfterOpen != config.BlankLineAdd {
			return " " + strings.TrimLeft(out, " \t") + " " // (a one-line body: AS $$ SELECT 1 $$)
		}
		if dq.SQL.BlankLineBefore == config.BlankLineAdd {
			out = "\n" + out
		}
		if dq.SQL.BlankLineAfter == config.BlankLineAdd {
			out += "\n"
		}
	}
	if dq.NewlineAfterOpen != config.BlankLineRemove || strings.HasPrefix(out, "\n") || strings.HasPrefix(strings.TrimLeft(out, " \t"), "--") {
		// (a comment keeps its line: behind the $$ a `pg_procrustes: off` would be none any more)
		out = "\n" + out
	}
	if last := out[strings.LastIndexByte(out, '\n')+1:]; dq.NewlineBeforeClose != config.BlankLineRemove || strings.Contains(last, "--") {
		out += "\n"
	} else if last != "" {
		out += " "
	}
	return out
}
