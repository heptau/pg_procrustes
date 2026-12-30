package canon

import (
	"strings"

	"github.com/heptau/pg_procrustes/config"
)

// printer writes tokens. A range of tokens is always [from, to).
type printer struct {
	cfg   *config.LayoutConfig
	toks  []tok
	match []int // see matches
	unit  string
	limit int

	// sums over the tokens before each index: the columns of the tokens and of the gaps in front of
	// them, and the places that cannot be on one line — in a token's group (a CASE that is always
	// broken) and in front of a token (after a -- comment, …)
	text, gap, within, before []int
	pad                       map[int]int    // extra blanks in front of a token (alignment)
	breaks                    map[int]string // planned line breaks inside an item: the indent in front of a token

	out     strings.Builder
	col     int
	base    string // indent of the line the current expression started on
	cont    string // indent of the current line when a comment forced it (it is deeper than base), or ""
	pending bool   // a line break is due before the next token
	next    string // its indent
	leadInd string // indent of the comment lines above the next token
	blanks  int    // blank lines to write with it
	loose   bool   // the text at hand is a statement (or a part of one) without a layout for its lists: they are broken at commas
	never   bool   // the text at hand is to stay on one line: only strings joined with || are broken
	keep    bool   // keep the blank lines around the comments above the next token (between statements)
	must    bool   // the last thing written was a -- comment
	started bool
}

func newPrinter(toks []tok, cfg *config.LayoutConfig) *printer { return newBodyPrinter(toks, nil, cfg) }

// newBodyPrinter is newPrinter for a PL/pgSQL body; own are the words of its block structure.
func newBodyPrinter(toks []tok, own map[int]bool, cfg *config.LayoutConfig) *printer {
	p := &printer{cfg: cfg, toks: toks, match: matches(toks, own), limit: cfg.LineLength, pad: map[int]int{}, breaks: map[int]string{}}
	if p.limit <= 0 {
		p.limit = 128
	}
	size := cfg.Indent.Size
	if size <= 0 {
		size = 2
	}
	p.unit = strings.Repeat(" ", size)
	if cfg.Indent.Type == config.IndentTypeTab && cfg.Clauses.Align != config.AlignRight {
		p.unit = "\t"
	}
	n := len(toks)
	p.text, p.gap, p.within, p.before = make([]int, n+1), make([]int, n+1), make([]int, n+1), make([]int, n+1)
	for i := range toks {
		t := &toks[i]
		g, w, f := 0, 0, 0
		if t.sp || len(t.lead) > 0 {
			g = 1
		}
		if i > 0 {
			for _, c := range toks[i-1].trail {
				g += 1 + width(c.text)
			}
			if endsLine(toks[i-1].trail) {
				f = 1
			}
		}
		for _, c := range t.lead {
			g += 1 + width(c.text)
			if c.own || c.line {
				f = 1
			}
		}
		if t.hard {
			f = 1
		}
		if t.text != "" && t.text[0] == '$' && strings.ContainsAny(t.text, "\r\n") || p.match[i] >= 0 &&
			(t.low == "case" && cfg.Case.Break == config.BreakAlways || t.text == "(" && p.isQuery(i+1) && cfg.Subquery.Break == config.BreakAlways) {
			w = 1
		}
		p.text[i+1], p.gap[i+1] = p.text[i]+width(t.text), p.gap[i]+g
		p.within[i+1], p.before[i+1] = p.within[i]+w, p.before[i]+f
	}
	return p
}

// low is the lower-case text of the token at i, "" outside the text.
func (p *printer) low(i int) string {
	if i < 0 || i >= len(p.toks) {
		return ""
	}
	return p.toks[i].low
}

// flat is the width of [from, to) on one line; ok is false when it cannot be on one line. What comes
// before the first token and after the last one is not part of it.
func (p *printer) flat(from, to int) (w int, ok bool) {
	if from >= to {
		return 0, true
	}
	w = p.text[to] - p.text[from] + p.gap[to] - p.gap[from+1]
	return w, p.within[to] == p.within[from] && p.before[to] == p.before[from+1]
}

