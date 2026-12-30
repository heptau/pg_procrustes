package canon

import (
	"strings"

	"github.com/heptau/pg_procrustes/config"
)

// statement writes the statement [from, to) (with its semicolon) at the indent ind.
func (p *printer) statement(from, to int, ind string) {
	end := to
	if end > from && p.toks[end-1].text == ";" {
		end--
	}
	p.base = ind
	if end > from {
		p.statementBody(from, end, ind)
	}
	if end < to {
		p.pending = false
		p.emit(end)
	}
	p.base = ind
}

func (p *printer) statementBody(from, to int, ind string) {
	switch p.low(from) {
	case "select", "with", "insert", "update", "delete", "merge", "values", "perform":
		p.query(from, to, ind)
		return
	case "(":
		if p.isQuery(from) {
			p.query(from, to, ind)
			return
		}
	case "create":
		if p.create(from, to, ind) {
			return
		}
	case "alter":
		if p.alter(from, to, ind) {
			return
		}
	case "drop":
		if p.drop(from, to, ind) {
			return
		}
	case "grant", "revoke":
		p.segments(from, to, ind, p.cfg.DDL.Grant.Break, p.starts(from+1, to, grantPart()))
		return
	}
	p.rule(from, to, ind)
	if p.comment(from, to, ind) || p.operatorClass(from, to, ind) || p.attributes(from, to, ind) || p.utility(from, to, ind) {
		return
	}
	// EXPLAIN …, DECLARE c CURSOR FOR …, PREPARE q AS …, a DO block, …
	if q := p.innerQuery(from, to); q > 0 {
		if p.low(from) == "create" && p.low(q-1) != "as" {
			ind += p.unit // (CREATE RULE … DO UPDATE: the action is no statement of its own)
		}
		p.prefixed(from, q, to, ind)
		return
	}
	p.looseExpr(from, to)
}

// operatorClass writes CREATE OPERATOR CLASS … AS items and ALTER OPERATOR FAMILY … ADD / DROP items that
// are too long for a line with an item per line.
func (p *printer) operatorClass(from, to int, ind string) bool {
	if w := p.low(from + 2); p.low(from+1) != "operator" || w != "class" && w != "family" || p.fits(from, to, 0) {
		return false
	}
	for i := from + 3; i+1 < to; i++ {
		if w := p.low(i); w != "as" && w != "add" && w != "drop" || p.low(i+1) != "operator" && p.low(i+1) != "function" && p.low(i+1) != "storage" {
			continue
		}
		if w, _ := p.flat(from, i+1); p.indCols(ind)+w > p.limit {
			for k := from + 3; k < i; k++ {
				if p.low(k) == "for" && p.low(k+1) == "type" {
					if p.low(k-1) == "default" {
						k--
					}
					p.breaks[k] = ind + p.unit
					break
				}
			}
		}
		p.expr(from, i+1)
		p.nl(ind + p.unit)
		p.list(p.splitCommas(i+1, to), ind+p.unit, false)
		p.base = ind
		return true
	}
	return false
}

// comment writes COMMENT ON … IS '…' and SECURITY LABEL … IS '…' with IS on the next line if both parts fit then.
func (p *printer) comment(from, to int, ind string) bool {
	if w := p.low(from); w != "comment" && w != "security" || p.low(to-2) != "is" || p.fits(from, to, 0) || p.cfg.Content.Break == config.BreakNever {
		return false
	}
	w, one := p.flat(to-2, to)
	if !one || !p.fits(from, to-2, 0) || p.indCols(ind+p.unit)+w+p.semicolon(to) > p.limit {
		return false
	}
	p.run(from, to-2)
	p.nl(ind + p.unit)
	p.run(to-2, to)
	return true
}

// rule plans the line break in front of the DO of CREATE RULE when the text up to its action is too long.
func (p *printer) rule(from, to int, ind string) {
	if p.low(from) != "create" || p.low(from+1) != "rule" && p.low(from+3) != "rule" {
		return
	}
	where := 0
	for i := from + 2; i < to; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		if where == 0 && p.low(i) == "where" {
			where = i
		}
		if p.low(i) != "do" {
			continue
		}
		k := i + 1
		for p.low(k) == "also" || p.low(k) == "instead" {
			k++
		}
		if k < to && p.toks[k].text == "(" || p.low(k) == "nothing" {
			k++
		}
		if w, _ := p.flat(from, min(k, to)); p.indCols(ind)+w+p.semicolon(k) > p.limit {
			p.breaks[i] = ind + p.unit
			if where > 0 {
				p.breaks[where] = ind + p.unit
			}
		}
		return
	}
}

