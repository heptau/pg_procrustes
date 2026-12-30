package canon

import (
	"github.com/heptau/pg_procrustes/config"
)

// The structure of a PL/pgSQL body. PostgreSQL's own PL/pgSQL parser gives line numbers but no
// positions, so the blocks are read here; the statements inside are left to the SQL side.

type block struct {
	from    int // the label or the first keyword
	declare int // DECLARE, -1 without
	decls   []span
	begin   int
	body    []stmt
	exc     int // EXCEPTION, -1 without
	on      []branch
	end     int // END
	to      int // behind its semicolon (or its label)
}

type span struct{ from, to int }

type stmtKind int

const (
	sSimple stmtKind = iota
	sBlock
	sIf
	sCase
	sLoop
)

type stmt struct {
	span
	kind     stmtKind
	block    *block
	branches []branch // IF / ELSIF / ELSE, WHEN / ELSE, the one body of a loop
	end      int      // END of END IF, END CASE, END LOOP
	label    int      // <<label>> tokens in front of a loop
}

// branch is a keyword with its condition (up to THEN, LOOP or ELSE) and the statements behind it.
type branch struct {
	from, head int // [from, head) is the header, its last token THEN / LOOP / ELSE
	body       []stmt
}

type parser struct {
	toks []tok
	n    int // the end of the code
	i    int
	bad  bool
	at   int          // where it stopped understanding
	own  map[int]bool // words of the block structure, no parts of a CASE expression
}

// parseBody reads a PL/pgSQL body; nil when it is not understood.
func parseBody(toks []tok) *block {
	b, _ := parseBlocks(toks)
	return b
}

func parseBlocks(toks []tok) (*block, map[int]bool) {
	p := &parser{toks: toks, n: len(toks) - 1, own: map[int]bool{}}
	if p.low(0) == "#" {
		return nil, nil // (#variable_conflict …: an option is bound to its line, such bodies are left alone)
	}
	b := p.block()
	if p.bad || p.i != p.n {
		return nil, nil
	}
	return b, p.own
}

func (p *parser) low(i int) string {
	if i < 0 || i >= p.n {
		return ""
	}
	return p.toks[i].low
}

func (p *parser) fail() {
	if !p.bad {
		p.at = p.i
	}
	p.bad = true
	p.i = p.n
}

// until moves behind the first of the words outside parentheses and CASE expressions.
func (p *parser) until(words ...string) {
	depth, cases := 0, 0
	for ; p.i < p.n; p.i++ {
		l := p.low(p.i)
		if depth == 0 && cases == 0 {
			for _, w := range words {
				if l == w && (w == ";" || !isName(p.toks, p.i)) {
					p.i++
					return
				}
			}
			if l == ";" {
				break
			}
		}
		switch l {
		case "(", "[":
			depth++
		case ")", "]":
			depth--
		case "case":
			if !isName(p.toks, p.i) {
				cases++
			}
		case "end":
			if cases > 0 && !isName(p.toks, p.i) {
				cases--
			}
		}
	}
	p.fail()
}

// label moves behind <<name>>, if there is one.
func (p *parser) label() {
	if p.low(p.i) == "<<" {
		for p.i < p.n && p.low(p.i) != ">>" {
			p.i++
		}
		p.i++
	}
}

func (p *parser) block() *block {
	b := &block{from: p.i, declare: -1, exc: -1}
	p.label()
	if p.low(p.i) == "declare" {
		b.declare = p.i
		p.i++
		for p.low(p.i) != "begin" && !p.bad {
			s := p.i
			if p.low(p.i) == "declare" { // (allowed again between declarations)
				p.i++
				b.decls = append(b.decls, span{s, p.i})
				continue
			}
			p.until(";")
			b.decls = append(b.decls, span{s, p.i})
		}
	}
	if p.low(p.i) != "begin" {
		p.fail()
		return nil
	}
	b.begin = p.i
	p.i++
	b.body = p.stmts()
	if p.low(p.i) == "exception" {
		b.exc = p.i
		p.i++
		for p.low(p.i) == "when" {
			br := branch{from: p.i}
			p.until("then")
			br.head = p.i
			br.body = p.stmts()
			b.on = append(b.on, br)
		}
	}
	if p.low(p.i) != "end" {
		p.fail()
		return nil
	}
	b.end = p.i
	p.own[p.i] = true
	p.i++
	if p.i < p.n && p.low(p.i) != ";" {
		p.i++ // the label
	}
	if p.low(p.i) == ";" {
		p.i++
	}
	b.to = p.i
	return b
}

