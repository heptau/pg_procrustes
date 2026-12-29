package formatter

import (
	"strings"
	"unicode"
	"unicode/utf8"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
)

// detectEOL returns "\r\n" when most line breaks of sql are CRLF, "\r" when most are a lone CR
// (classic Mac), else "\n". The line breaks inside string constants are data and not counted
// (they are kept as written, and counted they could tip the output the other way).
func detectEOL(sql string) string {
	if !strings.Contains(sql, "\r") {
		return "\n"
	}
	crlf, lf, cr := 0, 0, 0
	outsideStrings(sql, func(s string) string {
		n := strings.Count(s, "\r\n")
		crlf += n
		lf += strings.Count(s, "\n") - n
		cr += strings.Count(s, "\r") - n
		return s
	})
	switch {
	case crlf > lf && crlf >= cr:
		return "\r\n"
	case cr > lf && cr > crlf:
		return "\r"
	}
	return "\n"
}

// normalizeEOL converts every CRLF to LF; the formatter works on LF only. The line breaks
// inside multi-line string constants are data and stay as written (applyEOL converts them
// only for line_endings: lf / crlf).
// A lone CR ends a line for PostgreSQL too (and the -- comment before it): it becomes LF as well.
func normalizeEOL(sql string) string {
	if !strings.Contains(sql, "\r") {
		return sql
	}
	return outsideStrings(sql, func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	})
}

// outsideStrings applies f to the text between the multi-line string constants of text.
func outsideStrings(text string, f func(string) string) string {
	var b strings.Builder
	cur := 0
	for _, r := range multilineStringRanges(text, 0) {
		b.WriteString(f(text[cur:r[0]]))
		b.WriteString(text[r[0]:r[1]])
		cur = r[1]
	}
	b.WriteString(f(text[cur:]))
	return b.String()
}

// eolToLF turns every line break of s into LF: CRLF and a lone CR, inside string constants too.
func eolToLF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// applyEOL converts LF-only text to the requested line ending. detected is the style
// of the input, used by line_endings: preserve — which leaves the line breaks inside
// string constants as they were (`'a⏎b'` in a CRLF file, `'a\r\r⏎b'`): they are data.
func applyEOL(text string, mode config.LineEndingMode, detected string) string {
	// (lf / crlf convert every line break, a lone CR too: `\r\r\n` is two of them, and converting
	// the CRLF alone left another CRLF behind for the next run)
	switch mode {
	case config.LineEndingLF:
		return eolToLF(text)
	case config.LineEndingCRLF:
		return strings.ReplaceAll(eolToLF(text), "\n", "\r\n")
	}
	if detected == "\r\n" || detected == "\r" {
		return outsideStrings(text, func(s string) string { return strings.ReplaceAll(s, "\n", detected) })
	}
	return text
}

// spaceAfterLineCommentMarker turns "--note" into "-- note". Separator lines
// ("-----"), markers such as "--+" or "--!" and comments that already start with a
// blank are left alone.
func spaceAfterLineCommentMarker(text string) string {
	if !strings.HasPrefix(text, "--") || len(text) == 2 {
		return text
	}
	r, _ := utf8.DecodeRuneInString(text[2:])
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return "-- " + text[2:]
	}
	return text
}