// attributes writes ALTER TYPE t ADD ATTRIBUTE …, … that is too long for a line with an action per line.
func (p *printer) attributes(from, to int, ind string) bool {
	if p.low(from) != "alter" || p.low(from+1) != "type" || p.fits(from, to, 0) {
		return false
	}
	i := p.name(from+2, to)
	if p.low(i+1) != "attribute" || len(p.splitCommas(i, to)) < 2 {
		return false
	}
	p.run(from, i)
	p.nl(ind + p.unit)
	p.list(p.splitCommas(i, to), ind+p.unit, false)
	p.base = ind
	return true
}

// utilityParts are the words at which statements without options of their own are broken when they are
// too long for a line.
var utilityParts = map[string][]string{
	"role": {"superuser", "nosuperuser", "createdb", "nocreatedb", "createrole", "nocreaterole", "inherit", "noinherit", "login",
		"nologin", "replication", "noreplication", "bypassrls", "nobypassrls", "connection", "encrypted", "password", "valid", "in",
		"role", "admin", "sysid"},
	"database": {"owner", "template", "encoding", "strategy", "locale", "lc_collate", "lc_ctype", "builtin_locale", "icu_locale",
		"icu_rules", "locale_provider", "collation_version", "tablespace", "allow_connections", "connection", "is_template", "oid"},
	"subscription": {"connection", "publication", "set", "add", "drop", "owner", "rename", "with"},
	"publication":  {"for", "set", "add", "drop", "owner", "rename", "with"},
	"cast":         {"with", "without", "as"},
	"conversion":   {"for", "from"},
	"language":     {"handler", "inline", "validator"},
	"statistics":   {"on", "from"},
	"trigger":      {"on"},
	"policy":       {"on"},
	"rule":         {"on"},
	"server":       {"type", "version", "foreign", "options"},
	"mapping":      {"for", "server", "options", "with"},
	"import":       {"limit", "except", "from", "into", "options"},
	"tablespace":   {"owner", "location", "with"},
}

// alterActions are the words an action of ALTER … name begins with.
var alterActions = map[string]bool{"owner": true, "rename": true, "set": true, "reset": true, "attach": true, "add": true,
	"drop": true, "alter": true, "depends": true, "no": true, "refresh": true}

// alterAction writes ALTER … name action that is too long for a line with the action on the next one.
func (p *printer) alterAction(from, to int, ind string) bool {
	first := true
	starts := p.starts(from+3, to, func(w func(int) string, k int) bool {
		if !first || !alterActions[w(k)] || w(k-1) == "exists" {
			return false
		}
		first = false
		return true
	})
	if len(starts) == 0 {
		return false
	}
	p.segments(from, to, ind, config.BreakAuto, starts)
	return true
}

