package formatter

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	pg_query "github.com/pganalyze/pg_query_go/v6"
	"github.com/pganalyze/pg_query_go/v6/parser"

	"github.com/heptau/pg_procrustes/config"
)

// SyntaxError describes one statement PostgreSQL could not parse.
type SyntaxError struct {
	Offset  int    // byte offset of the error (in the input with CRLF read as LF)
	Line    int    // 1-based line of the error
	Col     int    // 1-based column (in characters) of the error
	Message string // parser message, e.g. `syntax error at or near "from"`
	// Warning marks a statement that was left as written because formatting it would have changed
	// its parse tree (output_check: skip): no error of the input, the rest was formatted.
	Warning bool
}

func (e SyntaxError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Col, e.Message)
}

// SyntaxErrors is returned by Format when syntax_errors is "fail" and the input
// contains statements that do not parse. It lists every offending statement.
type SyntaxErrors []SyntaxError

func (e SyntaxErrors) Error() string {
	switch len(e) {
	case 0:
		return "syntax error"
	case 1:
		return e[0].Error()
	}
	return fmt.Sprintf("%s (and %d more syntax errors)", e[0].Error(), len(e)-1)
}

// Format normalizes sql according to cfg. How input that is not valid PostgreSQL is
// treated depends on cfg.SyntaxErrors: fail (default) returns a SyntaxErrors error,
// skip formats the valid statements and leaves the others untouched, ignore applies
// the token-level rules to everything. Use FormatWithDiagnostics to also get the
// statements that were skipped.
func Format(sql string, cfg *config.Config) (string, error) {
	out, diags, err := FormatWithDiagnostics(sql, cfg)
	if err != nil {
		return "", err
	}
	if syntaxMode(cfg) == config.SyntaxErrorFail {
		var errs SyntaxErrors
		for _, d := range diags {
			if !d.Warning {
				errs = append(errs, d)
			}
		}
		if len(errs) > 0 {
			return "", errs
		}
	}
	return out, nil
}

func syntaxMode(cfg *config.Config) config.SyntaxErrorMode {
	if cfg.SyntaxErrors == "" {
		return config.SyntaxErrorFail
	}
	return cfg.SyntaxErrors
}

// FormatWithDiagnostics is Format that also reports the statements which do not
// parse. With syntax_errors: fail the output is empty whenever diagnostics exist;
// with skip the output contains those statements verbatim; with ignore nothing is
// checked. A non-nil error means the input could not even be tokenised.
func FormatWithDiagnostics(sql string, cfg *config.Config) (string, []SyntaxError, error) {
	// A UTF-8 byte order mark (files saved by Windows editors) is no SQL: it stays at the
	// start of the output and the rest is formatted without it.
	if body, ok := strings.CutPrefix(sql, utf8BOM); ok {
		out, diags, err := formatWithDiagnostics(body, cfg)
		shiftForBOM(diags, err)
		if err != nil || (out == "" && body != "") {
			return out, diags, err
		}
		return utf8BOM + out, diags, nil
	}
	return formatWithDiagnostics(sql, cfg)
}

const utf8BOM = "\uFEFF"

// shiftForBOM adds the bytes of the byte order mark that was cut off to the offsets of the
// errors (also of those in a SyntaxErrors error). Line and column stay: the mark has no width.
func shiftForBOM(diags []SyntaxError, err error) {
	for k := range diags {
		diags[k].Offset += len(utf8BOM)
	}
	var fatal SyntaxErrors
	if errors.As(err, &fatal) {
		for k := range fatal {
			fatal[k].Offset += len(utf8BOM)
		}
	}
}

