package formatter

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
)

// The output check: the formatter must change how SQL is written, never what it means. After a
// statement is formatted, the parse tree of the result (made by PostgreSQL's own parser) is
// compared with the tree of the input. Positions are no part of the comparison, and a few
// spellings that the formatter is allowed to change and that the parser reads in two ways (ASC
// written out, ...) are brought to one form first. The code inside a function body is compared
// the same way: through the tree of the PL/pgSQL parser for plpgsql, through the SQL parser for
// sql, with every query inside it reduced to its tree.

// bodyForm is a function body reduced for comparison: its tree (nil when the code was not accepted
// by the PL/pgSQL parser) and its constants as written. Trees are compared only when both sides have
// one; otherwise the constants are all that is compared.
type bodyForm struct {
	tree   any
	consts []string
}

// equal is reflect.DeepEqual that knows bodyForm.
func equal(a, b any) bool {
	switch x := a.(type) {
	case bodyForm:
		y, ok := b.(bodyForm)
		if !ok || !reflect.DeepEqual(x.consts, y.consts) {
			return false
		}
		return x.tree == nil || y.tree == nil || equal(x.tree, y.tree)
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !equal(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !equal(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

// treeNorm holds what depends on the config: the options that change the tree on purpose.
type treeNorm struct {
	removePublic bool // schema_qualification: remove_public drops "public." from names
	notIn        bool // not_in: not_in / not_equals_all rewrite a NOT IN to the other form
	orderAsc     bool // order_asc: add / remove write ASC out or leave it out
	typeForm     bool // data_types.form: long / short / long_no_space rewrite the names of types
}

// OutputChangedError is returned by Format when the parse tree of the formatted text is not that
// of the input (output_check: fail): the formatter would have changed what the SQL means, so
// nothing is written. It is a bug of pg_procrustes: please report it with the statement.
type OutputChangedError struct {
	Statement int    // 1-based number of the statement in the text that was checked
	Snippet   string // the start of that statement
	Detail    string // what differs
}

func (e *OutputChangedError) Error() string {
	return fmt.Sprintf("formatting would change the meaning of statement %d (%s): %s "+
		"(this is a bug in pg_procrustes, please report it; output_check: off disables this check)",
		e.Statement, e.Snippet, e.Detail)
}

// corruptForTest, set by tests only, changes the text the check sees (never the result), to make a
// formatter bug the check must find.
var corruptForTest func(out string) string

// checkOutput is treeDiff as an error, nil when the trees are the same or the check is off.
func checkOutput(cfg *config.Config, in, out string) error {
	if cfg.OutputCheck == config.OutputCheckOff {
		return nil
	}
	if corruptForTest != nil {
		out = corruptForTest(out)
	}
	if d := treeDiff(cfg, in, out); d != nil {
		return d // (not "return treeDiff(…)": a nil *OutputChangedError is no nil error)
	}
	return nil
}

// treeDiff compares the parse trees of the statements of in and out. It returns nil when they are
// the same (or in is no valid SQL, so there is nothing to compare against).
func treeDiff(cfg *config.Config, in, out string) *OutputChangedError {
	z := treeNorm{removePublic: cfg.SchemaQual == config.SchemaQualRemovePublic,
		notIn:    cfg.NotIn == config.NotInNotIn || cfg.NotIn == config.NotInNotEqualsAll,
		orderAsc: cfg.OrderAsc == config.OrderAscAdd || cfg.OrderAsc == config.OrderAscRemove,
		typeForm: cfg.DataTypes.Form != config.TypeFormPreserve && cfg.DataTypes.Form != ""}
	a, texts, err := z.topTrees(in)
	if err != nil {
		return nil
	}
	b, _, err := z.topTrees(out)
	if err != nil {
		return &OutputChangedError{Statement: 1, Snippet: snippet(in), Detail: "the formatted text does not parse: " + err.Error()}
	}
	if len(a) != len(b) {
		return &OutputChangedError{Statement: 1, Snippet: snippet(in),
			Detail: fmt.Sprintf("the number of statements changed from %d to %d", len(a), len(b))}
	}
	for i := range a {
		if !equal(a[i], b[i]) {
			return &OutputChangedError{Statement: i + 1, Snippet: snippet(texts[i]), Detail: firstDifference(a[i], b[i], "")}
		}
	}
	return nil
}

// snippet is the start of the first line of a statement that is no comment.
func snippet(sql string) string {
	for _, line := range strings.Split(sql, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		if len(t) > 60 {
			t = t[:60] + "…"
		}
		return t
	}
	return ""
}

// trees parses sql and returns the normalized tree of every statement.
func (z treeNorm) trees(sql string) ([]any, error) {
	t, _, err := z.topTrees(sql)
	return t, err
}

// topTrees is trees that also returns the text of each statement.
func (z treeNorm) topTrees(sql string) ([]any, []string, error) {
	js, err := pg_query.ParseToJSON(sql)
	if err != nil {
		return nil, nil, err
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(js), &root); err != nil {
		return nil, nil, err
	}
	stmts, _ := root["stmts"].([]any)
	out := make([]any, 0, len(stmts))
	texts := make([]string, 0, len(stmts))
	for _, s := range stmts {
		raw, _ := s.(map[string]any)
		start, _ := raw["stmt_location"].(float64)
		length, _ := raw["stmt_len"].(float64)
		text := sql[int(start):]
		if length > 0 && int(start+length) <= len(sql) {
			text = sql[int(start):int(start+length)]
		}
		out = append(out, z.tree(raw["stmt"], text))
		texts = append(texts, text)
	}
	return out, texts, nil
}

// dropKeys are the fields that say where something is in the text.
var dropKeys = map[string]bool{"location": true, "arg_location": true, "stmt_location": true, "stmt_len": true, "lineno": true}

// normalizeTree removes the positions from a node and canonicalizes what the formatter may write
// in another way. stmtText is the text of the whole statement (needed for function bodies).
func (z treeNorm) tree(n any, stmtText string) any {
	switch v := n.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			if dropKeys[k] || strings.HasSuffix(k, "_location") { // (name_location, conninfo_location, …)
				continue
			}
			out[k] = z.tree(x, stmtText)
		}
		z.canonicalize(out)
		if fn, ok := out["CreateFunctionStmt"].(map[string]any); ok {
			z.function(fn, "options", stmtText)
		}
		if do, ok := out["DoStmt"].(map[string]any); ok {
			z.function(do, "args", stmtText)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = z.tree(x, stmtText)
		}
		return out
	}
	return n
}

// canonicalize brings spellings the parser keeps apart but the formatter may change to one form.
func (z treeNorm) canonicalize(m map[string]any) {
	if z.removePublic {
		z.dropPublic(m)
	}
	if z.notIn {
		z.canonicalNotIn(m)
	}
	if z.typeForm {
		// int / integer, timestamptz / timestamp with time zone, ...: the long spelling is
		// pg_catalog.<name>, the short one <name>
		if names, ok := m["names"].([]any); ok && len(names) >= 2 {
			if _, isType := m["typemod"]; isType && stringOf(names[0]) == "pg_catalog" {
				m["names"] = names[1:]
			}
		}
	}
	if z.orderAsc {
		// ORDER BY x and ORDER BY x ASC (also in an index): the direction written out is the formatter's choice
		for _, node := range []string{"SortBy", "IndexElem"} {
			if n, ok := m[node].(map[string]any); ok {
				for _, key := range []string{"sortby_dir", "ordering"} {
					if d, _ := n[key].(string); d == "SORTBY_ASC" {
						n[key] = "SORTBY_DEFAULT"
					}
				}
			}
		}
	}
}

// normalizeFunction replaces the body of a CREATE FUNCTION / DO (the text of its AS option) by the
// normalized tree of the code in it.
func (z treeNorm) function(fn map[string]any, optsKey, stmtText string) {
	opts, _ := fn[optsKey].([]any)
	lang := ""
	if _, isDo := fn["args"]; isDo {
		lang = "plpgsql" // DO without LANGUAGE
	}
	for _, o := range opts {
		d, _ := o.(map[string]any)["DefElem"].(map[string]any)
		if d["defname"] == "language" {
			lang = strings.ToLower(stringOf(d["arg"]))
		}
	}
	for _, o := range opts {
		d, _ := o.(map[string]any)["DefElem"].(map[string]any)
		if d["defname"] != "as" {
			continue
		}
		body := stringOf(d["arg"])
		if body == "" {
			continue
		}
		d["arg"] = map[string]any{"body": z.body(lang, body, optsKey == "args", stmtText)}
	}
}

// stringOf digs the (first) string constant out of a String / List node.
func stringOf(n any) string {
	switch v := n.(type) {
	case map[string]any:
		if s, ok := v["String"].(map[string]any); ok {
			t, _ := s["sval"].(string)
			return t
		}
		if l, ok := v["List"].(map[string]any); ok {
			items, _ := l["items"].([]any)
			if len(items) > 0 {
				return stringOf(items[0])
			}
		}
	}
	return ""
}

// normalizeBody reduces the code of a function body to a comparable value.
func (z treeNorm) body(lang, body string, isDo bool, stmtText string) any {
	switch lang {
	case "sql":
		if trees, err := z.trees(body); err == nil {
			return bodyForm{tree: trees, consts: constantsForm(body)}
		}
		return bodyForm{consts: constantsForm(body)}
	case "plpgsql", "":
		consts := constantsForm(body)
		wrapped := stmtText // (a CREATE FUNCTION: its own text, so that parameters and result type are right)
		if isDo {
			wrapped = "CREATE FUNCTION pg_temp.f() RETURNS void LANGUAGE plpgsql AS $pgpbody$" + body + "$pgpbody$"
		}
		js, err := pg_query.ParsePlPgSqlToJSON(wrapped)
		if err != nil {
			// (the PL/pgSQL parser needs a catalog for some code: fields of a variable of a table
			// type, ...)
			return bodyForm{consts: consts}
		}
		var tree any
		if json.Unmarshal([]byte(js), &tree) != nil {
			return bodyForm{consts: consts}
		}
		return bodyForm{tree: z.pl(tree), consts: consts}
	}
	return body // (a language the formatter does not touch: the text itself)
}

// constantsForm lists the constants (strings, numbers) of sql as written.
func constantsForm(sql string) []string {
	res, err := pg_query.Scan(sql)
	if err != nil {
		return []string{strings.Join(strings.Fields(sql), " ")}
	}
	var out []string
	for _, t := range res.Tokens {
		switch t.Token {
		case pg_query.Token_SCONST, pg_query.Token_USCONST, pg_query.Token_BCONST, pg_query.Token_XCONST,
			pg_query.Token_ICONST, pg_query.Token_FCONST:
			text := sql[t.Start:t.End]
			if strings.HasPrefix(text, "$") {
				// a dollar-quoted text in code is mostly code (a function body), which is formatted:
				// only the constants in it are compared
				if i := strings.IndexByte(text[1:], '$'); i >= 0 && len(text) >= 2*(i+2) {
					text = "$$" + strings.Join(constantsForm(text[i+2:len(text)-(i+2)]), "\x00")
				}
			}
			out = append(out, text)
		}
	}
	return out
}

// normalizePL drops the positions of a PL/pgSQL tree and reduces each query to its own tree.
func (z treeNorm) pl(n any) any {
	switch v := n.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			if dropKeys[k] || strings.HasSuffix(k, "_location") { // (name_location, conninfo_location, …)
				continue
			}
			out[k] = z.pl(x)
		}
		if t, ok := out["PLpgSQL_type"].(map[string]any); ok {
			if name, _ := t["typname"].(string); name != "" {
				t["typname"] = z.typname(name)
			}
		}
		if e, ok := out["PLpgSQL_expr"].(map[string]any); ok {
			q, _ := e["query"].(string)
			mode, _ := e["parseMode"].(float64)
			e["query"] = z.query(q, int(mode))
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = z.pl(x)
		}
		return out
	}
	return n
}