// utility writes CREATE ROLE, CREATE DATABASE, CREATE SUBSCRIPTION, … that are too long for a line with a
// part per line.
func (p *printer) utility(from, to int, ind string) bool {
	verb := p.low(from)
	if verb != "create" && verb != "alter" && verb != "import" && (verb != "drop" || p.cfg.DDL.Drop.Break == config.BreakNever) || p.fits(from, to, 0) {
		return false
	}
	i := from + 1
	if verb == "create" {
		if p.low(i) == "or" && p.low(i+1) == "replace" {
			i += 2
		}
		if w := p.low(i); w == "trusted" || w == "default" {
			i++
		}
		if p.low(i) == "procedural" {
			i++
		}
	}
	what := p.low(i)
	switch what {
	case "trigger", "policy", "rule":
		if verb == "create" {
			return false
		}
	default:
		if verb == "drop" {
			return false
		}
	}
	switch what {
	case "user", "group":
		if what = "role"; p.low(i+1) == "mapping" {
			i, what = i+1, "mapping"
		}
	case "text":
		if verb != "alter" || p.low(i+1) != "search" || p.low(i+2) != "configuration" {
			return verb == "alter" && p.alterAction(from, to, ind)
		}
		i, what = i+2, "mapping"
	case "foreign":
		if p.low(from) != "import" || p.low(i+1) != "schema" {
			return false
		}
		i, what = i+1, "import"
	}
	words := utilityParts[what]
	if words == nil {
		return verb == "alter" && p.alterAction(from, to, ind)
	}
	first := once(words...)
	n := i + 1
	if p.low(i) != "mapping" {
		n = p.name(n, to)
	}
	if n = min(n, to); p.toks[i+1].text == "(" { // CREATE CAST (a AS b)
		n = p.match[i+1] + 1
	}
	value := -1 // the value of the option before, which may be spelled like an option
	starts := p.starts(n, to, func(w func(int) string, k int) bool {
		if k == value || w(k-1) == "," || w(k-1) == "=" || w(k-1) == "encrypted" || w(k-1) == "in" && what == "role" ||
			w(k) == "publication" && (w(k-1) == "set" || w(k-1) == "add" || w(k-1) == "drop") || !first(w(k)) {
			return false
		}
		if what == "database" && w(k) != "connection" {
			value = k + 1
		}
		return true
	})
	if len(starts) == 0 {
		return false
	}
	p.segments(from, to, ind, config.BreakAuto, starts)
	return true
}

// schemaElements writes CREATE SCHEMA … with the objects it creates, each on lines of its own.
func (p *printer) schemaElements(from, to int, ind string) bool {
	starts := p.starts(from+3, to, func(w func(int) string, k int) bool {
		return w(k) == "create" && w(k+1) != "on" && w(k+1) != "," || w(k) == "grant" && w(k+1) != "option"
	})
	if len(starts) == 0 {
		return false
	}
	p.expr(from, starts[0])
	for k, s := range starts {
		end := to
		if k+1 < len(starts) {
			end = starts[k+1]
		}
		p.nl(ind + p.unit)
		p.statement(s, end, ind+p.unit)
	}
	p.base = ind
	return true
}

// innerQuery returns the start of the query a statement such as EXPLAIN or CREATE VIEW ends in, 0 if
// there is none.
func (p *printer) innerQuery(from, to int) int {
	switch p.low(from) {
	case "explain", "declare", "prepare", "create":
	default:
		return 0
	}
	for i := from + 1; i < to; i++ {
		if j := p.match[i]; j > i {
			if p.toks[i].text == "(" && p.isQuery(i+1) && p.low(i-1) == "as" {
				return i
			}
			i = j
			continue
		}
		switch p.low(i) {
		case "select", "with", "insert", "update", "delete", "merge", "values":
			prev := p.low(i - 1)
			if prev == "as" || p.low(from) == "create" && (prev == "do" || prev == "also" || prev == "instead") || prev == "for" && p.low(from) == "declare" || p.low(from) == "explain" {
				if p.low(i) != "with" || p.low(i+1) == "recursive" || p.low(i+2) == "as" || p.low(i+2) == "(" {
					return i
				}
			}
		}
	}
	return 0
}

// prefixed writes a statement that ends in a query: on one line if it fits and its clauses are not
// broken anyway, else the query on lines of its own.
func (p *printer) prefixed(from, q, to int, ind string) {
	p.expr(from, q)
	w, one := p.flat(from, to)
	if mode, _ := p.clauseRule(kFrom); mode == config.BreakAlways || mode != config.BreakNever && !(one && p.indCols(ind)+w+p.semicolon(to) <= p.limit) {
		p.nl(ind)
	}
	if end := p.viewOption(q, to); end < to {
		p.query(q, end, ind)
		if mode, _ := p.clauseRule(kFrom); mode == config.BreakAlways {
			p.nl(ind)
		}
		p.expr(end, to)
		return
	}
	p.query(q, to, ind)
}

// viewOption returns where WITH [NO] DATA / WITH [LOCAL | CASCADED] CHECK OPTION at the end starts.
func (p *printer) viewOption(from, to int) int {
	for n := 2; n <= 4 && to-n > from; n++ {
		if i := to - n; p.low(i) == "with" && p.match[i] < 0 && (p.low(to-1) == "data" || p.low(to-1) == "option") {
			return i
		}
	}
	return to
}

