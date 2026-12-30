package canon

import (
	"strings"

	"github.com/heptau/pg_procrustes/config"
)

type kind int

const (
	kOther kind = iota // text without a clause keyword: `(select 1)` of a set operation, …
	kWith
	kSelect
	kInto
	kFrom
	kJoin
	kWhere
	kGroupBy
	kHaving
	kWindow
	kOrderBy
	kLimit
	kOffset
	kFetch
	kLocking
	kValues
	kConflict
	kSet
	kUsing
	kReturning
	kInsert
	kUpdate
	kDelete
	kUnion
	kMerge
	kMergeOn
	kWhen
)

// clause is a clause of a query: its keyword is [from, kw), its content [kw, to).
type clause struct {
	kind         kind
	from, kw, to int
}

// clauses splits the query [from, to) into its clauses. The words are the ones PostgreSQL reserves,
// so outside parentheses they are what they look like, but for the exceptions below.
func (p *printer) clauses(from, to int) []clause {
	var out []clause
	has := func(ks ...kind) bool {
		for _, c := range out {
			for _, k := range ks {
				if c.kind == k {
					return true
				}
			}
		}
		return false
	}
	last := func() kind {
		if len(out) == 0 {
			return kOther
		}
		return out[len(out)-1].kind
	}
	low := func(i int) string {
		if i < from || i >= to {
			return ""
		}
		return p.toks[i].low
	}
	detect := func(i int) (kind, int) {
		prev := low(i - 1)
		if i > from && (prev == "." || prev == "as" || prev == ",") {
			return kOther, 0
		}
		// a statement of its own: at the start, behind the list of a WITH
		opens := i == from || last() == kWith && prev == ")"
		switch low(i) {
		case "with":
			if i == from || last() == kInsert {
				if low(i+1) == "recursive" && low(i+2) != "as" && low(i+2) != "(" {
					return kWith, 2
				}
				return kWith, 1
			}
		case "select", "perform":
			if low(i) == "perform" && i != from || last() == kSelect {
				return kOther, 0
			}
			n := 1
			if low(i+1) == "all" {
				n = 2
			} else if low(i+1) == "distinct" && low(i+2) != "from" && i+2 < to {
				if n = 2; low(i+2) == "on" && p.match[i+3] > 0 {
					n = p.match[i+3] + 1 - i
				}
			}
			return kSelect, n
		case "insert":
			if opens && low(i+1) == "into" {
				return kInsert, 2
			}
		case "update":
			if opens {
				return kUpdate, 1
			}
		case "delete":
			if opens && low(i+1) == "from" {
				return kDelete, 2
			}
		case "merge":
			if opens && low(i+1) == "into" {
				return kMerge, 2
			}
		case "values":
			if prev != "default" && (opens || last() == kInsert || last() == kUnion) { // (INSERT INTO t DEFAULT VALUES)
				return kValues, 1
			}
		case "into":
			if has(kSelect) && !has(kInto) && last() != kReturning {
				return kInto, 1
			}
		case "from":
			if prev == "distinct" && low(i-2) != "select" {
				return kOther, 0 // IS [NOT] DISTINCT FROM
			}
			if prev == "rows" && low(i+1) == "(" {
				switch last() {
				case kFrom, kJoin, kUsing:
					return kOther, 0 // FROM ROWS FROM (f(), g())
				}
			}
			if last() != kWith {
				return kFrom, 1
			}
		case "natural", "inner", "left", "right", "full", "cross", "join":
			k := i
			for k < to && k < i+3 && low(k) != "join" {
				switch low(k) {
				case "natural", "inner", "left", "right", "full", "cross", "outer":
					k++
					continue
				}
				return kOther, 0
			}
			if low(k) == "join" && has(kFrom, kUsing, kUpdate, kJoin) {
				return kJoin, k + 1 - i
			}
		case "where":
			if last() == kConflict && !p.conflictAction(out[len(out)-1].kw, i) {
				return kOther, 0 // ON CONFLICT (a) WHERE predicate DO …
			}
			return kWhere, 1
		case "group":
			if low(i+1) == "by" {
				return kGroupBy, 2
			}
		case "having":
			return kHaving, 1
		case "window":
			if has(kSelect) {
				return kWindow, 1
			}
		case "order":
			if low(i+1) == "by" {
				return kOrderBy, 2
			}
		case "limit":
			return kLimit, 1
		case "offset":
			return kOffset, 1
		case "fetch":
			if low(i+1) == "first" || low(i+1) == "next" {
				return kFetch, 1
			}
		case "for":
			switch low(i + 1) {
			case "update", "share", "no", "key":
				if has(kSelect) {
					return kLocking, 1
				}
			case "read":
				if has(kSelect) && low(i+2) == "only" {
					return kLocking, 1
				}
			}
		case "on":
			if low(i+1) == "conflict" && has(kInsert) {
				return kConflict, 2
			}
			if has(kMerge) && has(kUsing) && !has(kWhen, kMergeOn) && last() != kJoin {
				return kMergeOn, 1
			}
		case "set":
			if last() == kUpdate || last() == kConflict && prev == "update" {
				return kSet, 1
			}
		case "using":
			if last() == kDelete || last() == kMerge {
				return kUsing, 1
			}
		case "returning":
			return kReturning, 1
		case "when":
			if has(kMerge) {
				return kWhen, 1
			}
		case "union", "intersect", "except":
			if low(i+1) == "all" || low(i+1) == "distinct" {
				return kUnion, 2
			}
			return kUnion, 1
		}
		return kOther, 0
	}
	for i := from; i < to; {
		if has(kWhen) && low(i) != "when" && low(i) != "returning" { // (the actions of a MERGE are no clauses)
			out[len(out)-1].to = i + 1
			if j := p.match[i]; j > i && j < to {
				i = j
				out[len(out)-1].to = i + 1
			}
			i++
			continue
		}
		k, n := detect(i)
		if n > 0 && i+n <= to {
			out = append(out, clause{k, i, i + n, i + n})
			i += n
			continue
		}
		if len(out) == 0 || last() == kUnion {
			out = append(out, clause{kOther, i, i, i})
		}
		if j := p.match[i]; j > i && j < to {
			i = j
		}
		i++
		out[len(out)-1].to = i
	}
	return out
}