// normalizeTypname reads the type of a PL/pgSQL variable, which the PL/pgSQL parser gives as text
// as it was written ("int ", pg_catalog."integer"), through the SQL parser.
func (z treeNorm) typname(name string) any {
	t := strings.TrimSpace(name)
	if rest, ok := strings.CutPrefix(t, "pg_catalog."); ok {
		t = strings.Trim(rest, `"`)
	}
	if trees, err := z.trees("SELECT NULL::" + t); err == nil {
		return trees
	}
	return tokenForm(name)
}

// normalizeQuery reduces one query of a PL/pgSQL body (parseMode as in the PL/pgSQL parser: 0 a
// statement, 2 an expression, 3..5 an assignment) to the tree of its SQL.
func (z treeNorm) query(q string, mode int) any {
	switch mode {
	case 0:
		if trees, err := z.trees(q); err == nil {
			return trees
		}
	case 2:
		if trees, err := z.trees("SELECT " + q); err == nil {
			return trees
		}
	case 3, 4, 5:
		// target := expression (the formatter may write = for :=)
		if lhs, rhs, ok := splitAssignment(q); ok {
			if trees, err := z.trees("SELECT " + rhs); err == nil {
				return []any{tokenForm(lhs), trees}
			}
		}
	}
	return constantsForm(q)
}

