package formatter

import (
	"slices"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// utilityOptions are the option names in the parentheses right behind EXPLAIN, VACUUM, …. Some of them are
// keywords of the scanner (ANALYZE, FORMAT), the others (BUFFERS) are plain identifiers.
var utilityOptions = map[string]map[string]bool{
	"explain": wordSet("analyze verbose costs settings generic_plan buffers serialize wal timing summary memory format"),
	"vacuum": wordSet("full freeze verbose analyze disable_page_skipping skip_locked index_cleanup process_main " +
		"process_toast truncate parallel skip_database_stats only_database_stats buffer_usage_limit"),
	"analyze": wordSet("verbose skip_locked buffer_usage_limit"),
	"reindex": wordSet("concurrently tablespace verbose"),
	"cluster": wordSet("verbose"),
	"copy": wordSet("format freeze delimiter null default header quote escape force_quote force_not_null force_null " +
		"on_error encoding log_verbosity"),
}

// definitionOptions are the names in CREATE OPERATOR / AGGREGATE / TYPE … (name = value, …).
var definitionOptions = wordSet("leftarg rightarg procedure function commutator negator restrict join hashes merges " +
	"basetype sfunc stype sspace finalfunc finalfunc_extra finalfunc_modify combinefunc serialfunc deserialfunc initcond " +
	"msfunc minvfunc mstype msspace mfinalfunc mfinalfunc_extra mfinalfunc_modify minitcond sortop hypothetical parallel " +
	"input output receive send typmod_in typmod_out analyze subscript internallength passedbyvalue alignment storage like " +
	"category preferred default element delimiter collatable " +
	"subtype subtype_opclass collation canonical subtype_diff multirange_type_name")

// searchOptions are the names in CREATE TEXT SEARCH … (name = value, …), collationOptions the ones of
// CREATE COLLATION.
var (
	searchOptions    = wordSet("parser copy template init lexize start gettoken end headline lextypes")
	collationOptions = wordSet("locale lc_collate lc_ctype provider deterministic rules version")
)

// roleOptions are the options of CREATE / ALTER ROLE that are no keywords of the scanner.
var roleOptions = wordSet("superuser nosuperuser createdb nocreatedb createrole nocreaterole inherit noinherit login nologin " +
	"replication noreplication bypassrls nobypassrls")

// databaseOptions are the options of CREATE / ALTER DATABASE, each followed by its value.
var databaseOptions = wordSet("owner template encoding strategy locale lc_collate lc_ctype builtin_locale icu_locale icu_rules " +
	"locale_provider collation_version tablespace allow_connections connection is_template oid")

// extractFields are the fields of EXTRACT(field FROM …) that are no keywords of the scanner.
var extractFields = wordSet("century decade dow doy epoch isodow isoyear julian microseconds millennium milliseconds quarter " +
	"timezone timezone_hour timezone_minute week")

func wordSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// markContextWords marks the words that are keywords only where they stand and that the scanner reports
// as identifiers: they take the case of the keywords around them. tokens holds no comments; body says
// that they are the ones of a PL/pgSQL body.
func markContextWords(tokens []rawToken, pos *astPositions, body bool) {
	low := func(i int) string {
		if i < 0 || i >= len(tokens) {
			return ""
		}
		return strings.ToLower(tokens[i].text)
	}
	mark := func(i int) {
		if tokens[i].text[0] != '"' {
			pos.words[tokens[i].start] = true
		}
	}
	schema := false
	var calls []string // the words in front of the open parentheses
	for i := 0; i < len(tokens); i++ {
		switch w, prev := low(i), low(i-1); {
		case w == "(":
			calls = append(calls, prev)
		case w == ")" && len(calls) > 0:
			calls = calls[:len(calls)-1]
		case prev == ":" && low(i-2) == "[" && tokens[i-1].end == tokens[i].start && w[0] != '"':
			// a[:n] is SQL, but psql puts its variable n there, whose name is case-sensitive
			delete(pos.columns, tokens[i].start)
			pos.names[tokens[i].start] = true
		case body && w == "rowtype" && prev == "%":
			mark(i)
		case w == "path" && strings.HasPrefix(low(i+1), "'") && (slices.Contains(calls, "xmltable") || slices.Contains(calls, "json_table")):
			mark(i)
		case prev == "format" && (low(i-2) == "(" || low(i-2) == ",") && (w == "text" || w == "json" || w == "xml" || w == "yaml" || w == "binary"),
			prev == "format" && w == "json" && len(calls) > 0: // EXPLAIN (FORMAT JSON), JSON_ARRAY(x FORMAT JSON)
			mark(i)
		case w == "json" && (prev == "is" || prev == "not" && low(i-2) == "is"): // (x IS JSON OBJECT)
			mark(i)
		case len(calls) > 0 && calls[len(calls)-1] == "options" && tokens[i].kind != pg_query.KeywordKind_NO_KEYWORD &&
			(strings.HasPrefix(low(i+1), "'") || prev == "drop"): // OPTIONS (user 'x', SET password 'y', DROP type)
			pos.names[tokens[i].start] = true
		case prev == "(" && low(i-2) == "extract" && low(i+1) == "from" && extractFields[w]:
			mark(i)
		}
		switch low(i - 1) {
		case "", ";", "begin", "then", "else", "loop", "in", "for", "query":
		default:
			if low(i) != "create" || !schema { // (CREATE SCHEMA s CREATE TABLE …)
				continue
			}
		}
		schema = low(i) == "create" && (schema || low(i+1) == "schema")
		word, kind := low(i), ""
		switch word {
		case "explain", "vacuum", "analyze", "reindex", "cluster":
			if low(i+1) != "(" {
				continue
			}
		case "copy":
		case "grant", "revoke":
			markPrivileges(tokens, i, mark)
			continue
		case "create", "alter":
			switch next := low(i + 1); next {
			case "default":
				if low(i+2) == "privileges" {
					markPrivileges(tokens, i, mark)
				}
			case "role", "user", "group", "domain", "database", "collation":
				kind = next
			case "text":
				if low(i+2) == "search" {
					kind = "search"
				}
			case "foreign":
				if low(i+2) == "table" {
					kind = "table"
				}
			}
			if kind == "user" && low(i+2) == "mapping" {
				continue
			}
			if kind == "database" {
				markDatabaseOptions(tokens, i+3, mark)
				continue
			}
			for k := i + 1; k < i+4 && kind == ""; k++ {
				switch w := low(k); w {
				case "function", "procedure", "routine", "policy", "table", "operator", "aggregate", "type":
					kind = w
				}
			}
			if kind == "" {
				continue
			}
		default:
			continue
		}
		depth, target := 0, word != "copy"
	statement:
		for k := i + 1; k < len(tokens); k++ {
			w, prev := low(k), low(k-1)
			item := depth == 1 && (prev == "(" || prev == ",")
			switch {
			case w == "(" || w == "[":
				depth++
			case w == ")" || w == "]":
				if depth--; depth == 0 && kind == "" && word != "copy" {
					break statement
				}
			case w == ";" && depth == 0:
				break statement
			case word == "copy" && depth == 0 && (w == "to" || w == "from"):
				target = true // (the parentheses before it hold columns or a query)
			case kind == "" && item && utilityOptions[word][w]:
				if target {
					mark(k)
				}
			case kind == "policy" && depth == 0 && prev == "as" && (w == "permissive" || w == "restrictive"):
				mark(k)
			case (kind == "function" || kind == "procedure" || kind == "routine") && depth == 0 && prev == "parallel" &&
				(w == "safe" || w == "unsafe" || w == "restricted"):
				mark(k)
			case kind == "table" && depth == 0 && prev == "by" && low(k-2) == "partition" && (w == "hash" || w == "list" || w == "range"):
				mark(k)
			case kind == "table" && item && (w == "modulus" || w == "remainder") && k > 3 && partitionBound(tokens, k):
				mark(k)
			case (kind == "operator" || kind == "aggregate" || kind == "type") && item && definitionOptions[w] && (low(k+1) == "=" || low(k+1) == "," || low(k+1) == ")"):
				mark(k) // (also without a value: HASHES, MERGES)
			case kind == "search" && item && searchOptions[w] && low(k+1) == "=",
				kind == "collation" && item && collationOptions[w] && low(k+1) == "=":
				mark(k)
			case kind == "domain" && depth > 0 && w == "value":
				mark(k)
			case kind == "table" && depth > 0 && (w == "minvalue" || w == "maxvalue") && rangeBound(tokens, k):
				mark(k)
			case kind == "table" && prev == "storage" && low(k-2) != "(" && low(k-2) != "," &&
				(w == "plain" || w == "external" || w == "extended" || w == "main"):
				mark(k)
			case kind == "role" || kind == "user" || kind == "group":
				if w == "set" || w == "reset" || w == "rename" {
					break statement // (ALTER ROLE r SET option TO value)
				}
				switch prev {
				case "role", "group", "user", "admin", ",":
				default:
					if roleOptions[w] {
						mark(k)
					}
				}
			}
		}
	}
}

// markPrivileges marks the privileges of GRANT / REVOKE … ON that are no keywords of the scanner.
func markPrivileges(tokens []rawToken, from int, mark func(int)) {
	var found []int
	depth := 0
	for k := from + 1; k < len(tokens); k++ {
		switch strings.ToLower(tokens[k].text) {
		case "(":
			depth++
		case ")":
			depth--
		case "usage", "connect", "maintain":
			if prev := strings.ToLower(tokens[k-1].text); depth == 0 && prev != "schema" && prev != "role" && prev != "user" {
				found = append(found, k)
			}
		case "on":
			for _, f := range found {
				mark(f)
			}
			return
		case "to", "from", ";": // (GRANT role TO …)
			return
		case "grant", "revoke": // (ALTER DEFAULT PRIVILEGES FOR ROLE usage GRANT …)
			found = nil
		}
	}
}

// markDatabaseOptions marks the names of the options [WITH] name [=] value … at tokens[k].
func markDatabaseOptions(tokens []rawToken, k int, mark func(int)) {
	low := func(i int) string {
		if i >= len(tokens) {
			return ""
		}
		return strings.ToLower(tokens[i].text)
	}
	if low(k) == "with" {
		k++
	}
	if low(k) == "owner" && low(k+1) == "to" { // (ALTER DATABASE d OWNER TO r)
		return
	}
	for databaseOptions[low(k)] {
		mark(k)
		if low(k) == "connection" {
			k++ // LIMIT
		}
		if k++; low(k) == "=" {
			k++
		}
		if low(k) == "-" {
			k++
		}
		k++
	}
}

// rangeBound reports whether tokens[k] stands in FOR VALUES FROM ( … ) TO ( … ).
func rangeBound(tokens []rawToken, k int) bool {
	low := func(i int) string {
		if i < 0 {
			return ""
		}
		return strings.ToLower(tokens[i].text)
	}
	for k--; k > 0 && tokens[k].text != "("; k-- {
		if tokens[k].text == ")" {
			return false
		}
	}
	if low(k-1) == "to" && low(k-2) == ")" {
		for k -= 2; k > 0 && !(tokens[k].text == "(" && low(k-1) == "from" && low(k-2) == "values"); k-- {
			if low(k) == ";" {
				return false
			}
		}
	}
	return low(k-1) == "from" && low(k-2) == "values"
}

// partitionBound reports whether tokens[k] stands in FOR VALUES WITH ( … ).
func partitionBound(tokens []rawToken, k int) bool {
	for k > 0 && tokens[k].text != "(" {
		k--
	}
	return k > 2 && strings.EqualFold(tokens[k-1].text, "with") && strings.EqualFold(tokens[k-2].text, "values")
}

// collectBodyExpressions reads the expressions of a PL/pgSQL body that belong to no SQL statement
// (v := …, IF … THEN, RETURN …): what its subqueries hold, and the calls and names spelled like
// keywords (format(…), name), which only a tree can tell from keywords. It returns what it has read of
// the text as a whole.
func collectBodyExpressions(sql string, tokens []rawToken, pos *astPositions, covered [][2]int) [][2]int {
	code := make([]rawToken, 0, len(tokens))
	next := 0
	for _, t := range tokens {
		for next < len(covered) && covered[next][1] <= t.start {
			next++
		}
		if !isCommentText(t.text) && (next >= len(covered) || t.start < covered[next][0]) {
			code = append(code, t)
		} else if !isCommentText(t.text) && (len(code) == 0 || code[len(code)-1].text != ";") {
			code = append(code, rawToken{start: t.start, end: t.start, text: ";"}) // (a statement that was read)
		}
	}
	low := func(i int) string {
		if i < 0 || i >= len(code) {
			return ""
		}
		return strings.ToLower(code[i].text)
	}
	closing := func(i int) int {
		d := 0
		for k := i; k < len(code); k++ {
			switch code[k].text {
			case "(":
				d++
			case ")":
				if d--; d == 0 {
					return k
				}
			case ";":
				return -1
			}
		}
		return -1
	}
	var read [][2]int
	for i := 0; i < len(code); i++ {
		if code[i].text != "(" || low(i+1) != "select" && low(i+1) != "with" {
			continue
		}
		j := closing(i)
		if j < 0 {
			continue
		}
		from, to := code[i].end, code[j].start
		if _, err := pg_query.Parse(sql[from:to]); err != nil {
			continue
		}
		pos.mergeShifted(collectASTPositions(sql[from:to], nil), from)
		read = append(read, [2]int{from, to})
		i = j
	}
	for i := 0; i < len(code); i++ {
		switch low(i) {
		case ":=", "if", "elsif", "elseif", "while", "when", "return", "execute", "assert", "case":
		default:
			continue
		}
		if w := low(i + 1); low(i) == "return" && (w == "next" || w == "query") {
			continue // (RETURN NEXT, RETURN QUERY EXECUTE …)
		}
		end, depth, cases, names := i+1, 0, 0, false
	expression:
		for ; end < len(code); end++ {
			switch w := low(end); w {
			case "(", "[":
				depth++
			case ")", "]":
				depth--
			case "case":
				cases++
			case "end":
				cases--
			case ";":
				break expression
			case "when":
				if depth == 0 && cases == 0 {
					break expression // (CASE x WHEN …, the statement)
				}
			case "then", "loop", "into", "using":
				if depth == 0 && cases == 0 {
					break expression
				}
			}
			names = names || code[end].kind != pg_query.KeywordKind_NO_KEYWORD && code[end].kind != pg_query.KeywordKind_RESERVED_KEYWORD
		}
		if !names || end >= len(code) {
			continue
		}
		const sel = "SELECT "
		text := sel + sql[code[i+1].start:code[end].start]
		if _, err := pg_query.Parse(text); err != nil {
			continue
		}
		off := code[i+1].start - len(sel)
		found := collectASTPositions(text, nil)
		for at := range found.functions {
			pos.functions[at+off] = true
		}
		for _, tl := range found.typeLocs {
			pos.typeLocs = append(pos.typeLocs, typeLoc{loc: tl.loc + off})
		}
		for _, t := range code[i+1 : end] {
			if w := strings.ToLower(t.text); found.columns[t.start-off] && t.kind != pg_query.KeywordKind_NO_KEYWORD && w != "new" && w != "old" {
				pos.columns[t.start] = true
			}
		}
		i = end - 1
	}
	return read
}