func columns(ind string, tab int) int {
	n := 0
	for i := 0; i < len(ind); i++ {
		if ind[i] == '\t' {
			n += tab
		} else {
			n++
		}
	}
	return n
}

func (p *printer) indCols(ind string) int {
	tab := p.cfg.Indent.Size
	if tab <= 0 {
		tab = 4
	}
	return columns(ind, tab)
}

// semicolon is the width of the semicolon that has to go on the line of a text ending before to.
func (p *printer) semicolon(to int) int {
	if to < len(p.toks) && p.toks[to].text == ";" {
		return 1
	}
	return 0
}

// fits reports whether [from, to) and after more columns fit on the current line.
func (p *printer) fits(from, to, after int) bool {
	w, ok := p.flat(from, to)
	if !ok {
		return false
	}
	at := p.col
	if p.pending {
		at = p.indCols(p.next)
	} else if from < len(p.toks) && p.toks[from].sp {
		at++
	}
	if after == 0 && to > from {
		after = p.semicolon(to)
	}
	return at+w+after <= p.limit
}

// nl asks for a line break with the indent ind before the next token.
func (p *printer) nl(ind string) {
	p.pending, p.next, p.leadInd, p.base = true, ind, ind, ind
}

// nlLead is nl for a token whose comment lines stand at another indent (the comments above END
// belong to the body before it).
func (p *printer) nlLead(ind, lead string) {
	p.nl(ind)
	p.leadInd = lead
}

// blank asks for n blank lines with the next line break.
func (p *printer) blank(n int) {
	if n > p.blanks {
		p.blanks = n
	}
}

func (p *printer) line(ind string) {
	if p.started {
		p.out.WriteByte('\n')
		for ; p.blanks > 0; p.blanks-- {
			p.out.WriteByte('\n')
		}
	}
	p.blanks = 0
	p.out.WriteString(ind)
	p.col = p.indCols(ind)
	p.started, p.must, p.cont = true, false, ""
}

func (p *printer) write(s string) {
	p.out.WriteString(s)
	if i := strings.LastIndexAny(s, "\r\n"); i >= 0 {
		p.col = width(s[i+1:])
	} else {
		p.col += width(s)
	}
	p.started = true
}

// emit writes the token at i with its comments. This is the only place code is written.
func (p *printer) emit(i int) {
	t := &p.toks[i]
	cont := ""
	if ind, ok := p.breaks[i]; ok && !p.pending {
		p.nl(ind)
	}
	if (p.must || t.hard) && !p.pending {
		// a break nobody planned: the line goes on one level deeper
		b := p.base
		cont = b + p.unit
		p.nl(cont)
		p.base = b
	}
	if len(t.lead) > 0 && t.lead[0].own && !p.pending && p.started {
		b := p.base
		cont = b + p.unit
		p.nl(cont)
		p.base = b
	}
	fresh := false // at the start of a line
	if len(t.lead) > 0 {
		ind := p.leadInd
		if !p.pending {
			ind = p.base
		}
		for k, c := range t.lead {
			if p.keep && k > 0 && c.nl > 1 {
				p.blank(c.nl - 1)
			}
			if k == 0 && !p.pending && !c.own {
				if p.started {
					p.write(" ")
				}
			} else if k > 0 && !c.own && !p.must {
				p.write(" ")
			} else {
				p.line(ind)
			}
			p.write(hang(c, ind))
			p.must = c.line
		}
		if p.keep && t.nl > 1 {
			p.blank(t.nl - 1)
		}
		if t.text == "" {
			p.pending = false
			return
		}
		if t.nl > 0 || p.must {
			ind := p.next
			if !p.pending {
				ind = p.base
			}
			p.line(ind)
			fresh = true
		} else {
			p.write(" ")
			fresh = true
		}
	} else if p.pending {
		if t.text == "" {
			return
		}
		p.line(p.next)
		fresh = true
	}
	p.pending, p.keep = false, false
	if !fresh && p.started {
		if t.sp {
			p.write(" ")
		}
		if n := p.pad[i]; n > 0 {
			p.write(strings.Repeat(" ", n))
		}
	}
	p.write(t.text)
	p.must = false
	if cont != "" {
		p.cont = cont
	}
	for _, c := range t.trail {
		p.write(" " + c.text)
		p.must = c.line
	}
}