// alignTrailingComments pads the code in front of trailing "--" comments so that the
// comments of consecutive lines start in the same column. A run needs at least two
// lines; runs whose code contains a tab are left alone (their width is ambiguous).
func alignTrailingComments(text string, tabIndent bool, tabWidth int) string {
	if !strings.Contains(text, "--") {
		return text
	}
	res, err := pg_query.Scan(text)
	if err != nil {
		return text
	}
	type trailing struct {
		line      int
		codeEnd   int // byte offset just after the code
		cmtStart  int
		width     int
		hasTab    bool
		lineStart int
	}
	var found []trailing
	lineStarts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	lineOf := func(off int) int {
		lo, hi := 0, len(lineStarts)-1
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if lineStarts[mid] <= off {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		return lo
	}
	for _, t := range res.Tokens {
		start := int(t.Start)
		if !strings.HasPrefix(text[start:t.End], "--") {
			continue
		}
		ln := lineOf(start)
		ls := lineStarts[ln]
		code := strings.TrimRight(text[ls:start], " \t")
		if trimSQLSpace(code) == "" {
			continue // comment on a line of its own
		}
		measured := code
		if tabWidth > 0 && !tabIndent {
			measured = strings.ReplaceAll(code, "\t", strings.Repeat(" ", tabWidth)) // (turned into blanks after the alignment)
		}
		found = append(found, trailing{
			line: ln, codeEnd: ls + len(code), cmtStart: start,
			width: utf8.RuneCountInString(measured), hasTab: tabIndent || tabWidth <= 0 && strings.Contains(code, "\t"), lineStart: ls,
		})
	}
	if len(found) < 2 {
		return text
	}
	var b strings.Builder
	cur := 0
	for i := 0; i < len(found); {
		j := i + 1
		for j < len(found) && found[j].line == found[j-1].line+1 {
			j++
		}
		run := found[i:j]
		i = j
		if len(run) < 2 {
			continue
		}
		target, tabs := 0, false
		for _, f := range run {
			if f.width > target {
				target = f.width
			}
			tabs = tabs || f.hasTab
		}
		if tabs {
			// The columns of lines indented with tabs cannot be told, so nothing is aligned; the
			// padding an earlier stage gave the comments (while the lines still had blanks) goes, or
			// the next run, which collapses it before aligning, would find a different text.
			for _, f := range run {
				b.WriteString(text[cur:f.codeEnd])
				b.WriteByte(' ')
				cur = f.cmtStart
			}
			continue
		}
		target++ // one space between the longest code and its comment
		for _, f := range run {
			b.WriteString(text[cur:f.codeEnd])
			b.WriteString(strings.Repeat(" ", target-f.width))
			cur = f.cmtStart
		}
	}
	b.WriteString(text[cur:])
	return b.String()
}

// separateStatements puts exactly n blank lines between statements: after the ';' of a
// statement (and a comment on the same line), the line breaks before whatever follows
// are replaced by n+1 line breaks. psql meta-commands and the text after the last
// statement are left as written.
func separateStatements(text string, n int) string {
	chunks, err := splitStatements(text)
	if err != nil || len(chunks) < 2 {
		return text
	}
	var b strings.Builder
	for i, ch := range chunks {
		s := ch.text
		if i > 0 && !chunks[i-1].meta && strings.HasSuffix(strings.TrimRight(chunks[i-1].text, " \t\r\n"), ";") {
			s = normalizeLead(s, n)
		}
		b.WriteString(s)
	}
	return b.String()
}

// breakSameLineStatements starts every statement that shares a line with the previous
// one on a line of its own. A comment on the same line as the previous ';' stays with
// that statement; blank lines and statements that already start a line are untouched.
func breakSameLineStatements(text, declUnit string) string {
	chunks, err := splitStatements(text)
	if err != nil || len(chunks) < 2 {
		return text
	}
	var b strings.Builder
	declIndent := "" // the indent of a DECLARE whose declarations were broken onto lines below it
	inDecl := false
	stmtIndent := "" // the indent of the line on which the statement before starts
	for i, ch := range chunks {
		s := ch.text
		if i > 0 && !chunks[i-1].meta && strings.HasSuffix(strings.TrimRight(chunks[i-1].text, " \t\r\n"), ";") {
			indent := currentLineIndent(b.String())
			if declUnit == "" {
				// (not that of its last line: a statement laid out on several lines ends on a deeper one)
				indent = stmtIndent
			}
			if inDecl && startsWithWord(s, "begin") {
				indent, inDecl = declIndent, false // BEGIN goes back to the level of DECLARE
			}
			s = breakLead(s, indent)
		}
		if declUnit != "" {
			// `DECLARE a int; b int;` of a PL/pgSQL body: the declarations go onto lines of their own one
			// level under DECLARE (broken one by one, they would stand at its level, the first beside it)
			if out, ind, ok := breakDeclareLine(s, declUnit); ok {
				s, declIndent, inDecl = out, ind, true
			}
		}
		if ind, ok := startingIndent(s, i == 0); ok {
			stmtIndent = ind
		}
		b.WriteString(s)
	}
	return b.String()
}

// breakAtomicStatements puts every statement of a BEGIN ATOMIC body, and the END of the body,
// on a line of its own: the body is one statement for the split at top-level semicolons.
func breakAtomicStatements(text, unit string) string {
	if !strings.Contains(strings.ToLower(text), "atomic") {
		return text
	}
	res, err := pg_query.Scan(text)
	if err != nil {
		return text
	}
	var code []*pg_query.ScanToken
	for _, t := range res.Tokens {
		if s := text[t.Start:t.End]; !strings.HasPrefix(s, "--") && !strings.HasPrefix(s, "/*") {
			code = append(code, t)
		}
	}
	word := func(k int) string {
		if k < 0 || k >= len(code) {
			return ""
		}
		return strings.ToLower(text[code[k].Start:code[k].End])
	}
	lineStart := func(off int) int { return strings.LastIndexByte(text[:off], '\n') + 1 }
	var b strings.Builder
	done := 0
	// breakBefore moves code[k] to a new line with indent, unless it starts its line already.
	breakBefore := func(k int, indent string) {
		if k >= len(code) {
			return
		}
		at := int(code[k].Start)
		if strings.TrimLeft(text[lineStart(at):at], " \t") == "" {
			return
		}
		b.WriteString(strings.TrimRight(text[done:at], " \t"))
		b.WriteByte('\n')
		b.WriteString(indent)
		done = at
	}
	inBody, cases, depth := false, 0, 0
	base := ""
	for k := range code {
		switch w := word(k); {
		case !inBody:
			if w == "atomic" && word(k-1) == "begin" {
				inBody, cases, depth = true, 0, 0
				line := text[lineStart(int(code[k-1].Start)):]
				base = line[:len(line)-len(strings.TrimLeft(line, " \t"))]
				if word(k+1) != "end" {
					breakBefore(k+1, base+unit)
				}
			}
		case w == "(":
			depth++
		case w == ")":
			depth--
		case w == "case":
			cases++
		case w == "end" && cases > 0:
			cases--
		case w == "end" && word(k-1) != "." && word(k-1) != "as":
			breakBefore(k, base)
			inBody = false
		case w == ";" && depth == 0:
			// (the END of the body is moved when it is reached, an empty statement stays where it is)
			if word(k+1) != "end" && word(k+1) != ";" {
				breakBefore(k+1, base+unit)
			}
		}
	}
	b.WriteString(text[done:])
	return b.String()
}

// startingIndent returns the indent of the first line of s with code, if that line starts in s
// (atStart: s is the start of the text).
func startingIndent(s string, atStart bool) (string, bool) {
	for i, line := range strings.Split(s, "\n") {
		t := strings.TrimLeft(line, " \t")
		if trimSQLSpace(t) == "" || strings.HasPrefix(t, "--") {
			continue
		}
		return line[:len(line)-len(t)], i > 0 || atStart
	}
	return "", false
}

// breakDeclareLine finds the line of s that starts with DECLARE and has a declaration after it
// (`  declare n int;`) and puts the declaration on the next line, one unit deeper. It returns the
// new text and the indent of DECLARE.
func breakDeclareLine(s, unit string) (string, string, bool) {
	start := 0
	for {
		nl := strings.IndexByte(s[start:], '\n')
		lineEnd := len(s)
		if nl >= 0 {
			lineEnd = start + nl
		}
		line := s[start:lineEnd]
		ind := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		rest := line[len(ind):]
		if startsWithWord(rest, "declare") {
			after := strings.TrimLeft(rest[len("declare"):], " \t")
			if after == "" || strings.HasPrefix(after, "--") || strings.HasPrefix(after, "/*") || startsWithWord(after, "begin") {
				return s, "", false
			}
			return s[:start] + ind + rest[:len("declare")] + "\n" + ind + unit + after + s[lineEnd:], ind, true
		}
		if trimSQLSpace(line) != "" || nl < 0 {
			return s, "", false // (only the first line with code: the chunk's statement)
		}
		start = lineEnd + 1
	}
}

// startsWithWord reports whether s (after blanks and line breaks) starts with the word w, any case.
func startsWithWord(s, w string) bool {
	t := strings.TrimLeft(s, " \t\r\n")
	if len(t) < len(w) || !strings.EqualFold(t[:len(w)], w) {
		return false
	}
	if len(t) == len(w) {
		return true
	}
	c := t[len(w)]
	return !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80)
}