// starts returns the tokens outside parentheses of [from, to) at which part says a part begins.
func (p *printer) starts(from, to int, part func(w func(int) string, i int) bool) []int {
	w := func(i int) string {
		if i < from-1 || i >= to {
			return ""
		}
		return p.low(i)
	}
	var out []int
	for i := from; i < to; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		if p.low(i-1) != "." && part(w, i) {
			out = append(out, i)
		}
	}
	return out
}

func should(mode config.BreakMode, fits bool) bool {
	return mode == config.BreakAlways || mode != config.BreakNever && !fits
}

// segments writes a statement whose parts begin at starts, each on a line one level deeper.
func (p *printer) segments(from, to int, ind string, mode config.BreakMode, starts []int) {
	for len(starts) > 0 && starts[0] <= from {
		starts = starts[1:]
	}
	if mode == config.BreakNever {
		p.oneLine(from, to)
		return
	}
	if len(starts) == 0 || !should(mode, p.fits(from, to, 1)) {
		p.looseExpr(from, to)
		return
	}
	p.looseExpr(from, starts[0])
	for k, s := range starts {
		end := to
		if k+1 < len(starts) {
			end = starts[k+1]
		}
		p.nl(ind + p.unit)
		p.looseExpr(s, end)
	}
	p.base = ind
}

// once is a part that begins at the first occurrence of one of the words.
func once(words ...string) func(string) bool {
	left := map[string]bool{}
	for _, w := range words {
		left[w] = true
	}
	return func(w string) bool {
		ok := left[w]
		delete(left, w)
		return ok
	}
}

func grantPart() func(func(int) string, int) bool {
	first := once("on", "to", "from", "granted")
	target := false
	return func(w func(int) string, i int) bool {
		if first(w(i)) {
			target = target || w(i) == "to" || w(i) == "from"
			return true
		}
		return w(i) == "with" && target || w(i) == "cascade" || w(i) == "restrict"
	}
}

// name returns the index behind `[IF [NOT] EXISTS] name` at i.
func (p *printer) name(i, to int) int {
	if p.low(i) == "if" && p.low(i+1) == "not" && p.low(i+2) == "exists" {
		i += 3
	} else if p.low(i) == "if" && p.low(i+1) == "exists" {
		i += 2
	}
	i++
	for i+1 < to && p.low(i) == "." {
		i += 2
	}
	return min(i, to)
}