// hang is the text of a comment on a line with the indent ind (see hangComment).
func hang(c comment, ind string) string {
	if !c.own || !strings.Contains(c.text, "\n") {
		return c.text
	}
	lines := strings.Split(c.text, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = ind + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// run writes [from, to) as it comes, without looking at the line length.
func (p *printer) run(from, to int) {
	for i := from; i < to; i++ {
		p.emit(i)
	}
}

// expr writes an expression, or any text without a layout of its own: on this line if it fits,
// otherwise its groups — parentheses, CASE, subqueries — are opened from left to right until the
// rest fits.
func (p *printer) expr(from, to int) { p.exprTail(from, to, 0) }

func (p *printer) exprTail(from, to, after int) {
	if from >= to {
		return
	}
	if p.fits(from, to, after) {
		p.run(from, to)
		return
	}
	for i := from; i < to && len(p.pad) > 0; i++ {
		delete(p.pad, i) // (nothing to align in an item over several lines)
	}
	if p.wrap(from, to, after) {
		return
	}
	for i := from; i < to; {
		j := p.match[i]
		if j < 0 || j >= to {
			p.emit(i)
			i++
			continue
		}
		if p.fits(i, j+1, p.tail(j+1, to, after)) || p.tiny(i, j) {
			p.run(i, j+1)
		} else {
			p.group(i, j)
		}
		i = j + 1
	}
}

// tiny reports whether opening the group would gain nothing: `(id)`, `(t.id)` and `('text')` stay
// closed on a long line, and so does anything very short.
func (p *printer) tiny(open, end int) bool {
	w, one := p.flat(open, end+1)
	if !one || p.toks[open].low == "case" {
		return false
	}
	name := end == open+2 || end == open+4 && p.toks[open+2].text == "."
	return w <= 12 || name && !strings.ContainsAny(p.toks[open+1].text, "\r\n")
}

// wrap writes text too long for the line that has operands of its own outside parentheses: a list
// without a layout (RAISE … a, b), conditions, sums, strings joined with ||. The operands that do not
// fit any more go to the next line, one level deeper; the loosest separator there is counts.
func (p *printer) wrap(from, to, after int) bool {
	ops, atEnd := p.separators(from, to)
	if len(ops) == 0 {
		return false
	}
	base := p.base
	next := base + p.unit
	comma := p.toks[ops[0]].text == ","
	p.exprTail(from, ops[0], 0)
	for k, op := range ops {
		end, more := to, after
		if k+1 < len(ops) {
			end, more = ops[k+1], 0
			if atEnd {
				more = 1 + len(p.toks[end].text)
			}
		}
		p.base = base
		if atEnd {
			p.emit(op)
			if !p.fits(op+1, end, more) {
				p.nl(next)
			}
		} else {
			if !p.fits(op, end, more) && !p.opened(op+1, end) {
				if comma {
					p.nl(leadComma(next))
				} else {
					p.nl(next)
				}
			}
			p.emit(op)
		}
		p.exprTail(op+1, end, more)
	}
	p.base = base
	return true
}

// opened reports whether [from, to) is a group that takes several lines wherever it starts (a subquery
// that is too long for a line or whose clauses are always broken): a line break in front of it would gain nothing.
func (p *printer) opened(from, to int) bool {
	w, one := p.flat(from, to)
	if p.match[from] != to-1 || len(p.toks[from].lead) > 0 {
		return false
	}
	return !one || p.toks[from].text == "(" && p.isQuery(from+1) && p.indCols(p.base+p.unit)+2+w > p.limit
}

// separators returns the tokens [from, to) can be broken at, all of one kind: commas, else AND / OR,
// else + and -, else ||. atEnd says that they stay at the end of the line.
func (p *printer) separators(from, to int) (ops []int, atEnd bool) {
	var commas, sums, strs []int
	for i := from; i < to; i++ {
		if j := p.match[i]; j > i && j < to {
			i = j
			continue
		}
		if i == from || i+1 == to {
			continue
		}
		switch p.toks[i].text {
		case ",":
			commas = append(commas, i)
		case "+", "-":
			// (a blank on both sides: no sign, and the place reads the same when the line was broken there)
			if p.toks[i].sp && p.toks[i+1].sp {
				sums = append(sums, i)
			}
		case "||":
			strs = append(strs, i)
		}
	}
	if !p.never {
		if p.loose && len(commas) > 0 {
			return commas, p.cfg.Content.CommaPosition != config.CommaStart
		}
		for _, it := range p.splitLogic(from, to)[1:] {
			if p.low(it[0]-1) != "create" { // (CREATE OR REPLACE)
				ops = append(ops, it[0])
			}
		}
		if len(ops) > 0 {
			return ops, p.cfg.Content.LogicalOperatorPosition == config.LogicalOperatorEnd
		}
		if len(sums) > 0 {
			return sums, false
		}
	}
	return strs, false
}

// looseExpr is expr for a part of a statement whose lists have no layout of their own (RAISE … a, b).
func (p *printer) looseExpr(from, to int) {
	loose := p.loose
	p.loose = true
	p.expr(from, to)
	p.loose = loose
}

// oneLine is expr for a list or conditions that an option keeps on one line (never).
func (p *printer) oneLine(from, to int) {
	never := p.never
	p.never = true
	p.expr(from, to)
	p.never = never
}

// tail is the width of what has to stay on the line of a group that ends before from: the text up
// to the next place where the line can be broken.
func (p *printer) tail(from, to, after int) int {
	k := from
	for k < to && p.match[k] < 0 && p.toks[k].low != "and" && p.toks[k].low != "or" {
		if _, planned := p.breaks[k]; planned {
			return p.text[k] - p.text[from] + p.gap[k] - p.gap[from]
		}
		k++
		if p.toks[k-1].text == "," {
			break
		}
	}
	w := p.text[k] - p.text[from] + p.gap[k] - p.gap[from]
	if k == to {
		w += after
	} else if p.match[k] >= 0 {
		w++
	}
	return w
}

// isQuery reports whether a query starts at i (behind more parentheses, maybe).
func (p *printer) isQuery(i int) bool {
	for p.low(i) == "(" {
		i++
	}
	switch p.low(i) {
	case "select", "with", "values":
		return true
	case "insert", "update", "delete", "merge": // (WITH x AS (DELETE …))
		return p.low(i+1) == "into" || p.low(i+1) == "from" || p.low(i) == "update" && p.low(i+1) != ")" && p.low(i+1) != "," && p.toks[i].kind != 0
	}
	return false
}

// group opens the group of the tokens open … end over several lines.
func (p *printer) group(open, end int) {
	defer func(loose, never bool) { p.loose, p.never = loose, never }(p.loose, p.never)
	p.loose, p.never = false, false
	if p.toks[open].low == "case" {
		p.caseExpr(open, end)
		return
	}
	if p.toks[open].text == "(" && p.statements(open, end) {
		return
	}
	if p.toks[open].text == "(" && p.joins(open, end) {
		return
	}
	query := p.toks[open].text == "(" && p.isQuery(open+1)
	if end == open+1 || query && p.cfg.Subquery.Break == config.BreakNever {
		p.run(open, end+1)
		return
	}
	base := p.base
	if p.cfg.ParenIndent.Open == config.ParenOpenOwnLine && !p.pending && p.toks[open].text == "(" && open > 0 && ownLineParen(p.toks[open-1].low) {
		p.nl(base)
	}
	at := p.openAt(open, base)
	inner := at + p.unit
	if p.cfg.ParenIndent.Mode == config.ParenIndentNone {
		inner = at
	}
	p.nl(inner)
	if query {
		p.query(open+1, end, inner)
	} else {
		p.groupContent(open+1, end, inner)
	}
	closing := at
	if p.cfg.ParenIndent.CloseFirst == config.ParenCloseAfter {
		closing = inner
	}
	p.nlLead(closing, inner)
	p.emit(end)
	p.base = base
}

// openAt writes an opening parenthesis and returns the indent of the closing one: ind, or the one of the
// line when a comment made it start deeper. Behind a -- comment the parenthesis stands on a line of its own.
func (p *printer) openAt(open int, ind string) string {
	t := &p.toks[open]
	if !p.pending && p.started && (p.must || len(t.lead) > 0 && t.lead[0].own) {
		p.nl(ind)
	}
	p.emit(open)
	if p.cont != "" {
		return p.cont
	}
	return ind
}

// statements writes the statements of CREATE RULE … DO ( …; … ), each on lines of its own. It does nothing
// if there is no semicolon in the parentheses.
func (p *printer) statements(open, end int) bool {
	var ends []int
	for i := open + 1; i < end; i++ {
		if j := p.match[i]; j > i {
			i = j
		} else if p.toks[i].text == ";" {
			ends = append(ends, i+1)
		}
	}
	if len(ends) == 0 {
		return false
	}
	if ends[len(ends)-1] < end {
		ends = append(ends, end)
	}
	base := p.base
	inner := base + p.unit
	p.emit(open)
	s := open + 1
	for _, e := range ends {
		p.nl(inner)
		p.statement(s, e, inner)
		s = e
	}
	p.nlLead(base, inner)
	p.emit(end)
	p.base = base
	return true
}

// joins writes the tables of FROM (a JOIN b ON … JOIN c ON …), a join per line. It does nothing for other
// parentheses.
func (p *printer) joins(open, end int) bool {
	switch p.low(open + 1) {
	case "select", "with", "values", "insert", "update", "delete", "merge":
		return false
	}
	var starts []clause
	for i := open + 1; i < end; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		k := i
		for k < end && k < i+3 && (p.low(k) == "natural" || p.low(k) == "inner" || p.low(k) == "left" || p.low(k) == "right" ||
			p.low(k) == "full" || p.low(k) == "cross" || p.low(k) == "outer") {
			k++
		}
		if i > open+1 && p.low(k) == "join" && k+1 < end && p.toks[k+1].text != "=" && !isName(p.toks, k) && !isName(p.toks, i) {
			starts = append(starts, clause{kJoin, i, k + 1, end})
			i = k
		}
	}
	if len(starts) == 0 {
		return false
	}
	base := p.base
	inner := base + p.unit
	p.emit(open)
	p.nl(inner)
	p.expr(open+1, starts[0].from)
	for k, c := range starts {
		if k+1 < len(starts) {
			c.to = starts[k+1].from
		}
		p.nl(inner)
		p.run(c.from, c.kw)
		p.join(c, inner+p.unit)
		p.base = inner
	}
	p.nlLead(base, inner)
	p.emit(end)
	p.base = base
	return true
}

func ownLineParen(prev string) bool {
	return prev != "," && prev != "and" && prev != "or" && prev != "(" && prev != "["
}

// groupContent writes what stands in opened parentheses: conditions broken at AND / OR, the parts of
// a window or an aggregate (PARTITION BY, ORDER BY, the frame), or a list with an item per line.
func (p *printer) groupContent(from, to int, ind string) {
	if fn := p.low(from - 2); fn == "xmltable" && p.tableColumns(from, to, ind) {
		return
	} else if strings.HasPrefix(fn, "json_") || strings.HasPrefix(fn, "xml") {
		p.jsonBreaks(from, to, ind)
	}
	parts := []int{from}
	for i := from + 1; i < to; i++ {
		switch p.low(i) {
		case "order", "partition":
			if p.low(i+1) == "by" {
				parts = append(parts, i)
			}
		case "rows", "range", "groups":
			if p.low(i+1) == "between" || p.low(i+1) == "unbounded" || p.low(i+1) == "current" || p.low(i+2) == "preceding" {
				parts = append(parts, i)
			}
		}
		if j := p.match[i]; j > i && j < to {
			i = j
		}
	}
	for k, s := range parts {
		end := to
		if k+1 < len(parts) {
			end = parts[k+1]
		}
		if k > 0 {
			p.nl(ind)
		}
		if p.frame(s, end, ind) {
			continue
		}
		if items := p.splitCommas(s, end); len(items) > 1 && len(parts) == 1 {
			if p.keyValues(from-1) && len(items)%2 == 0 {
				for j := range len(items) / 2 {
					items[j] = [2]int{items[2*j][0], items[2*j+1][1]}
				}
				p.list(items[:len(items)/2], ind, false)
				continue
			}
			p.list(items, ind, p.shortConstants(items))
		} else if conds := p.splitLogic(s, end); len(conds) > 1 && len(items) == 1 {
			p.conds(conds, ind)
		} else if len(parts) > 1 {
			p.looseExpr(s, end) // (PARTITION BY a, b)
			p.base = ind
		} else {
			p.expr(s, end)
		}
	}
}

// tableColumns writes the arguments of XMLTABLE with a line per column.
func (p *printer) tableColumns(from, to int, ind string) bool {
	for i := from + 1; i < to; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		if p.low(i) != "columns" || isName(p.toks, i) {
			continue
		}
		p.jsonBreaks(from, i, ind)
		p.list(p.splitCommas(from, i), ind, false)
		p.nl(ind)
		p.emit(i)
		p.nl(ind + p.unit)
		p.list(p.splitCommas(i+1, to), ind+p.unit, false)
		p.base = ind
		return true
	}
	return false
}