// splitAssignment splits "target := expr" (or "target = expr") at the first top-level := or =.
func splitAssignment(q string) (lhs, rhs string, ok bool) {
	res, err := pg_query.Scan(q)
	if err != nil {
		return "", "", false
	}
	depth := 0
	for _, t := range res.Tokens {
		s := q[t.Start:t.End]
		switch s {
		case "(", "[":
			depth++
		case ")", "]":
			depth--
		case ":=", "=":
			if depth == 0 {
				return q[:t.Start], q[t.End:], true
			}
		}
	}
	return "", "", false
}

// tokenForm is the text as a list of tokens, without the case of keywords and names that are not
// quoted: the last resort for code that does not parse on its own.
func tokenForm(text string) string {
	res, err := pg_query.Scan(text)
	if err != nil {
		return strings.Join(strings.Fields(text), " ")
	}
	toks := res.Tokens
	for len(toks) > 0 && text[toks[len(toks)-1].Start:toks[len(toks)-1].End] == ";" {
		toks = toks[:len(toks)-1]
	}
	var b strings.Builder
	for _, t := range toks {
		s := text[t.Start:t.End]
		if !strings.ContainsAny(s, "'\"") && !strings.HasPrefix(s, "$") {
			s = strings.ToLower(s)
		}
		switch s {
		case "!=":
			s = "<>"
		case ":=", "default":
			s = "=" // (plpgsql_assignment writes := or =)
		}
		b.WriteString(s)
		b.WriteByte(' ')
	}
	return b.String()
}

