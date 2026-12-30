package formatter

import (
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// nameProbeBudget limits the work of markKeywordNames for one statement: its length times the number of
// words to ask for. Beyond it the words keep the case of keywords, as if they were some.
const nameProbeBudget = 16 << 20

// markKeywordNames marks the names that are spelled like unreserved keywords: DROP TABLE location, COMMENT
// ON TYPE cube, GRANT … TO admin. The tree has no location for most of them, so the grammar is asked: a
// word that can be replaced by any identifier is a name (or an option the grammar does not know), a
// keyword of the statement cannot. The names the tree does locate are left out.
func markKeywordNames(sql string, result *pg_query.ParseResult, pos *astPositions) {
	scan, err := pg_query.Scan(sql)
	if err != nil {
		return
	}
	next := 0
	for _, st := range result.Stmts {
		from, to := int(st.StmtLocation), len(sql)
		if st.StmtLen > 0 {
			to = from + int(st.StmtLen)
		}
		var toks []rawToken
		for ; next < len(scan.Tokens) && int(scan.Tokens[next].Start) < to; next++ {
			t := scan.Tokens[next]
			if text := sql[t.Start:t.End]; int(t.Start) >= from && !isCommentText(text) {
				toks = append(toks, rawToken{start: int(t.Start), end: int(t.End), text: text, kind: t.KeywordKind})
			}
		}
		var ask []int
		for i, t := range toks {
			if i == 0 || t.kind != pg_query.KeywordKind_UNRESERVED_KEYWORD || toks[i-1].text == "." || dataTypeNames[strings.ToLower(t.text)] ||
				pos.tables[t.start] || pos.columns[t.start] || pos.functions[t.start] || pos.schemas[t.start] || isWordOfPhrase(toks, i) {
				continue
			}
			ask = append(ask, i)
		}
		if len(ask)*(to-from) > nameProbeBudget {
			continue
		}
		for _, i := range ask {
			if _, err := pg_query.IsUtilityStmt(sql[from:toks[i].start] + "zq" + sql[toks[i].end:to]); err == nil {
				pos.names[toks[i].start] = true
			}
		}
	}
}

// isWordOfPhrase reports whether tokens[i] is a word that belongs to the statement although an identifier
// could stand in its place: the field of EXTRACT, a privilege, the value of an option, ….
func isWordOfPhrase(tokens []rawToken, i int) bool {
	low := func(k int) string {
		if k < 0 || k >= len(tokens) {
			return ""
		}
		return strings.ToLower(tokens[k].text)
	}
	prev := low(i - 1)
	switch low(i) {
	case "off", "local", "scroll", "new", "old":
		return true
	case "scalar": // IS JSON SCALAR
		return prev == "json" && (low(i-2) == "is" || low(i-2) == "not")
	case "keys": // WITH UNIQUE KEYS
		return prev == "unique"
	case "admin", "inherit": // GRANT … WITH ADMIN OPTION, INHERIT FALSE
		if next := low(i + 1); (low(0) == "grant" || low(0) == "revoke") && (next == "option" || next == "true" || next == "false") {
			return true
		}
	case "value": // CHECK (value > 0) of a domain
		return low(1) == "domain" && insideParens(tokens, 0, i)
	case "unbounded":
		return low(i+1) == "preceding" || low(i+1) == "following"
	case "sql":
		return prev == "language"
	case "year", "month", "day", "hour", "minute", "second":
		if prev == "(" && low(i-2) == "extract" || strings.HasPrefix(prev, "'") && (low(i-2) == "interval" || low(i-2) == ")") {
			return true
		}
	case "double":
		return low(i+1) == "precision"
	case "system":
		return prev == "tablesample"
	}
	if low(0) == "grant" || low(0) == "revoke" || low(0) == "alter" && low(1) == "default" {
		// the privileges: GRANT … ON
		on, start := -1, -1
		for k := range tokens {
			switch low(k) {
			case "grant", "revoke":
				if start < 0 {
					start = k // (not the one of WITH GRANT OPTION)
				}
			case "on":
				if on < 0 {
					on = k
				}
			}
		}
		if on >= 0 && i > start && i < on && !insideParens(tokens, start, i) {
			return true
		}
	}
	if insideParens(tokens, 0, i) && definitionStatement(low(0)) {
		// the value of an option: FORMAT csv, storage = external
		if prev == "=" {
			return !nameOptions[low(i-2)]
		}
		if (prev == "format" || prev == "header" || prev == "freeze") && (low(i-2) == "(" || low(i-2) == ",") {
			return true
		}
	}
	return false
}

// nameOptions are the options (name = value) whose value is the name of a type or a function.
var nameOptions = wordSet("leftarg rightarg basetype stype mstype subtype element like procedure function commutator " +
	"negator restrict join sfunc finalfunc combinefunc serialfunc deserialfunc msfunc minvfunc mfinalfunc sortop input output " +
	"receive send typmod_in typmod_out analyze subscript subtype_opclass collation canonical subtype_diff multirange_type_name template copy parser start gettoken end lextypes")

func definitionStatement(first string) bool {
	switch first {
	case "create", "alter", "copy", "explain", "vacuum", "analyze", "reindex", "cluster":
		return true
	}
	return false
}

func insideParens(tokens []rawToken, from, i int) bool {
	depth := 0
	for k := from; k < i; k++ {
		switch tokens[k].text {
		case "(":
			depth++
		case ")":
			depth--
		}
	}
	return depth > 0
}