// jsonBreaks plans the line breaks of the arguments of JSON_VALUE(…), XMLEXISTS(…), … that are too long
// for a line: at PASSING and RETURNING.
func (p *printer) jsonBreaks(from, to int, ind string) {
	for _, it := range p.splitCommas(from, to) {
		if w, _ := p.flat(it[0], it[1]); p.indCols(ind)+w+1 <= p.limit {
			continue
		}
		for i := it[0] + 1; i < it[1]; i++ {
			if j := p.match[i]; j > i {
				i = j
			} else if w := p.low(i); w == "passing" || w == "returning" {
				p.breaks[i] = ind + p.unit
			}
		}
	}
}

// frame writes the frame of a window (ROWS BETWEEN x AND y) that is too long for a line with AND on the next.
func (p *printer) frame(from, to int, ind string) bool {
	if w := p.low(from); w != "rows" && w != "range" && w != "groups" || p.low(from+1) != "between" || p.fits(from, to, 0) {
		return false
	}
	for i := from + 2; i < to; i++ {
		if j := p.match[i]; j > i {
			i = j
		} else if p.low(i) == "and" {
			p.expr(from, i)
			p.nl(ind + p.unit)
			p.expr(i, to)
			p.base = ind
			return true
		}
	}
	return false
}

// keyValues reports whether the "(" at open holds the arguments of a function that takes keys and
// values by turns: a key and its value stay together.
func (p *printer) keyValues(open int) bool {
	switch p.low(open - 1) {
	case "json_build_object", "jsonb_build_object":
		return true
	}
	return false
}