func formatWithDiagnostics(sql string, cfg *config.Config) (string, []SyntaxError, error) {
	if trimSQLSpace(sql) == "" {
		return sql, nil, nil
	}
	// The formatter works on LF only; the requested line ending is applied at the end.
	eol := detectEOL(sql)
	in := normalizeEOL(sql)
	if cfg.LineEndings == config.LineEndingLF || cfg.LineEndings == config.LineEndingCRLF {
		// these convert the line breaks inside string constants as well: the layout has to see the
		// strings as they come out (a lone \r that becomes \n makes a string a multi-line one, which the
		// next run would lay out differently)
		in = eolToLF(sql)
	}
	masked, regions := maskVerbatimRegions(in)
	out, diags, err := formatMasked(masked, regions, cfg)
	if brokenByRegions(cfg, in, out, diags, err, regions) {
		if wider, widerRegions, ok := widenRegions(in, regions); ok {
			out, diags, err = formatMasked(wider, widerRegions, cfg)
		}
	}
	if err != nil || (out == "" && len(diags) > 0) {
		return out, diags, err
	}
	return applyEOL(out, cfg.LineEndings, eol), diags, nil
}

// formatMasked formats a text whose off/on regions are placeholders, and puts them back.
func formatMasked(masked string, regions []verbatimRegion, cfg *config.Config) (string, []SyntaxError, error) {
	masked, vars := maskPsqlVars(masked)
	out, diags, err := formatDiagnostics(masked, cfg)
	unmaskPsqlDiagnostics(diags, err, vars)
	if err != nil || out == "" {
		// The positions of a fatal error are positions in the masked text as well.
		var fatal SyntaxErrors
		if errors.As(err, &fatal) {
			shiftDiagnostics(fatal, regions)
		}
		return out, shiftDiagnostics(diags, regions), err
	}
	if out, err = restorePsqlVars(out, vars); err != nil {
		return "", nil, err
	}
	if len(regions) > 0 {
		if out, err = restoreVerbatimRegions(out, regions); err != nil {
			return "", nil, err
		}
		diags = shiftDiagnostics(diags, regions)
	}
	return out, diags, nil
}

// formatOnce is one pass of FormatWithDiagnostics for LF-only input and output.
func formatOnce(sql string, cfg *config.Config) (string, []SyntaxError, error) {
	mode := syntaxMode(cfg)
	if mode == config.SyntaxErrorIgnore {
		out, err := formatTolerant(sql, cfg)
		return out, nil, err
	}

	// Fast path: a script that parses as a whole is formatted as a whole.
	parsed, perr := pg_query.Parse(sql)
	if perr == nil {
		out, err := formatScript(sql, cfg, parsed, false)
		if err == nil {
			if err = checkOutput(cfg, sql, out); err != nil && cfg.OutputCheck == config.OutputCheckSkip {
				// the statement that changes is found by formatting them one by one
				return formatStatementwise(sql, cfg, err)
			}
		}
		return out, nil, err
	}

	chunks, err := splitStatements(sql)
	if err != nil {
		// Unterminated string/comment/dollar quote: statement boundaries are unknowable,
		// so even skip mode cannot isolate the damage.
		return "", nil, SyntaxErrors{syntaxErrorAt(sql, 0, perr)}
	}

	var diags []SyntaxError
	valid := make([]bool, len(chunks))
	for i, ch := range chunks {
		if ch.meta {
			valid[i] = true
			continue
		}
		res, err := pg_query.Parse(ch.text)
		if err != nil {
			diags = append(diags, syntaxErrorAt(ch.text, ch.start, err, sql))
			continue
		}
		chunks[i].parsed = res
		valid[i] = true
	}
	if len(diags) == 0 {
		// Only psql meta-commands made the whole script unparsable.
		out, warns, err := formatChunks(sql, chunks, valid, cfg)
		return out, warns, err
	}
	if mode == config.SyntaxErrorFail {
		return "", diags, nil
	}
	out, warns, err := formatChunks(sql, chunks, valid, cfg)
	return out, mergeDiagnostics(diags, warns), err
}

// chunk is one statement (with its leading whitespace/comments and its terminating
// semicolon) or one psql meta-command line of the input.
type chunk struct {
	start, end int // byte range in the input
	text       string
	meta       bool                  // psql backslash command: left verbatim, never an error
	parsed     *pg_query.ParseResult // set once the chunk is known to parse
}