// stmts reads statements up to the word that ends the list.
func (p *parser) stmts() []stmt {
	var out []stmt
	for p.i < p.n && !p.bad {
		switch p.low(p.i) {
		case "end", "exception", "elsif", "elseif", "else", "when":
			if p.low(p.i+1) != ":=" && p.low(p.i+1) != "=" {
				return out
			}
		}
		out = append(out, p.stmt())
	}
	return out
}

// closing reads END word [label] ;
func (p *parser) closing(s *stmt, word string) {
	s.end = p.i
	if p.low(p.i) != "end" || p.low(p.i+1) != word {
		p.fail()
		return
	}
	p.own[p.i], p.own[p.i+1] = true, true
	p.i += 2
	p.until(";")
}

func (p *parser) stmt() stmt {
	s := stmt{span: span{from: p.i}, label: p.i}
	if p.low(p.i) == "<<" {
		at := p.i
		p.label()
		if l := p.low(p.i); l == "declare" || l == "begin" {
			p.i = at
		}
	}
	s.label = p.i
	first := p.low(p.i)
	if first == "<<" {
		first = "begin"
	}
	if n := p.low(p.i + 1); n == ":=" || n == "=" || n == "." || n == "[" {
		first = "" // (an assignment to a variable, however it is called)
	}
	switch first {
	case "declare", "begin":
		s.kind = sBlock
		s.block = p.block()
	case "if":
		s.kind = sIf
		br := branch{from: p.i}
		p.i++
		p.until("then")
		for !p.bad {
			br.head = p.i
			br.body = p.stmts()
			s.branches = append(s.branches, br)
			br = branch{from: p.i}
			switch p.low(p.i) {
			case "elsif", "elseif":
				p.i++
				p.until("then")
				continue
			case "else":
				p.i++
				continue
			}
			break
		}
		p.closing(&s, "if")
	case "case":
		s.kind = sCase
		p.own[p.i] = true
		p.i++
		for p.i < p.n && p.low(p.i) != "when" { // CASE operand
			d := 0
			switch p.low(p.i) {
			case "(", "[":
				for ; p.i < p.n; p.i++ {
					if l := p.low(p.i); l == "(" || l == "[" {
						d++
					} else if l == ")" || l == "]" {
						if d--; d == 0 {
							break
						}
					}
				}
			case "case", ";":
				p.fail()
			}
			p.i++
		}
		for !p.bad && (p.low(p.i) == "when" || p.low(p.i) == "else") {
			br := branch{from: p.i}
			if p.i++; p.low(br.from) == "when" {
				p.until("then")
			}
			br.head = p.i
			br.body = p.stmts()
			s.branches = append(s.branches, br)
		}
		p.closing(&s, "case")
	case "loop", "while", "for", "foreach":
		s.kind = sLoop
		br := branch{from: p.i}
		p.until("loop")
		br.head = p.i
		br.body = p.stmts()
		s.branches = []branch{br}
		p.closing(&s, "loop")
	default:
		p.until(";")
	}
	s.to = p.i
	return s
}

// bodyPrinter writes the blocks of a body.
type bodyPrinter struct {
	*printer
	pl *config.PLpgSQLDollarQuoteConfig
}

func printBody(toks []tok, b *block, cfg *config.LayoutConfig) string {
	_, own := parseBlocks(toks)
	p := bodyPrinter{newBodyPrinter(toks, own, cfg), &cfg.DollarQuote.PLpgSQL}
	ind := ""
	if p.pl.KeywordIndent == config.BodyIndentIndent {
		ind = p.unit
	}
	p.keep = true
	p.nl(ind) // (no blank lines behind the $$, as there are none before the closing one)
	p.block(b, ind, true)
	if last := &toks[len(toks)-1]; len(last.lead) > 0 {
		p.keep = true
		if last.lead[0].own {
			p.blank(last.lead[0].nl - 1)
			p.nl(ind)
		} else {
			p.pending = false
		}
		p.emit(len(toks) - 1)
	}
	return p.out.String()
}