func (p *printer) create(from, to int, ind string) bool {
	i := from + 1
	if p.low(i) == "or" && p.low(i+1) == "replace" {
		i += 2
	}
	for {
		switch p.low(i) {
		case "foreign":
			if p.low(i+1) == "table" {
				i++
				continue
			}
		case "constraint", "event", "temp", "temporary", "unlogged", "global", "local", "recursive", "materialized", "unique":
			i++
			continue
		}
		break
	}
	ddl := &p.cfg.DDL
	switch p.low(i) {
	case "schema":
		return p.schemaElements(from, to, ind)
	case "function", "procedure":
		return p.function(from, p.name(i+1, to), to, ind)
	case "table":
		n := p.name(i+1, to)
		if p.low(n) == "partition" && p.low(n+1) == "of" {
			first, by := once("for", "default", "tablespace", "using", "server", "options"), false
			p.segments(from, to, ind, ddl.CreatePartition.Break, p.starts(n, to, func(w func(int) string, i int) bool {
				if w(i) == "partition" {
					was := by
					by = by || w(i+1) == "by"
					return i == n || by && !was
				}
				return first(w(i)) || w(i) == "with" && w(i-1) != "values" || w(i) == "on" && w(i+1) == "commit"
			}))
			return true
		}
		if n < to && p.toks[n].text == "(" && p.match[n] > 0 && p.innerQuery(from, to) == 0 {
			p.definitions(from, n, to, ind, ddl.CreateTable.Break, ddl.CreateTable.Align)
			return true
		}
	case "view":
		n := p.name(i+1, to)
		q := p.innerQuery(from, to)
		if n < to && p.toks[n].text == "(" && p.match[n] > 0 && q > 0 {
			w, _ := p.flat(from, q)
			if should(ddl.CreateView.Columns, p.indCols(ind)+w <= p.limit) {
				p.run(from, n)
				p.parenList(n, p.match[n], ind)
				p.prefixed(p.match[n]+1, q, to, ind)
				return true
			}
		}
	case "index":
		on := false
		p.segments(from, to, ind, ddl.CreateIndex.Break, p.starts(i+1, to, func(w func(int) string, i int) bool {
			switch w(i) {
			case "on":
				was := on
				on = true
				return !was
			case "using", "include", "tablespace", "where":
				return on
			case "with":
				return on && w(i+1) == "("
			case "nulls":
				return on && (w(i+1) == "distinct" || w(i+1) == "not" && w(i+2) == "distinct")
			}
			return false
		}))
		return true
	case "trigger":
		n := p.name(i+1, to)
		timing, first := false, once("on", "from", "referencing", "for", "when", "execute")
		event := p.low(i-1) == "event"
		p.segments(from, to, ind, ddl.CreateTrigger.Break, p.starts(n, to, func(w func(int) string, i int) bool {
			switch w(i) {
			case "before", "after", "instead":
				was := timing
				timing = true
				return !was && !event
			case "deferrable":
				return w(i-1) != "not"
			case "not":
				return w(i+1) == "deferrable"
			}
			return first(w(i))
		}))
		return true
	case "policy":
		first := once("on", "as", "for", "to", "using")
		p.segments(from, to, ind, ddl.CreatePolicy.Break, p.starts(i+2, to, func(w func(int) string, i int) bool {
			return first(w(i)) || w(i) == "with" && w(i+1) == "check"
		}))
		return true
	case "sequence":
		p.sequence(from, i, to, ind)
		return true
	case "type":
		n := p.name(i+1, to)
		for n < to && p.match[n] < 0 {
			n++
		}
		if n < to && p.toks[n].text == "(" {
			p.definitions(from, n, to, ind, ddl.CreateType.Break, "")
			return true
		}
	case "domain":
		p.segments(from, to, ind, ddl.CreateDomain.Break, p.starts(p.name(i+1, to), to, func(w func(int) string, i int) bool {
			switch w(i) {
			case "default", "collate", "constraint":
				return true
			case "not":
				return w(i+1) == "null" && w(i-2) != "constraint"
			case "null":
				return w(i-1) != "not" && w(i-2) != "constraint" && w(i-1) != "default"
			case "check":
				return w(i-2) != "constraint"
			}
			return false
		}))
		return true
	case "extension":
		n := p.name(i+1, to)
		p.segments(from, to, ind, ddl.CreateExtension.Break, p.starts(n, to, func(w func(int) string, i int) bool {
			switch w(i) {
			case "with":
				return i == n
			case "schema", "version", "from":
				return w(i-1) != "with"
			}
			return w(i) == "cascade"
		}))
		return true
	}
	return false
}

func (p *printer) sequence(from, kw, to int, ind string) {
	p.segments(from, to, ind, p.cfg.DDL.CreateSequence.Break, p.starts(p.name(kw+1, to), to, func(w func(int) string, i int) bool {
		switch w(i) {
		case "as", "increment", "start", "restart", "cache", "owned", "logged", "unlogged", "no", "owner", "rename":
			return true
		case "minvalue", "maxvalue", "cycle":
			return w(i-1) != "no"
		}
		return false
	}))
}

var constraintWords = map[string]bool{"not": true, "null": true, "default": true, "primary": true, "references": true,
	"check": true, "unique": true, "generated": true, "constraint": true, "collate": true, "compression": true, "storage": true}

var tableConstraintWords = map[string]bool{"constraint": true, "primary": true, "unique": true, "foreign": true,
	"check": true, "exclude": true, "like": true}

// definitions writes CREATE TABLE name (…) / CREATE TYPE name AS (…): a definition per line.
func (p *printer) definitions(from, open, to int, ind string, mode config.BreakMode, align config.ColumnAlignMode) {
	end := p.match[open]
	if mode == config.BreakNever {
		p.run(from, end+1)
		p.oneLine(end+1, to)
		return
	}
	if end == open+1 || !should(mode, p.fits(from, to, 1)) {
		p.expr(from, to)
		return
	}
	p.run(from, open)
	if align == config.ColumnAlignTypes || align == config.ColumnAlignAll {
		p.alignColumns(p.splitCommas(open+1, end), align)
	}
	for _, it := range p.splitCommas(open+1, end) {
		// a long table constraint is broken into its parts, as in ALTER TABLE … ADD
		w, one := p.flat(it[0], it[1])
		if !one && len(p.constraintParts(it[0], it[1])) == 0 {
			p.columnBreaks(it[0], it[1], ind+p.unit) // (a comment inside)
		} else if one && p.indCols(ind+p.unit)+w+1 > p.limit {
			parts := p.constraintParts(it[0], it[1])
			for _, i := range parts {
				p.breaks[i] = ind + p.unit + p.unit
			}
			if len(parts) == 0 {
				p.columnBreaks(it[0], it[1], ind+p.unit)
			}
		}
	}
	p.parenList(open, end, ind)
	p.expr(end+1, to)
}