// conflictAction reports whether the DO of ON CONFLICT … DO stands in [from, to).
func (p *printer) conflictAction(from, to int) bool {
	for i := from; i < to; i++ {
		if j := p.match[i]; j > i {
			i = j
		} else if p.low(i) == "do" {
			return true
		}
	}
	return false
}

func pick[T ~string](own, parent, def T) T {
	if own == "" {
		own = parent
	}
	if own == "" {
		return def
	}
	return own
}

func (p *printer) clauseRule(k kind) (config.BreakMode, config.AlignMode) {
	c := &p.cfg.Clauses
	var r config.ClauseRule
	switch k {
	case kWith:
		r = c.With
	case kInto:
		r = c.Into
	case kFrom:
		r = c.From
	case kJoin:
		r = c.Join
	case kMerge:
		r = c.Merge
	case kMergeOn:
		r = c.MergeOn
	case kWhen:
		r = c.When
	case kWhere:
		r = c.Where
	case kGroupBy:
		r = c.GroupBy
	case kHaving:
		r = c.Having
	case kWindow:
		r = c.Window
	case kOrderBy:
		r = c.OrderBy
	case kLimit:
		r = c.Limit
	case kOffset:
		r = c.Offset
	case kValues:
		r = c.Values
	case kConflict:
		r = c.OnConflict
	case kSet:
		r = c.Set
	case kUsing:
		r = c.Using
	case kReturning:
		r = c.Returning
	}
	return pick(r.Break, c.Break, config.BreakAuto), pick(r.Align, c.Align, config.AlignSame)
}

func (p *printer) contentRule(k kind) (config.BreakMode, config.AlignMode, config.FirstItemMode) {
	c := &p.cfg.Content
	var r config.ContentRule
	switch k {
	case kSelect:
		r = c.SelectList
	case kWhere:
		r = c.WhereConds
	case kHaving:
		r = c.HavingConds
	case kJoin:
		r = config.ContentRule{Break: c.JoinOn.Break, Align: c.JoinOn.Align}
	case kMergeOn:
		r = c.MergeOn
	case kGroupBy:
		r = c.GroupList
	case kOrderBy:
		r = c.OrderList
	case kWindow:
		r = c.WindowList
	case kSet:
		r = c.SetList
	case kInsert:
		r = c.InsertColumns
	case kValues:
		r = c.ValuesList
	case kReturning:
		r = c.ReturningList
	case kWith:
		r = c.WithList
	}
	return pick(r.Break, c.Break, config.BreakAuto), pick(r.Align, c.Align, config.AlignIndent), pick(r.FirstItem, c.FirstItem, config.FirstItemBreak)
}