func indentOf(mode config.BodyIndentMode, ind, unit string) string {
	if mode == config.BodyIndentNone {
		return ind
	}
	return ind + unit
}

// lineBreak starts the line of the token at i, which begins a statement or a part of the block
// structure: blank lines as the option says, else as they are in the input.
func (p bodyPrinter) lineBreak(i int, ind, lead string, action config.BlankLineAction) {
	t := &p.toks[i]
	n := t.nl
	if len(t.lead) > 0 {
		n = t.lead[0].nl
	}
	switch action {
	case config.BlankLineAdd:
		p.blank(1)
	case config.BlankLineRemove, config.BlankLineRemoveInside:
		p.blanks = 0
	default:
		p.blank(n - 1)
	}
	p.keep = true
	p.nlLead(ind, lead)
}

func (p bodyPrinter) block(b *block, ind string, outer bool) {
	if b.from < b.begin && b.from != b.declare {
		p.run(b.from, b.from+1)
		stop := b.begin
		if b.declare >= 0 {
			stop = b.declare
		}
		p.run(b.from+1, stop)
		p.lineBreak(stop, ind, ind, "")
	}
	if b.declare >= 0 {
		drop := outer && len(b.decls) == 0 && p.pl.DeclareEmpty == config.WhenEmptyRemove &&
			len(p.toks[b.declare].lead)+len(p.toks[b.declare].trail)+len(p.toks[b.begin].lead) == 0
		if !drop {
			p.emit(b.declare)
			in := indentOf(p.pl.Declare.Indent, ind, p.unit)
			for k, d := range b.decls {
				action := config.BlankLineAction("")
				if k == 0 {
					action = p.pl.Declare.BlankLineBefore
				}
				p.lineBreak(d.from, in, in, action)
				p.simple(d.from, d.to, in)
			}
			p.lineBreak(b.begin, ind, in, p.pl.Declare.BlankLineAfter)
		}
	}
	p.emit(b.begin)
	in := indentOf(p.pl.BeginBody.Indent, ind, p.unit)
	p.stmts(b.body, in, p.pl.BeginBody.BlankLineBefore)
	next := b.end
	if b.exc >= 0 {
		p.lineBreak(b.exc, ind, in, p.pl.BeginBody.BlankLineAfter)
		before, after := removeOnly(p.pl.BeginBody.BlankLineBefore), removeOnly(p.pl.BeginBody.BlankLineAfter)
		p.emit(b.exc)
		// (the handlers stand a level below EXCEPTION, their statements a level below WHEN)
		for k, br := range b.on {
			action := config.BlankLineAction("")
			if k == 0 {
				action = before
			}
			p.lineBreak(br.from, ind+p.unit, ind+p.unit, action)
			p.header(br, ind+p.unit)
			p.stmts(br.body, ind+p.unit+p.unit, before)
		}
		in = ind + p.unit + p.unit
		p.lineBreak(next, ind, in, after)
	} else {
		p.lineBreak(next, ind, in, p.pl.BeginBody.BlankLineAfter)
	}
	p.closing(b.end, b.to, outer)
}

// removeOnly is action where a blank line may be removed by it but not added.
func removeOnly(action config.BlankLineAction) config.BlankLineAction {
	if action == config.BlankLineRemove {
		return action
	}
	return ""
}

// closing writes END [label] [;]
func (p bodyPrinter) closing(from, to int, outer bool) {
	semi := p.toks[to-1].text == ";"
	if outer && semi && p.pl.EndSemicolon == config.EndSemicolonRemove && len(p.toks[to-1].lead)+len(p.toks[to-1].trail) == 0 {
		to--
	}
	p.run(from, to)
	if outer && !semi && p.pl.EndSemicolon == config.EndSemicolonAdd && !p.must {
		p.write(";")
	}
}