// columnBreaks plans the line breaks of a column definition that is too long for a line: the constraints
// that do not fit any more go to the next line, one level deeper.
func (p *printer) columnBreaks(from, to int, ind string) {
	parts := p.starts(from+2, to, func(w func(int) string, k int) bool {
		if w(k-2) == "constraint" {
			return false
		}
		switch w(k) {
		case "constraint", "generated", "check", "references", "primary", "unique", "match", "default":
			return w(k-1) != "set" && w(k-1) != "by"
		case "not":
			return w(k+1) == "null" || w(k+1) == "deferrable"
		case "null":
			return w(k-1) != "not" && w(k-1) != "set" && w(k-1) != "default"
		case "on":
			return w(k+1) == "delete" || w(k+1) == "update"
		case "deferrable":
			return w(k-1) != "not"
		}
		return false
	})
	if len(parts) == 0 {
		return
	}
	col, _ := p.flat(from, parts[0])
	col += p.indCols(ind)
	for i := from; i < parts[0]; i++ {
		col += p.pad[i]
	}
	for k, s := range parts {
		end, more := to, 1
		if k+1 < len(parts) {
			end, more = parts[k+1], 0
		}
		w, _ := p.flat(s, end)
		t := p.toks[s-1].trail
		if col+1+p.pad[s]+w+more > p.limit || len(t) > 0 && t[len(t)-1].line {
			delete(p.pad, s)
			p.breaks[s] = ind + p.unit
			col = p.indCols(ind+p.unit) + w
		} else {
			col += 1 + p.pad[s] + w
		}
	}
}

// alignColumns pads the names (and types) of column definitions so that they stand in columns.
func (p *printer) alignColumns(items [][2]int, align config.ColumnAlignMode) {
	type column struct{ typ, rest, name, typw int }
	var cols []column
	names, types := 0, 0
	for _, it := range items {
		if it[1]-it[0] < 2 || tableConstraintWords[p.low(it[0])] {
			continue
		}
		c := column{typ: it[0] + 1, rest: it[1]}
		for i := c.typ + 1; i < it[1]; i++ {
			if j := p.match[i]; j > i {
				i = j
				continue
			}
			if constraintWords[p.low(i)] {
				c.rest = i
				break
			}
		}
		if _, one := p.flat(it[0], c.rest); !one {
			continue
		}
		c.name, _ = p.flat(it[0], c.typ)
		c.typw, _ = p.flat(c.typ, c.rest)
		names = max(names, c.name)
		if c.rest < it[1] {
			types = max(types, c.typw)
		}
		cols = append(cols, c)
	}
	for _, c := range cols {
		p.pad[c.typ] = names - c.name
		if align == config.ColumnAlignAll && c.rest < len(p.toks) && p.toks[c.rest].text != "," && p.toks[c.rest].text != ")" {
			p.pad[c.rest] = max(0, types-c.typw)
		}
	}
}