// query writes the query [from, to); ind is the indent of its clauses, the text stands at its start.
func (p *printer) query(from, to int, ind string) {
	cs := p.clauses(from, to)
	whole, one := p.flat(from, to)
	long := !one || p.indCols(ind)+whole+p.semicolon(to) > p.limit || p.breaksItems(cs)
	broken := func(k kind) bool {
		m, _ := p.clauseRule(k)
		return m == config.BreakAlways || m == config.BreakAuto && long
	}
	river := p.river(cs, broken)
	blankUnion := func(where config.UnionBlankLine) {
		if b := p.cfg.Union.BlankLine; b == where || b == config.UnionBlankLineBoth {
			p.blank(1)
		}
	}
	for i, c := range cs {
		// the indent of the clause and of what hangs under it
		at := ind
		_, align := p.clauseRule(c.kind)
		if align == config.AlignIndent && i > 0 && c.kind != kUnion && cs[i-1].kind != kUnion {
			at += p.unit
		}
		hang := at + p.unit
		if _, ca, _ := p.contentRule(c.kind); ca == config.AlignSame {
			hang = at
		}
		if w := river[i]; w > 0 {
			kw := p.joinedWidth(c.from, c.kw)
			hang = ind + strings.Repeat(" ", w+1)
			if c.kind == kJoin {
				at = hang
				hang += p.unit
			} else if at = ind; kw < w {
				at += strings.Repeat(" ", w-kw)
			}
		}
		prevUnion := i > 0 && cs[i-1].kind == kUnion
		switch {
		case i == 0:
			if at != ind {
				if p.pending {
					p.next = at
				} else {
					p.write(at[len(ind):])
				}
			}
		case broken(c.kind) || prevUnion && broken(kUnion):
			if c.kind == kUnion {
				blankUnion(config.UnionBlankLineBefore)
			}
			if prevUnion {
				blankUnion(config.UnionBlankLineAfter)
			}
			p.nl(at)
		}
		p.base = at
		if !(i > 0 && broken(c.kind)) && river[i] == 0 && i > 0 {
			hang = ind + p.unit
		}
		p.clause(c, hang)
		p.base = ind
	}
}

// opensQuery reports whether the query [from, to) takes several lines however short it is.
func (p *printer) opensQuery(from, to int) bool {
	mode, _ := p.clauseRule(kFrom)
	return mode == config.BreakAlways || mode != config.BreakNever && p.breaksItems(p.clauses(from, to))
}

// breaksItems reports whether an option breaks the items of a clause however short they are
// (select_list: always): the query takes several lines then, and the clauses get lines of their own.
func (p *printer) breaksItems(cs []clause) bool {
	for _, c := range cs {
		mode, _, first := p.contentRule(c.kind)
		if mode != config.BreakAlways || c.kw >= c.to {
			continue
		}
		switch c.kind {
		case kOther, kInto, kLimit, kOffset, kFetch, kLocking, kUpdate, kDelete, kMerge, kConflict, kUnion, kWhen:
			// (written as they come)
		case kJoin:
			for i := c.kw; i < c.to; i++ {
				if j := p.match[i]; j > i {
					i = j
				} else if p.low(i) == "on" && len(p.splitLogic(i+1, c.to)) > 1 {
					return true
				}
			}
		case kInsert:
			for i := c.kw; i < c.to; i++ {
				if p.toks[i].text == "(" {
					return true
				}
			}
		case kWhere, kHaving, kMergeOn:
			if first != config.FirstItemInline || len(p.splitLogic(c.kw, c.to)) > 1 {
				return true
			}
		default:
			if first != config.FirstItemInline || len(p.splitCommas(c.kw, c.to)) > 1 {
				return true
			}
		}
	}
	return false
}

// river returns the width of the river each clause stands on (clauses.align: right), 0 for the
// clauses that are on none.
func (p *printer) river(cs []clause, broken func(kind) bool) []int {
	out := make([]int, len(cs))
	start := 0
	flush := func(end int) {
		w := 0
		member := func(i int) bool {
			_, align := p.clauseRule(cs[i].kind)
			return align == config.AlignRight && cs[i].kind != kOther && broken(cs[i].kind)
		}
		for i := start; i < end; i++ {
			if n := p.joinedWidth(cs[i].from, cs[i].kw); member(i) && cs[i].kind != kJoin && n > w {
				w = n
			}
		}
		for i := start; i < end; i++ {
			if member(i) {
				out[i] = w
			}
		}
		start = end + 1
	}
	for i, c := range cs {
		if c.kind == kUnion {
			flush(i)
		}
	}
	flush(len(cs))
	return out
}