// header writes IF … THEN, WHEN … THEN, FOR … LOOP. THEN / LOOP gets a line of its own when what
// stands before it takes more than one.
func (p bodyPrinter) header(br branch, ind string) {
	p.base = ind
	if br.head-br.from <= 1 {
		p.run(br.from, br.head)
		return
	}
	key := br.head - 1
	q := p.loopQuery(br)
	if p.fits(br.from, br.head, 0) && !(q > 0 && p.breaksClauses()) {
		p.run(br.from, br.head)
		return
	}
	p.emit(br.from)
	if q > 0 {
		p.expr(br.from+1, q)
		p.nl(ind + p.unit)
		p.query(q, key, ind+p.unit)
	} else if using := p.starts(br.from+1, key, func(w func(int) string, i int) bool { return w(i) == "using" }); p.low(br.from) == "for" && len(using) > 0 {
		p.expr(br.from+1, using[0])
		p.nl(ind + p.unit)
		p.looseExpr(using[0], key)
	} else {
		p.condition(br.from+1, key, ind+p.unit, 5)
	}
	p.nl(ind)
	p.emit(key)
}

// loopQuery returns the start of the query in FOR x IN query LOOP, 0 without.
func (p bodyPrinter) loopQuery(br branch) int {
	if p.low(br.from) != "for" {
		return 0
	}
	for i := br.from + 1; i < br.head; i++ {
		if j := p.match[i]; j > i {
			i = j
		} else if p.low(i) == "in" {
			switch p.low(i + 1) {
			case "select", "with", "insert", "update", "delete", "values", "merge":
				return i + 1
			}
			return 0
		}
	}
	return 0
}

func (p bodyPrinter) stmts(list []stmt, ind string, first config.BlankLineAction) {
	cf := &p.pl.ControlFlow
	for k := range list {
		s := &list[k]
		action := config.BlankLineAction("")
		switch s.kind {
		case sIf:
			action = cf.If.BlankLineBefore
		case sLoop:
			action = cf.Loop.BlankLineBefore
		}
		if action == config.BlankLineRemoveInside {
			action = ""
		}
		if k == 0 && first != "" && first != config.BlankLinePreserve {
			action = first
		}
		p.lineBreak(s.from, ind, ind, action)
		p.stmt(s, ind)
		p.base = ind
	}
}

func (p bodyPrinter) stmt(s *stmt, ind string) {
	cf := &p.pl.ControlFlow
	if s.label > s.from {
		p.run(s.from, s.label)
		p.lineBreak(s.label, ind, ind, "")
	}
	switch s.kind {
	case sBlock:
		p.block(s.block, ind, false)
	case sIf, sLoop:
		rule := cf.If
		if s.kind == sLoop {
			rule = cf.Loop
		}
		in := indentOf(rule.BodyIndent, ind, p.unit)
		for k, br := range s.branches {
			if k > 0 {
				p.lineBreak(br.from, ind, in, rule.BlankLineBefore)
			} else if s.label > s.from {
				p.lineBreak(br.from, ind, ind, "")
			}
			p.header(br, ind)
			p.stmts(br.body, in, rule.BlankLineAfter)
		}
		p.lineBreak(s.end, ind, in, rule.BlankLineBefore)
		p.run(s.end, s.to)
	case sCase:
		p.caseStmt(s, ind)
	default:
		p.simple(s.from, s.to, ind)
	}
}

func (p bodyPrinter) caseStmt(s *stmt, ind string) {
	rule := p.pl.ControlFlow.Case.Searched
	first := s.end
	if len(s.branches) > 0 {
		first = s.branches[0].from
	}
	if first > s.label+1 {
		rule = p.pl.ControlFlow.Case.Simple
	}
	p.base = ind
	p.expr(s.label, first)
	when := indentOf(rule.WhenIndent, ind, p.unit)
	for _, br := range s.branches {
		p.lineBreak(br.from, when, when, rule.BlankLineBefore)
		key := br.head - 1
		lead := when
		then := p.low(key) == "then"
		// one short statement can follow THEN on its line
		same := false
		if rule.BodyBreak == config.BreakNever || rule.BodyBreak == config.BreakAuto {
			same = len(br.body) == 1 && br.body[0].kind == sSimple
			if same && rule.BodyBreak == config.BreakAuto {
				same = p.fits(br.from, br.body[0].to, 0)
			}
			if same && len(p.toks[br.body[0].from].lead) > 0 {
				same = false
			}
		}
		if then && (rule.ThenBreak == config.BreakAlways || rule.ThenBreak == config.BreakAuto && !p.fits(br.from, br.head, 0)) {
			p.emit(br.from)
			p.condition(br.from+1, key, when+p.unit, 0)
			lead = when
			if rule.ThenIndent == config.BodyIndentIndent {
				lead += p.unit
			}
			p.nl(lead)
			p.emit(key)
		} else {
			p.header(br, when)
		}
		in := indentOf(rule.BodyIndent, lead, p.unit)
		if same {
			p.pending = false
			p.base = in
			p.simple(br.body[0].from, br.body[0].to, in)
			continue
		}
		p.stmts(br.body, in, rule.BlankLineAfter)
	}
	p.lineBreak(s.end, ind, when+p.unit, rule.BlankLineBefore)
	p.run(s.end, s.to)
}

