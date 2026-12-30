package formatter

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// psql variables (:name, :'name', :"name") are replaced by psql before PostgreSQL sees the
// statement, so a script that uses them is no SQL. When a script does not parse, each variable
// is swapped for a name, a string or a quoted name of the same number of characters and is put
// back afterwards, spelled as it was written.
//
// The stand-ins are a letter that has no case (a click letter, one per form of the variable,
// in place of the ":") followed by the name.
const (
	psqlPlain  = 'ǂ' // :name
	psqlString = 'ǁ' // :'name'
	psqlQuoted = 'ǀ' // :"name"
	psqlTest   = 'ǃ' // :{?name}
)

type psqlVar struct {
	key      string // stand-in without quotes, lower case
	original string // the variable as written
	off      int    // byte offset of the stand-in in the masked text
}

// maskPsqlVars returns sql with its psql variables replaced, or sql itself when it has none
// or when it parses as it is (then a ":name" is SQL, such as the bound of an array slice).
func maskPsqlVars(sql string) (string, []psqlVar) {
	if !strings.Contains(sql, ":") || strings.ContainsAny(sql, string([]rune{psqlPlain, psqlString, psqlQuoted, psqlTest})) {
		return sql, nil
	}
	masked, vars := replacePsqlVars(sql)
	if len(vars) == 0 {
		return sql, nil
	}
	if _, err := pg_query.Parse(sql); err == nil {
		return sql, nil
	}
	return masked, vars
}

var (
	dollarTagRE = regexp.MustCompile(`^\$(?:[A-Za-z_\x80-\x{10FFFF}][A-Za-z0-9_\x80-\x{10FFFF}]*)?\$`)
	psqlNameRE  = regexp.MustCompile(`^[A-Za-z_\x80-\x{10FFFF}][A-Za-z0-9_\x80-\x{10FFFF}]*`)
)

// replacePsqlVars reads sql far enough to leave strings, quoted names, comments, dollar-quoted
// texts and psql meta-command lines alone (psql replaces no variables in the first four).
func replacePsqlVars(sql string) (string, []psqlVar) {
	var (
		out  strings.Builder
		vars []psqlVar
		done int // sql[:done] is in out
	)
	// skipPast returns the position after the next occurrence of end at or after from.
	skipPast := func(from int, end string) int {
		if k := strings.Index(sql[from:], end); k >= 0 {
			return from + k + len(end)
		}
		return len(sql)
	}
	// skipQuoted returns the position after the closing quote of the text opened before from.
	skipQuoted := func(from int, quote byte, escapes bool) int {
		for i := from; i < len(sql); i++ {
			switch {
			case escapes && sql[i] == '\\':
				i++
			case sql[i] == quote:
				return i + 1 // (a doubled quote opens the next text at once)
			}
		}
		return len(sql)
	}
	for i := 0; i < len(sql); {
		switch c := sql[i]; {
		case c == '\'':
			escapes := i > 0 && (sql[i-1] == 'e' || sql[i-1] == 'E') && (i == 1 || !isNameByte(sql[i-2]))
			i = skipQuoted(i+1, '\'', escapes)
		case c == '"':
			i = skipQuoted(i+1, '"', false)
		case strings.HasPrefix(sql[i:], "--"), c == '\\':
			i = skipPast(i, "\n")
		case strings.HasPrefix(sql[i:], "/*"):
			if n := blockCommentLen(sql[i:]); n > 0 {
				i += n
			} else {
				i = len(sql)
			}
		case c == '$' && (i == 0 || !isNameByte(sql[i-1])) && dollarTagRE.MatchString(sql[i:]):
			tag := dollarTagRE.FindString(sql[i:])
			i = skipPast(i+len(tag), tag)
		case c == ':' && strings.HasPrefix(sql[i:], ":{?"):
			// psql's test whether a variable is set: it stands for TRUE or FALSE
			name := psqlNameRE.FindString(sql[i+3:])
			end := i + 3 + len(name)
			if name == "" || !strings.HasPrefix(sql[end:], "}") {
				i++
				continue
			}
			end++
			stand := string(psqlTest) + "__" + name + "_"
			out.WriteString(sql[done:i])
			vars = append(vars, psqlVar{key: strings.ToLower(stand), original: sql[i:end], off: out.Len()})
			out.WriteString(stand)
			i, done = end, end
		case c == ':' && startsPsqlVar(sql, i):
			kind, quote, from := rune(psqlPlain), "", i+1
			if from < len(sql) && (sql[from] == '\'' || sql[from] == '"') {
				quote = sql[from : from+1]
				kind = psqlString
				if quote == `"` {
					kind = psqlQuoted
				}
				from++
			}
			name := psqlNameRE.FindString(sql[from:])
			end := from + len(name)
			if name == "" || quote != "" && !strings.HasPrefix(sql[end:], quote) {
				i++
				continue
			}
			end += len(quote)
			out.WriteString(sql[done:i])
			vars = append(vars, psqlVar{key: strings.ToLower(string(kind) + name), original: sql[i:end], off: out.Len()})
			out.WriteString(quote + string(kind) + name + quote)
			i, done = end, end
		default:
			i++
		}
	}
	out.WriteString(sql[done:])
	return out.String(), vars
}