// joinedWidth is the width of a clause keyword; DISTINCT and what follows it count as content.
func (p *printer) joinedWidth(from, kw int) int {
	if p.low(from) == "select" || p.low(from) == "perform" {
		kw = from + 1
	}
	w, _ := p.flat(from, kw)
	return w
}

// clause writes one clause; hang is the indent of the lines of its content.
func (p *printer) clause(c clause, hang string) {
	base := p.base
	p.run(c.from, min(c.kw, c.from+1))
	if c.kw > c.from+1 {
		p.expr(c.from+1, c.kw)
	}
	if c.kw == c.to {
		return
	}
	switch c.kind {
	case kOther, kInto, kLimit, kOffset, kFetch, kLocking, kUpdate, kDelete, kMerge, kConflict, kUnion:
		p.expr(c.kw, c.to)
	case kWhere, kHaving, kMergeOn:
		p.content(c, p.splitLogic(c.kw, c.to), hang, true)
	case kJoin:
		p.join(c, hang)
	case kInsert:
		p.insert(c)
	case kWhen:
		p.mergeWhen(c, base)
	default:
		p.content(c, p.splitCommas(c.kw, c.to), hang, false)
	}
}

// content writes the items of a clause on the line of its keyword, or each on a line of its own.
func (p *printer) content(c clause, items [][2]int, hang string, logic bool) {
	mode, _, first := p.contentRule(c.kind)
	brk := mode == config.BreakAlways
	if mode == config.BreakAuto && !p.fits(c.kw, c.to, 0) {
		// a single item (a subquery, a call, …) is opened where it stands
		brk = len(items) > 1
	}
	if !brk {
		if logic && mode != config.BreakNever {
			p.condition(c.kw, c.to, hang, 0)
		} else if mode == config.BreakNever {
			p.oneLine(c.kw, c.to)
		} else {
			p.expr(c.kw, c.to)
		}
		return
	}
	if first != config.FirstItemInline {
		p.nl(hang)
	} else if c.kind == kWith && hang == p.base+p.unit {
		hang = p.base // (WITH a AS (…), ⏎ b AS (…): the names of the CTEs start their lines)
	}
	p.base = hang // (also for the first item on the line of the keyword)
	if !logic {
		p.align(c, items, hang)
	}
	if logic {
		p.conds(items, hang)
	} else {
		p.list(items, hang, false)
	}
}

// align sets the padding of align_aliases / align_set for the items that take one line.
func (p *printer) align(c clause, items [][2]int, hang string) {
	word := "as"
	mode := p.cfg.Content.AlignAliases
	if c.kind == kSet {
		word, mode = "=", p.cfg.Content.AlignSet
	} else if c.kind != kSelect && c.kind != kReturning {
		return
	}
	if mode != config.AlignItemsAlign || len(items) < 2 {
		return
	}
	at := make([]int, len(items))
	most := 0
	for k, it := range items {
		at[k] = -1
		w, one := p.flat(it[0], it[1])
		if !one || p.indCols(hang)+w+1 > p.limit {
			continue
		}
		for i := it[0]; i < it[1]; i++ {
			if j := p.match[i]; j > i {
				i = j
				continue
			}
			if i > it[0] && p.low(i) == word && p.low(i-1) != "." {
				at[k] = i
				n, _ := p.flat(it[0], i)
				most = max(most, n)
				break
			}
		}
	}
	for k, i := range at {
		if i >= 0 {
			n, _ := p.flat(items[k][0], i)
			if most > n {
				p.pad[i] = most - n
			}
		}
	}
}

// join writes the table of a JOIN and its condition.
func (p *printer) join(c clause, hang string) {
	if items := p.splitCommas(c.kw, c.to); len(items) > 1 {
		p.joinList(c, items, hang)
		return
	}
	on := -1
	for i := c.kw; i < c.to; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		if p.low(i) == "on" && !isName(p.toks, i) {
			on = i
			break
		}
	}
	if on < 0 {
		p.expr(c.kw, c.to)
		return
	}
	mode, _, _ := p.contentRule(kJoin)
	fits := p.fits(c.kw, c.to, 0)
	conds := p.splitLogic(on+1, c.to)
	pos := p.cfg.Content.JoinOnPosition
	if pos == config.JoinOnInline {
		p.exprTail(c.kw, on, 3)
	} else {
		p.expr(c.kw, on)
	}
	switch {
	case pos == config.JoinOnInline:
	case pos == config.JoinOnNewline:
		if mode == config.BreakAlways || mode == config.BreakAuto && !fits {
			p.nl(hang)
		}
	case mode != config.BreakNever && !p.fits(on, c.to, 0): // (measured where the table ends)
		p.nl(hang)
	}
	p.emit(on)
	if len(conds) > 1 && (mode == config.BreakAlways || mode == config.BreakAuto && !fits && !p.fits(on+1, c.to, 0)) {
		p.conds(conds, hang)
		return
	}
	p.expr(on+1, c.to)
}