// currentLineIndent is the leading whitespace of the last line of text (the line the next
// statement would be broken off from): a statement broken inside a PL/pgSQL body keeps it.
func currentLineIndent(text string) string {
	line := text[strings.LastIndexByte(text, '\n')+1:]
	n := 0
	for n < len(line) && (line[n] == ' ' || line[n] == '\t') {
		n++
	}
	return line[:n]
}

func breakLead(s, indent string) string {
	if trimSQLSpace(s) == "" {
		return s
	}
	p := 0
	for p < len(s) && (s[p] == ' ' || s[p] == '\t') {
		p++
	}
	keep := ""
	if strings.HasPrefix(s[p:], "--") {
		return s // the comment ends the line, whatever follows is on the next one
	} else if strings.HasPrefix(s[p:], "/*") {
		end := blockCommentLen(s[p:])
		if end >= 0 && !strings.Contains(s[p:p+end], "\n") {
			keep = s[:p+end]
			s = s[p+end:]
		}
	}
	q := 0
	for q < len(s) && (s[q] == ' ' || s[q] == '\t') {
		q++
	}
	if q < len(s) && s[q] != '\n' && s[q] != '\r' {
		return keep + "\n" + indent + s[q:]
	}
	return keep + s
}

// blockCommentLen is the length of the /* … */ comment s starts with, nested comments included
// (`/* a /* b */ c */`: PostgreSQL nests them), or -1 when it does not end.
func blockCommentLen(s string) int {
	depth := 0
	for i := 0; i+1 < len(s); i++ {
		switch {
		case s[i] == '/' && s[i+1] == '*':
			depth++
			i++
		case s[i] == '*' && s[i+1] == '/':
			depth--
			i++
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// normalizeLead rewrites the whitespace at the start of a statement chunk (after the
// previous statement's ';') so that exactly n blank lines precede the statement.
func normalizeLead(s string, n int) string {
	if trimSQLSpace(s) == "" {
		return s // nothing follows: trailing whitespace is trailing_newline's business
	}
	p := 0
	for p < len(s) && (s[p] == ' ' || s[p] == '\t') {
		p++
	}
	keep := ""
	// A comment on the same line as the previous ';' stays attached to it.
	if strings.HasPrefix(s[p:], "--") {
		end := strings.IndexByte(s[p:], '\n')
		if end < 0 {
			return s
		}
		keep = s[:p+end]
		s = s[p+end:]
	} else if strings.HasPrefix(s[p:], "/*") {
		end := blockCommentLen(s[p:])
		if end >= 0 && !strings.Contains(s[p:p+end], "\n") {
			keep = s[:p+end]
			s = s[p+end:]
		}
	}
	q := 0
	for q < len(s) && (s[q] == ' ' || s[q] == '\t' || s[q] == '\n') {
		q++
	}
	if q == len(s) {
		return keep + s
	}
	indent := s[strings.LastIndexByte(s[:q], '\n')+1 : q]
	if !strings.Contains(s[:q], "\n") {
		indent = "" // statements that shared a line start at column 0
	}
	return keep + strings.Repeat("\n", n+1) + indent + s[q:]
}

// collapseTrailingCommentGap leaves exactly one space between code and a trailing
// "--" comment (comments on a line of their own are untouched).
func collapseTrailingCommentGap(text string) string {
	if !strings.Contains(text, "--") {
		return text
	}
	res, err := pg_query.Scan(text)
	if err != nil {
		return text
	}
	var b strings.Builder
	cur := 0
	for _, t := range res.Tokens {
		start := int(t.Start)
		if !strings.HasPrefix(text[start:t.End], "--") {
			continue
		}
		ls := strings.LastIndexByte(text[:start], '\n') + 1
		code := strings.TrimRight(text[ls:start], " \t")
		if trimSQLSpace(code) == "" {
			continue // comment on a line of its own
		}
		codeEnd := ls + len(code)
		if start-codeEnd == 1 && text[codeEnd] == ' ' {
			continue
		}
		b.WriteString(text[cur:codeEnd])
		b.WriteByte(' ')
		cur = start
	}
	b.WriteString(text[cur:])
	return b.String()
}

// compactGaps re-applies the "compact" spacing rules to gaps that layout created when it
// re-joined lines ("a,\n b" → "a, b", "x\n=\ny" → "x = y"): comma_spacing / operator_spacing:
// compact must hold for the final text, not just for the token pass that ran before the
// layout. A comma at the end of a line is left alone; only blanks (never line breaks) go.
func compactGaps(text string, commas, operators bool) string {
	if !(commas && strings.Contains(text, ",")) && !operators {
		return text
	}
	res, err := pg_query.Scan(text)
	if err != nil {
		return text
	}
	var b strings.Builder
	cur := 0
	toks := res.Tokens
	for i := 0; i+1 < len(toks); i++ {
		t, next := toks[i], toks[i+1]
		tt, nt := text[t.Start:t.End], text[next.Start:next.End]
		drop := commas && tt == ","
		if operators && (isSymbolicOp(tt) || isSymbolicOp(nt)) && tt != "(" && nt != ")" && glueSafe(tt, nt) {
			drop = true
		}
		if !drop {
			continue
		}
		gapStart, gapEnd := int(t.End), int(next.Start)
		if gapEnd <= gapStart || !isOnlyHorizontalWS(text[gapStart:gapEnd]) || gapStart < cur {
			continue
		}
		b.WriteString(text[cur:gapStart])
		cur = gapEnd
	}
	b.WriteString(text[cur:])
	return b.String()
}

const operatorChars = "+-*/<>=~!@#%^&|`?"

// glueSafe reports whether the tokens prev and next can be written without a blank between
// them: unless one ends and the other starts with an operator character the answer is yes;
// otherwise the joined text must still be scanned as the same two tokens (`= ===` must not
// become the operator `====`, `a - -1` not the comment `--`, `= ~b` not the operator `=~`).
func glueSafe(prev, next string) bool {
	if prev == "" || next == "" ||
		!strings.ContainsRune(operatorChars, rune(prev[len(prev)-1])) ||
		!strings.ContainsRune(operatorChars, rune(next[0])) {
		return true
	}
	joined := prev + next
	res, err := pg_query.Scan(joined)
	if err != nil || len(res.Tokens) != 2 {
		return false
	}
	t := res.Tokens
	return joined[t[0].Start:t[0].End] == prev && joined[t[1].Start:t[1].End] == next
}

// gluesUnchanged reports whether prev and next written without a blank between them are still
// the same two tokens (x :: int → x::int; never a :: that would merge with its neighbour).
func gluesUnchanged(prev, next string) bool {
	if prev == "" || next == "" {
		return false
	}
	joined := prev + next
	res, err := pg_query.Scan(joined)
	if err != nil || len(res.Tokens) != 2 {
		return false
	}
	t := res.Tokens
	return joined[t[0].Start:t[0].End] == prev && joined[t[1].Start:t[1].End] == next
}