// shortConstants reports whether a list holds only constants: those are filled into lines instead of
// taking a line each.
func (p *printer) shortConstants(items [][2]int) bool {
	for _, it := range items {
		if it[1]-it[0] > 1 || len(p.toks[it[0]].text) > 24 {
			return false
		}
		if c := p.toks[it[0]].text[0]; c != '\'' && (c < '0' || c > '9') {
			return false
		}
	}
	return len(items) > 8
}

// splitCommas splits [from, to) at its commas; an item does not include its comma.
func (p *printer) splitCommas(from, to int) [][2]int {
	var out [][2]int
	s := from
	for i := from; i < to; i++ {
		if j := p.match[i]; j > i && j < to {
			i = j
			continue
		}
		if p.toks[i].text == "," {
			out = append(out, [2]int{s, i})
			s = i + 1
		}
	}
	return append(out, [2]int{s, to})
}

// splitLogic splits a condition at its AND / OR; an item starts with its operator.
func (p *printer) splitLogic(from, to int) [][2]int {
	var out [][2]int
	s, between := from, false
	for i := from; i < to; i++ {
		if j := p.match[i]; j > i && j < to {
			i = j
			continue
		}
		if i > from && isName(p.toks, i) {
			continue
		}
		switch p.toks[i].low {
		case "between":
			between = true
		case "and":
			if between {
				between = false
				continue
			}
			fallthrough
		case "or":
			if i > from {
				out = append(out, [2]int{s, i})
				s = i
			}
		}
	}
	return append(out, [2]int{s, to})
}