func (p *printer) alter(from, to int, ind string) bool {
	if p.low(from+1) == "sequence" {
		p.sequence(from, from+1, to, ind)
		return true
	}
	if p.low(from+1) == "default" && p.low(from+2) == "privileges" {
		for i := from + 3; i < to; i++ {
			if w := p.low(i); (w == "grant" || w == "revoke") && p.low(i-1) != "role" && p.low(i-1) != "schema" && p.low(i-1) != "," {
				starts := append([]int{i}, p.starts(i+1, to, grantPart())...)
				p.segments(from, to, ind, p.cfg.DDL.Grant.Break, starts)
				return true
			}
		}
	}
	i := from + 2
	if p.low(from+1) == "foreign" && p.low(i) == "table" {
		i++
	} else if p.low(from+1) != "table" || p.low(i) == "all" {
		return false
	}
	if p.low(i) == "if" && p.low(i+1) == "exists" {
		i += 2
	}
	if p.low(i) == "only" {
		i++
	}
	i = p.name(i, to)
	if p.low(i) == "*" {
		i++
	}
	if i >= to {
		return false
	}
	items := p.splitCommas(i, to)
	fits := p.fits(from, to, 1)
	parts := make([][]int, len(items))
	constraints := false
	for k, it := range items {
		parts[k] = p.constraintParts(it[0], it[1])
		if len(parts[k]) > 0 && (p.cfg.DDL.AlterTable.Constraints == config.BreakAlways || !fits && p.cfg.DDL.AlterTable.Constraints != config.BreakNever) {
			constraints = true
		} else {
			parts[k] = nil
		}
	}
	if mode := p.cfg.DDL.AlterTable.Break; !constraints && !should(mode, fits) && !(mode == config.BreakAuto && len(items) > 1) {
		p.oneLine(from, to)
		return true
	}
	p.run(from, i)
	inner := ind + p.unit
	start := p.cfg.Content.CommaPosition == config.CommaStart
	for k, it := range items {
		if k > 0 && start {
			p.nl(leadComma(inner))
			p.leadInd = inner
			p.emit(it[0] - 1)
			p.base = inner
		} else {
			p.nl(inner)
		}
		s := it[0]
		w, one := p.flat(it[0], it[1])
		if p.cfg.DDL.AlterTable.Constraints != config.BreakAlways && one && p.indCols(inner)+w+1 <= p.limit {
			parts[k] = nil // (it fits on a line of its own)
		}
		if len(parts[k]) == 0 && (!one || p.indCols(inner)+w+1 > p.limit) {
			switch p.low(s) {
			case "add":
				p.columnBreaks(s, it[1], inner)
			case "attach":
				for q := s; q < it[1]; q++ {
					if p.low(q) == "for" && p.low(q+1) == "values" {
						p.breaks[q] = inner + p.unit
					}
				}
			}
		}
		for _, q := range parts[k] {
			p.expr(s, q)
			p.nl(inner + p.unit)
			s = q
		}
		p.exprTail(s, it[1], 1)
		p.base = inner
		if k < len(items)-1 && !start {
			p.emit(it[1])
		}
	}
	p.base = ind
	return true
}

// constraintParts returns where the parts of [ADD] [CONSTRAINT name] PRIMARY KEY | FOREIGN KEY | … begin.
func (p *printer) constraintParts(from, to int) []int {
	i := from
	if p.low(from) == "add" {
		i++
	}
	named := p.low(i) == "constraint"
	if named {
		i += 2
	}
	switch p.low(i) {
	case "primary", "foreign", "unique", "check", "exclude":
	default:
		return nil
	}
	return p.starts(i, to, func(w func(int) string, k int) bool {
		switch w(k) {
		case "references", "match":
			return true
		case "on":
			return w(k+1) == "delete" || w(k+1) == "update"
		case "deferrable":
			return w(k-1) != "not"
		case "not":
			return w(k+1) == "deferrable" || w(k+1) == "valid"
		}
		return named && k == i
	})
}

func (p *printer) drop(from, to int, ind string) bool {
	i := from + 1
	switch p.low(i) {
	case "table", "view", "index", "sequence", "schema", "type", "domain", "extension", "collation", "role", "user", "group", "database":
		i++
	case "materialized", "foreign":
		if p.low(i+1) != "view" && p.low(i+1) != "table" {
			return false
		}
		i += 2
	default:
		return false
	}
	if p.low(i) == "concurrently" {
		i++
	}
	if p.low(i) == "if" && p.low(i+1) == "exists" {
		i += 2
	}
	end := to
	if l := p.low(to - 1); to-1 > i && (l == "cascade" || l == "restrict") {
		end--
	}
	if p.cfg.DDL.Drop.Break == config.BreakNever {
		p.oneLine(from, to)
		return true
	}
	items := p.splitCommas(i, end)
	if len(items) < 2 || !should(p.cfg.DDL.Drop.Break, p.fits(from, to, 1)) {
		return false
	}
	p.run(from, i)
	p.nl(ind + p.unit)
	p.list(items, ind+p.unit, false)
	if end < to {
		p.nl(ind)
		p.emit(end)
	}
	p.base = ind
	return true
}

