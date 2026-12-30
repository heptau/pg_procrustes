package formatter

import (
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
	for i := 0; i < len(tokens); i++ {
		if body && low(i) == "rowtype" && low(i-1) == "%" {
			mark(i)
		}
		switch low(i - 1) {
		case "", ";", "begin", "then", "else", "loop", "in", "for", "query":
		default:
			continue
		}
		word, kind := low(i), ""
		switch word {
		case "explain", "vacuum", "analyze", "reindex", "cluster":
			if low(i+1) != "(" {
				continue
			}
		case "copy":
		case "create", "alter":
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
			case (kind == "operator" || kind == "aggregate" || kind == "type") && item && definitionOptions[w] && low(k+1) == "=":
				mark(k)
			}
		}
	}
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