// simple writes a statement without a body: SQL, an assignment, RAISE, a declaration, …
func (p bodyPrinter) simple(from, to int, ind string) {
	end := to
	if p.toks[to-1].text == ";" {
		end--
	}
	if q := p.hangingQuery(from, end); q > 0 {
		p.base = ind
		if p.fits(from, to, 0) && !p.breaksClauses() {
			p.run(from, to)
			return
		}
		p.expr(from, q)
		p.nl(ind + p.unit)
		p.query(q, end, ind+p.unit)
		p.pending = false
		p.run(end, to)
		return
	}
	if p.phrases(from, end, ind) {
		p.pending = false
		p.run(end, to)
		p.base = ind
		return
	}
	p.statement(from, to, ind)
}

// phrases writes EXECUTE … INTO … USING … and RAISE … USING … that are too long for a line with INTO
// and USING on lines of their own. It does nothing when the line can be broken well without.
func (p bodyPrinter) phrases(from, end int, ind string) bool {
	raise := p.low(from) == "raise"
	if !raise && p.low(from) != "execute" && p.low(from+2) != "execute" && p.low(from) != "open" || p.fits(from, end, 1) {
		return false
	}
	cuts := p.starts(from+2, end, func(w func(int) string, i int) bool {
		return w(i) == "using" && (!raise || i > from+2) || w(i) == "into" && !raise
	})
	if len(cuts) == 0 {
		return false
	}
	if !raise {
		_, one := p.flat(from, cuts[0])
		ops, _ := p.separators(from+1, cuts[0])
		if !one || !p.fits(from, cuts[0], 0) && len(ops) == 0 && p.toks[cuts[0]-1].text == ")" {
			return false // EXECUTE format( ⏎ … ⏎ ) INTO v
		}
	}
	p.base = ind
	p.looseExpr(from, cuts[0])
	for k, s := range cuts {
		to := end
		if k+1 < len(cuts) {
			to = cuts[k+1]
		}
		p.nl(ind + p.unit)
		p.looseExpr(s, to)
	}
	return true
}

func (p bodyPrinter) breaksClauses() bool {
	mode, _ := p.clauseRule(kFrom)
	return mode == config.BreakAlways
}

// hangingQuery returns the start of the query in RETURN QUERY query, OPEN c FOR query and a cursor
// declaration, 0 without.
func (p bodyPrinter) hangingQuery(from, to int) int {
	at := 0
	switch {
	case p.low(from) == "return" && p.low(from+1) == "query":
		at = from + 2
	default:
		for i := from + 1; i+1 < to; i++ {
			if j := p.match[i]; j > i {
				i = j
				continue
			}
			if p.low(from) == "open" && p.low(i) == "for" || (p.low(i) == "for" || p.low(i) == "is") && p.cursorBefore(from, i) {
				at = i + 1
				break
			}
		}
	}
	switch p.low(at) {
	case "select", "with", "insert", "update", "delete", "values", "merge":
		if at > 0 {
			return at
		}
	}
	return 0
}

func (p bodyPrinter) cursorBefore(from, i int) bool {
	for k := from + 1; k < i && k < from+5; k++ {
		if p.low(k) == "cursor" {
			return true
		}
	}
	return false
}