// list writes items separated by commas, each after the first on a line of its own at ind (fill: as
// many on a line as fit). The first one goes where the text stands.
func (p *printer) list(items [][2]int, ind string, fill bool) {
	start := p.cfg.Content.CommaPosition == config.CommaStart
	for k, it := range items {
		last := k == len(items)-1
		switch {
		case k == 0:
		case fill && p.fits(it[0], it[1], 1):
			if start {
				p.emit(it[0] - 1)
			}
		case start:
			p.nl(leadComma(ind))
			p.leadInd = ind
			p.emit(it[0] - 1)
			p.base = ind
		default:
			p.nl(ind)
		}
		after := 1
		if last || start {
			after = 0
		}
		if it[0] == it[1] {
			// (nothing between two commas: no valid list, but it must not get lost)
		} else {
			p.exprTail(it[0], it[1], after)
		}
		p.base = ind
		if !last && !start {
			p.pendingOff()
			p.emit(it[1])
		}
	}
}

// pendingOff drops a line break nobody has used.
func (p *printer) pendingOff() { p.pending = false }

// leadComma shortens ind by the width of ", ", so that the items stay in one column.
func leadComma(ind string) string {
	if strings.HasSuffix(ind, "  ") {
		return ind[:len(ind)-2]
	}
	return ind
}