// splitStatements splits sql into chunks at top-level semicolons. psql meta-commands
// (\set, \connect, …) at the start of a statement become their own verbatim chunks.
func splitStatements(sql string) ([]chunk, error) {
	res, err := pg_query.Scan(sql)
	if err != nil {
		return nil, err
	}
	toks := res.Tokens
	var chunks []chunk
	pos := 0
	depth := 0
	atomic := 0 // inside BEGIN ATOMIC … END: semicolons do not end the statement
	caseDepth := 0
	startOfStmt := true
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		text := sql[t.Start:t.End]
		lower := strings.ToLower(text)
		isComment := strings.HasPrefix(text, "--") || strings.HasPrefix(text, "/*")

		if startOfStmt && !isComment && text == "\\" && atLineStart(sql, int(t.Start)) {
			// psql meta-command: runs to the end of the line.
			end := strings.IndexByte(sql[t.Start:], '\n')
			if end < 0 {
				end = len(sql)
			} else {
				end += int(t.Start) + 1
			}
			// Statements before the command (comments) stay with the command chunk.
			chunks = append(chunks, chunk{start: pos, end: end, text: sql[pos:end], meta: true})
			pos = end
			for i+1 < len(toks) && int(toks[i+1].Start) < end {
				i++
			}
			continue
		}
		if text == "\\" && !startOfStmt {
			// psql meta-command after (part of) a statement: `select … \gset`, `\g`, `\gexec`,
			// `\watch`, … psql sends the query buffer, so the statement ends here (without a
			// semicolon); the command up to the end of the line is a verbatim chunk.
			stmtEnd := len(strings.TrimRight(sql[:t.Start], " \t\r\n"))
			if stmtEnd < pos {
				stmtEnd = pos
			}
			chunks = append(chunks, chunk{start: pos, end: stmtEnd, text: sql[pos:stmtEnd]})
			end := strings.IndexByte(sql[t.Start:], '\n')
			if end < 0 {
				end = len(sql)
			} else {
				end += int(t.Start) + 1
			}
			chunks = append(chunks, chunk{start: stmtEnd, end: end, text: sql[stmtEnd:end], meta: true})
			pos = end
			for i+1 < len(toks) && int(toks[i+1].Start) < end {
				i++
			}
			depth, atomic, caseDepth = 0, 0, 0
			startOfStmt = true
			continue
		}
		if !isComment {
			startOfStmt = false
		}
		switch {
		case text == "(" || text == "[":
			depth++
		case text == ")" || text == "]":
			if depth > 0 {
				depth--
			}
		case lower == "atomic" && i > 0 && strings.EqualFold(sql[toks[i-1].Start:toks[i-1].End], "begin"):
			atomic++
			caseDepth = 0
		case atomic > 0 && lower == "case":
			caseDepth++
		case atomic > 0 && lower == "end":
			if caseDepth > 0 {
				caseDepth--
			} else {
				atomic--
			}
		case text == ";" && depth == 0 && atomic == 0:
			end := int(t.End)
			chunks = append(chunks, chunk{start: pos, end: end, text: sql[pos:end]})
			pos = end
			startOfStmt = true
		}
	}
	if pos < len(sql) {
		chunks = append(chunks, chunk{start: pos, end: len(sql), text: sql[pos:]})
	}
	return chunks, nil
}

// startsOnFirstLine reports whether the first line of text holds more than blanks and comments.
func startsOnFirstLine(text string) bool {
	for i := 0; i < len(text); {
		switch {
		case text[i] == ' ' || text[i] == '\t' || text[i] == '\r':
			i++
		case strings.HasPrefix(text[i:], "/*"):
			end := blockCommentLen(text[i:]) // (nested comments included)
			if end < 0 || strings.Contains(text[i:i+end], "\n") {
				return false
			}
			i += end
		default:
			return text[i] != '\n' && !strings.HasPrefix(text[i:], "--")
		}
	}
	return false
}