// firstDifference describes where two normalized values differ.
func firstDifference(a, b any, path string) string {
	switch x := a.(type) {
	case bodyForm:
		y, ok := b.(bodyForm)
		if !ok {
			return path + ": the kind of node changed"
		}
		if !reflect.DeepEqual(x.consts, y.consts) {
			return path + ": the constants of the body changed: " + differ(strings.Join(x.consts, " "), strings.Join(y.consts, " "))
		}
		return firstDifference(x.tree, y.tree, path+"/body")
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return path + ": the kind of node changed"
		}
		for k := range x {
			if _, ok := y[k]; !ok {
				return path + "/" + k + " is missing in the result"
			}
		}
		for k := range y {
			if _, ok := x[k]; !ok {
				return path + "/" + k + " is new in the result"
			}
		}
		for k, v := range x {
			if !equal(v, y[k]) {
				return firstDifference(v, y[k], path+"/"+k)
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return path + ": the number of items changed"
		}
		for i := range x {
			if !equal(x[i], y[i]) {
				return firstDifference(x[i], y[i], fmt.Sprintf("%s[%d]", path, i))
			}
		}
	}
	if x, ok := a.(string); ok {
		if y, ok := b.(string); ok {
			return path + ": " + differ(x, y)
		}
	}
	return fmt.Sprintf("%s: %v → %v", path, short(a), short(b))
}