// joinList writes a JOIN with more items of the FROM list behind it: JOIN b ON …, c, d.
func (p *printer) joinList(c clause, items [][2]int, hang string) {
	mode, _, _ := p.contentRule(kFrom)
	brk := mode == config.BreakAlways || mode == config.BreakAuto && !p.fits(c.kw, c.to, 0)
	comma := items[0][1]
	base := p.base
	c.to = comma
	p.join(c, hang)
	if brk && p.cfg.Content.CommaPosition == config.CommaStart {
		p.nl(leadComma(hang))
		p.leadInd = hang
	}
	p.emit(comma)
	if !brk {
		p.base = base
		p.oneLine(items[1][0], items[len(items)-1][1])
		return
	}
	if p.cfg.Content.CommaPosition != config.CommaStart {
		p.nl(hang)
	}
	p.base = hang
	p.list(items[1:], hang, false)
}

// insert writes INSERT INTO table (columns).
func (p *printer) insert(c clause) {
	open := c.kw
	for open < c.to && p.match[open] < 0 {
		open++
	}
	mode, _, first := p.contentRule(kInsert)
	if open >= c.to || p.isQuery(open+1) || !(mode == config.BreakAlways || mode == config.BreakAuto && !p.fits(c.kw, c.to, 0)) {
		p.expr(c.kw, c.to)
		return
	}
	p.run(c.kw, open)
	if first == config.FirstItemInline {
		ind := p.base
		p.emit(open)
		if items := p.splitCommas(open+1, p.match[open]); len(items) > 1 {
			p.list(items, ind+p.unit, false)
		} else {
			p.expr(open+1, p.match[open])
		}
		p.emit(p.match[open])
		p.base = ind
	} else {
		p.parenList(open, p.match[open], p.base)
	}
	p.expr(p.match[open]+1, c.to)
}

// parenList writes a parenthesised list with an item per line and ")" on a line of its own at ind.
func (p *printer) parenList(open, end int, ind string) {
	at := p.openAt(open, ind)
	if end > open+1 {
		p.nl(at + p.unit)
		p.list(p.splitCommas(open+1, end), at+p.unit, false)
		p.nlLead(at, at+p.unit)
	}
	p.emit(end)
	p.base = ind
}

// mergeWhen writes [NOT] MATCHED [AND …] THEN action of a MERGE.
func (p *printer) mergeWhen(c clause, ind string) {
	then := c.kw
	for then < c.to && p.low(then) != "then" {
		if j := p.match[then]; j > then {
			then = j
		}
		then++
	}
	if then >= c.to {
		p.expr(c.kw, c.to)
		return
	}
	mode := p.cfg.Content.WhenActions.Break
	fits := p.fits(c.kw, c.to, 0)
	p.condition(c.kw, then, ind+p.unit, 5)
	p.emit(then)
	if mode == config.BreakAlways || (mode == config.BreakAuto || mode == "") && !fits {
		ind += p.unit
		p.nl(ind)
		if p.mergeAction(then+1, c.to, ind) {
			return
		}
	}
	p.expr(then+1, c.to)
}

// mergeAction writes UPDATE SET … or INSERT … VALUES … of a MERGE that is too long for a line: an
// assignment per line, VALUES on a line of its own.
func (p *printer) mergeAction(from, to int, ind string) bool {
	if p.fits(from, to, 0) {
		return false
	}
	if p.low(from) == "update" && p.low(from+1) == "set" {
		items := p.splitCommas(from+2, to)
		if len(items) < 2 {
			return false
		}
		p.run(from, from+2)
		p.nl(ind + p.unit)
		p.list(items, ind+p.unit, false)
		return true
	}
	for i := from; i < to && p.low(from) == "insert"; i++ {
		if j := p.match[i]; j > i {
			i = j
		} else if p.low(i) == "values" && i > from+1 {
			p.base = ind
			p.expr(from, i)
			p.nl(ind)
			p.expr(i, to)
			return true
		}
	}
	return false
}