// conds writes conditions, each after the first on a line of its own at ind.
func (p *printer) conds(items [][2]int, ind string) {
	atEnd := p.cfg.Content.LogicalOperatorPosition == config.LogicalOperatorEnd
	for k, it := range items {
		from := it[0]
		if k > 0 {
			if atEnd {
				p.emit(from)
				from++
			}
			p.nl(ind)
		}
		after := 0
		if atEnd && k+1 < len(items) {
			after = 4
		}
		if k > 0 && !atEnd {
			p.emit(from)
			from++
		}
		p.exprTail(from, it[1], after)
		p.base = ind
	}
}

// caseExpr writes CASE … END with WHEN, ELSE and END on lines of their own.
func (p *printer) caseExpr(from, end int) {
	if p.cfg.Case.Break == config.BreakNever {
		p.run(from, end+1)
		return
	}
	base := p.base
	inner := base + p.unit
	if p.cfg.Case.Indent == config.BodyIndentNone {
		inner = base
	}
	var starts []int
	for i := from + 1; i < end; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		if l := p.low(i); (l == "when" || l == "else") && !isName(p.toks, i) {
			starts = append(starts, i)
		}
	}
	first := end
	if len(starts) > 0 {
		first = starts[0]
	}
	p.emit(from)
	p.expr(from+1, first)
	for k, s := range starts {
		e := end
		if k+1 < len(starts) {
			e = starts[k+1]
		}
		p.nl(inner)
		p.whenThen(s, e, inner)
	}
	p.nlLead(base, inner)
	p.emit(end)
	p.base = base
}

// whenThen writes WHEN condition THEN result: a condition that does not fit is broken at AND / OR.
func (p *printer) whenThen(from, to int, ind string) {
	if p.fits(from, to, 0) {
		p.run(from, to)
		return
	}
	then := -1
	for i := from; i < to; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		if p.low(i) == "then" && !isName(p.toks, i) {
			then = i
			break
		}
	}
	if then < 0 {
		p.expr(from, to)
		return
	}
	p.emit(from)
	p.condition(from+1, then, ind+p.unit, 5)
	if to > then+1 && p.fits(then, then+1, 0) {
		p.emit(then)
		if w, ok := p.flat(then+1, to); ok && !p.fits(then+1, to, 0) && p.indCols(ind+p.unit)+w <= p.limit {
			p.nl(ind + p.unit)
		} else {
			p.base = ind
		}
		p.expr(then+1, to)
		return
	}
	p.nl(ind + p.unit)
	p.expr(then, to)
}

// condition writes a condition on this line if it fits (with after more columns), else broken at its
// AND / OR, the following lines at ind.
func (p *printer) condition(from, to int, ind string, after int) {
	if p.fits(from, to, after) {
		p.run(from, to)
		return
	}
	if items := p.splitLogic(from, to); len(items) > 1 {
		p.conds(items, ind)
		return
	}
	p.exprTail(from, to, after)
}