// differ shows where two long texts start to differ, with a little text around the first difference.
func differ(a, b string) string {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	from := n - 30
	if from < 0 {
		from = 0
	}
	cut := func(t string) string {
		to := n + 50
		if to > len(t) {
			to = len(t)
		}
		if from > len(t) {
			return ""
		}
		return strings.ReplaceAll(t[from:to], "\n", "⏎")
	}
	return fmt.Sprintf("…%s… → …%s…", cut(a), cut(b))
}

func short(v any) string {
	s := fmt.Sprint(v)
	if len(s) > 80 {
		s = s[:80] + "…"
	}
	return s
}

// publicLists are the fields that hold a qualified name as a list of String nodes.
var publicLists = map[string]int{"names": 2, "funcname": 2, "objname": 2, "defnames": 2, "opername": 2, "fields": 3}

// dropPublic removes the schema "public" from the names in m (schema_qualification: remove_public).
func (z treeNorm) dropPublic(m map[string]any) {
	if m["schemaname"] == "public" {
		delete(m, "schemaname")
	}
	for key, min := range publicLists {
		if l, ok := m[key].([]any); ok && len(l) >= min && stringOf(l[0]) == "public" {
			m[key] = l[1:]
		}
	}
}

// canonicalNotIn brings the spellings of NOT IN (not_in option) to one form:
// a NOT IN (x, y), a <> ALL (ARRAY[x, y]), a NOT IN (SELECT …), a <> ALL (SELECT …).
func (z treeNorm) canonicalNotIn(m map[string]any) {
	if e, ok := m["A_Expr"].(map[string]any); ok && stringOf(listFirst(e["name"])) == "<>" {
		kind, _ := e["kind"].(string)
		rexpr, _ := e["rexpr"].(map[string]any)
		var items any
		switch {
		case kind == "AEXPR_IN":
			if l, ok := rexpr["List"].(map[string]any); ok {
				items = l["items"]
			}
		case kind == "AEXPR_OP_ALL":
			if l, ok := rexpr["A_ArrayExpr"].(map[string]any); ok {
				items = l["elements"]
			}
		}
		if items != nil {
			delete(m, "A_Expr")
			m["NotIn"] = map[string]any{"lexpr": e["lexpr"], "items": items}
		}
		return
	}
	if b, ok := m["BoolExpr"].(map[string]any); ok && b["boolop"] == "NOT_EXPR" {
		if args, _ := b["args"].([]any); len(args) == 1 {
			if sl, ok := args[0].(map[string]any)["SubLink"].(map[string]any); ok && sl["subLinkType"] == "ANY_SUBLINK" && sl["operName"] == nil {
				delete(m, "BoolExpr")
				m["NotInSub"] = map[string]any{"testexpr": sl["testexpr"], "subselect": sl["subselect"]}
			}
		}
		return
	}
	if sl, ok := m["SubLink"].(map[string]any); ok && sl["subLinkType"] == "ALL_SUBLINK" && stringOf(listFirst(sl["operName"])) == "<>" {
		delete(m, "SubLink")
		m["NotInSub"] = map[string]any{"testexpr": sl["testexpr"], "subselect": sl["subselect"]}
	}
}

func listFirst(n any) any {
	if l, ok := n.([]any); ok && len(l) > 0 {
		return l[0]
	}
	return nil
}