// atLineStart reports whether only blanks precede offset on its line.
func atLineStart(sql string, offset int) bool {
	for i := offset - 1; i >= 0; i-- {
		switch sql[i] {
		case '\n':
			return true
		case ' ', '\t', '\r':
		default:
			return false
		}
	}
	return true
}

// syntaxErrorAt converts a parser error for text (which starts at byte base of the
// full input) into a SyntaxError with line and column in the full input. The optional
// full argument is the whole input; it defaults to text.
func syntaxErrorAt(text string, base int, err error, full ...string) SyntaxError {
	whole := text
	if len(full) > 0 {
		whole = full[0]
	}
	msg := err.Error()
	off := 0
	if pe, ok := err.(*parser.Error); ok {
		msg = pe.Message
		if pe.Cursorpos > 0 {
			// Cursorpos is a 1-based character index into text.
			n := 0
			for i := range text {
				if n == pe.Cursorpos-1 {
					off = i
					break
				}
				n++
				off = len(text)
			}
		}
	}
	abs := base + off
	if abs > len(whole) {
		abs = len(whole)
	}
	line := 1 + strings.Count(whole[:abs], "\n")
	col := 1 + utf8.RuneCountInString(whole[strings.LastIndexByte(whole[:abs], '\n')+1:abs])
	return SyntaxError{Offset: abs, Line: line, Col: col, Message: msg}
}

// formatChunks formats the valid chunks one by one, copies the others verbatim and
// applies the whole-text settings to the result.
func formatChunks(sql string, chunks []chunk, valid []bool, cfg *config.Config) (string, []SyntaxError, error) {
	per := *cfg
	per.BlankLines = config.BlankLinesPreserve
	per.Semicolons = config.SemicolonPreserve
	per.TrailingNewline = config.TrailingNewlinePreserve

	var b strings.Builder
	var warns []SyntaxError
	lastValid := true
	for i, ch := range chunks {
		lastValid = valid[i] && (lastValid || !blankOrComment(ch.text)) // (what follows the last statement is a chunk too)
		if !valid[i] || ch.meta {
			b.WriteString(ch.text)
			continue
		}
		out, err := formatChunk(sql, ch, &per)
		if err != nil {
			var changed *OutputChangedError
			if !errors.As(err, &changed) || cfg.OutputCheck != config.OutputCheckSkip {
				return "", nil, err
			}
			var warn SyntaxError
			out, warn = rescueChunk(sql, ch, &per, changed)
			warns = append(warns, warn)
		}
		b.WriteString(out)
	}
	// (a psql meta-command at the end takes no semicolon: it would become a part of the command)
	return finishWholeText(b.String(), cfg, lastValid && !endsInMetaCommand(chunks)), warns, nil
}

// rescueChunk is output_check: skip for a statement whose result has another tree: it gets the token
// rules without the layout or, when that is refused as well, stays as written.
func rescueChunk(sql string, ch chunk, cfg *config.Config, changed *OutputChangedError) (string, SyntaxError) {
	tokens := *cfg
	tokens.Layout = config.LayoutConfig{}
	out, err := formatChunk(sql, ch, &tokens)
	if err != nil {
		out = ch.text
	}
	return out, outputWarning(sql, ch, changed, out == ch.text)
}

// blankOrComment reports whether text holds no code.
func blankOrComment(text string) bool {
	res, err := pg_query.Scan(text)
	if err != nil {
		return false
	}
	for _, t := range res.Tokens {
		if !isCommentText(text[t.Start:t.End]) {
			return false
		}
	}
	return true
}

// endsInMetaCommand reports whether the last chunk with code is a psql meta-command.
func endsInMetaCommand(chunks []chunk) bool {
	for i := len(chunks) - 1; i >= 0; i-- {
		if chunks[i].meta {
			return true
		}
		if !blankOrComment(chunks[i].text) {
			return false
		}
	}
	return false
}