func isNameByte(c byte) bool {
	return c == '_' || c >= utf8.RuneSelf || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// startsPsqlVar reports whether the ":" at i can open a variable: not a part of "::" or ":=",
// and not glued to what stands before it (a[lo:hi], 'key':value). psql replaces the n of a[:n] too.
func startsPsqlVar(sql string, i int) bool {
	if i+1 < len(sql) && (sql[i+1] == ':' || sql[i+1] == '=') {
		return false
	}
	if i == 0 {
		return true
	}
	if strings.HasSuffix(sql[:i], "::") {
		return true // (x:::type, a cast to what the variable holds)
	}
	return strings.IndexByte(" \t\r\n([,=<>+-*/.|!~;@^&#%?", sql[i-1]) >= 0
}

var psqlStandInRE = regexp.MustCompile(`['"]?[ǂǁǀǃ][A-Za-z0-9_\x80-\x{10FFFF}]*['"]?`)

// unmarkPsqlFragments keeps aliases.as from putting AS in front of a variable that can stand for
// any piece of SQL (:name, :{?name}): "from t :limit" would send psql's "AS limit 10".
func unmarkPsqlFragments(tokens []rawToken, pos *astPositions) {
	for _, t := range tokens {
		if strings.HasPrefix(t.text, string(psqlPlain)) || strings.HasPrefix(t.text, string(psqlTest)) {
			delete(pos.aliases, t.start)
		}
	}
}

// restorePsqlVars puts the variables back into the formatted text. Variables that differ only
// in the case of their letters keep their order.
func restorePsqlVars(out string, vars []psqlVar) (string, error) {
	if len(vars) == 0 {
		return out, nil
	}
	queue := map[string][]string{}
	for _, v := range vars {
		queue[v.key] = append(queue[v.key], v.original)
	}
	lost := false
	out = psqlStandInRE.ReplaceAllStringFunc(out, func(m string) string {
		// A quote belongs to the stand-in of :'name' and :"name" only (quoted_identifiers may
		// have taken the quotes of the latter away).
		lead, core, trail := "", m, ""
		if core[0] == '\'' || core[0] == '"' {
			lead, core = core[:1], core[1:]
		}
		if last := core[len(core)-1]; last == '\'' || last == '"' {
			core, trail = core[:len(core)-1], core[len(core)-1:]
		}
		kind, _ := utf8.DecodeRuneInString(core)
		if kind == psqlString && lead == "'" {
			lead, trail = "", strings.TrimPrefix(trail, "'")
		}
		if kind == psqlQuoted && lead == `"` {
			lead, trail = "", strings.TrimPrefix(trail, `"`)
		}
		q := queue[strings.ToLower(core)]
		if len(q) == 0 {
			lost = true
			return m
		}
		queue[strings.ToLower(core)] = q[1:]
		return lead + q[0] + trail
	})
	for _, q := range queue {
		lost = lost || len(q) > 0
	}
	if lost {
		return "", fmt.Errorf("a psql variable was lost while formatting; please report this")
	}
	return out, nil
}

// unmaskPsqlDiagnostics maps error positions and messages back to the text with the variables.
// A stand-in has as many characters as its variable, so lines and columns are right already.
func unmaskPsqlDiagnostics(diags []SyntaxError, err error, vars []psqlVar) {
	if len(vars) == 0 {
		return
	}
	names := strings.NewReplacer(string(psqlPlain), ":", string(psqlString), ":", string(psqlQuoted), ":", string(psqlTest), ":")
	fix := func(list []SyntaxError) {
		for k := range list {
			off := list[k].Offset
			for _, v := range vars {
				if v.off < off {
					list[k].Offset-- // (the click letter is one byte longer than ":")
				}
			}
			list[k].Message = names.Replace(list[k].Message)
		}
	}
	fix(diags)
	var fatal SyntaxErrors
	if errors.As(err, &fatal) {
		fix(fatal)
	}
}