// function writes CREATE FUNCTION / PROCEDURE: the parameters, the options and the body.
func (p *printer) function(from, open, to int, ind string) bool {
	if open >= to || p.toks[open].text != "(" || p.match[open] < 0 {
		return false
	}
	end := p.match[open]
	atomic := -1
	for i := end; i+1 < to; i++ {
		if j := p.match[i]; j > i {
			i = j
			continue
		}
		if p.low(i) == "begin" && p.low(i+1) == "atomic" {
			atomic = i
			break
		}
	}
	stop := to
	if atomic >= 0 {
		stop = atomic
	}
	body := stop
	for i := end + 1; i < stop; i++ {
		if c := p.toks[i].text[0]; c == '$' || c == '\'' && p.low(i-1) == "as" && strings.Contains(p.toks[i].text, "\n") {
			body = i
			break
		}
	}
	w, one := p.flat(from, body)
	fits := one && p.indCols(ind)+w+3 <= p.limit
	cf := p.cfg.DDL.CreateFunction
	// a single parameter gains nothing from a line of its own: the options are broken instead
	single := cf.Params != config.BreakAlways && len(p.splitCommas(open+1, end)) == 1 && p.fits(from, end+1, 0)
	if end > open+1 && should(cf.Params, fits) && !single {
		p.run(from, open)
		p.parenList(open, end, ind)
	} else if cf.Params == config.BreakNever {
		p.run(from, end+1)
	} else {
		p.expr(from, end+1)
	}
	starts := p.starts(end+1, stop, func(w func(int) string, i int) bool {
		switch w(i) {
		case "returns":
			return w(i+1) != "null"
		case "language", "window", "immutable", "stable", "volatile", "leakproof", "strict", "external", "parallel", "cost",
			"rows", "support", "set", "transform", "as", "called", "return":
			return w(i-1) != "not"
		case "security":
			return w(i-1) != "external"
		case "not":
			return w(i+1) == "leakproof"
		}
		return false
	})
	// (the end of a broken parameter list is a line the options can go on)
	short := body == stop || strings.ContainsAny(p.toks[body].text, "\r\n") || p.fits(end+1, stop, 1) // (AS $$ SELECT 1 $$)
	each := should(cf.Options, short && (fits || !single && p.fits(end+1, body, 3)))
	if len(starts) == 0 || starts[0] != end+1 {
		p.expr(end+1, stop)
	}
	for k, s := range starts {
		e := stop
		if k+1 < len(starts) {
			e = starts[k+1]
		}
		if k == 0 && s != end+1 {
			// (something this list does not know came first and is written already)
			p.base = ind
			return p.rest(s, to, ind)
		}
		if each || s > body {
			if each {
				p.nl(ind)
			}
		}
		if p.low(s) == "returns" && p.low(s+1) == "table" && p.match[s+2] == e-1 && e-1 > s+3 {
			w, one := p.flat(s, e)
			if should(cf.Params, one && p.indCols(ind)+w <= p.limit) {
				p.run(s, s+2)
				p.parenList(s+2, e-1, ind)
				continue
			}
		}
		p.expr(s, e)
		p.base = ind
	}
	if atomic >= 0 {
		p.atomicBody(atomic, to, ind)
	}
	return true
}

func (p *printer) rest(from, to int, ind string) bool {
	p.expr(from, to)
	return true
}

// atomicBody writes BEGIN ATOMIC statement; … END.
func (p *printer) atomicBody(from, to int, ind string) {
	p.nl(ind)
	p.run(from, from+2)
	end := to
	for end > from && p.low(end-1) != "end" {
		end--
	}
	s := from + 2
	for i := s; i < end-1; i++ {
		if j := p.match[i]; j > i {
			i = j
		}
		if p.toks[i].text == ";" {
			p.nl(ind + p.unit)
			p.statement(s, i+1, ind+p.unit)
			s = i + 1
		}
	}
	if s < end-1 {
		p.nl(ind + p.unit)
		p.statement(s, end-1, ind+p.unit)
	}
	p.nlLead(ind, ind+p.unit)
	p.run(end-1, to)
}