// formatStatementwise formats a script that parses as a whole statement by statement (the whole was
// refused by output_check: skip): the statements whose result would have another tree stay as
// written and are reported. whole is the error of the check of the whole, returned when the script
// cannot be split.
func formatStatementwise(sql string, cfg *config.Config, whole error) (string, []SyntaxError, error) {
	chunks, err := splitStatements(sql)
	if err != nil {
		return "", nil, whole
	}
	valid := make([]bool, len(chunks))
	for i, ch := range chunks {
		if ch.meta {
			valid[i] = true
			continue
		}
		res, err := pg_query.Parse(ch.text)
		if err != nil {
			return "", nil, whole
		}
		chunks[i].parsed = res
		valid[i] = true
	}
	return formatChunks(sql, chunks, valid, cfg)
}

// outputWarning is the warning for a statement whose lines (or all of it: asWritten) were left as
// written by output_check: skip.
func outputWarning(sql string, ch chunk, e *OutputChangedError, asWritten bool) SyntaxError {
	what := "left as written"
	if !asWritten {
		what = "line breaks left as written"
	}
	lead := len(ch.text) - len(strings.TrimLeft(ch.text, " \t\r\n"))
	abs := ch.start + lead
	if abs > len(sql) {
		abs = len(sql)
	}
	return SyntaxError{
		Offset:  abs,
		Line:    1 + strings.Count(sql[:abs], "\n"),
		Col:     1 + utf8.RuneCountInString(sql[strings.LastIndexByte(sql[:abs], '\n')+1:abs]),
		Message: what + ", formatting would change its meaning (" + e.Detail + "): a bug in pg_procrustes, please report it",
		Warning: true,
	}
}

// mergeDiagnostics joins syntax errors and warnings in the order of the text.
func mergeDiagnostics(a, b []SyntaxError) []SyntaxError {
	if len(b) == 0 {
		return a
	}
	out := append(append([]SyntaxError{}, a...), b...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Offset < out[j].Offset })
	return out
}

// formatChunk formats one chunk of sql that is known to parse. A chunk that starts in the
// middle of a line — a statement after another one ("a; b;"), or the trailing comment of the
// previous statement — begins with the blanks that separate the two. They are no indentation:
// the chunk is formatted with the indentation of its line instead (as when the script is
// formatted as a whole) and the separator is put back in front.
func formatChunk(sql string, ch chunk, cfg *config.Config) (string, error) {
	out := formatChunkText(sql, ch, cfg)
	if out == ch.text {
		return out, nil
	}
	if err := checkOutput(cfg, ch.text, out); err != nil {
		return "", err
	}
	return out, nil
}

func formatChunkText(sql string, ch chunk, cfg *config.Config) string {
	if cfg.Layout.Mode == config.LayoutFormat {
		out, err := formatScript(ch.text, cfg, ch.parsed, ch.start > 0 && sql[ch.start-1] != '\n')
		if err != nil {
			return ch.text
		}
		return out
	}
	if ch.start == 0 || sql[ch.start-1] == '\n' {
		out, err := formatParsed(ch.text, cfg, ch.parsed)
		if err != nil {
			return ch.text
		}
		return out
	}
	lead := len(ch.text) - len(strings.TrimLeft(ch.text, " \t"))
	indent := ""
	if startsOnFirstLine(ch.text[lead:]) {
		// The statement itself starts on this line. (After a trailing comment of the
		// previous statement it starts on a line of its own, with its own indentation.)
		lineStart := strings.LastIndexByte(sql[:ch.start], '\n') + 1
		line := sql[lineStart:ch.start]
		indent = line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	}
	text := indent + ch.text[lead:]
	parsed, err := pg_query.Parse(text)
	if err != nil {
		return ch.text
	}
	out, err := formatParsed(text, cfg, parsed)
	if err != nil {
		return ch.text
	}
	if strings.HasPrefix(out, indent) {
		out = out[len(indent):]
	} else {
		out = strings.TrimLeft(out, " \t")
	}
	sep := ch.text[:lead]
	if sep != "" && !strings.HasPrefix(out, "\n") {
		sep = processGap(sep, ";", "x", false, cfg)
	}
	return sep + out
}
