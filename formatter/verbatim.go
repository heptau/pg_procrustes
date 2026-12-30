package formatter

import (
	"fmt"
	"regexp"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
)

// Regions between
//
//	-- pg_procrustes: off
//	-- pg_procrustes: on
//
// (or the same in /* … */), each directive alone on its line, are copied to the output as
// they are — directives included. Without a closing `on` the region runs to the end of the
// input. A stray `on` is an ordinary comment.
//
// The region is swapped for a one-line placeholder comment before formatting and put back
// afterwards, so the rest of the text is formatted as if the region were a comment: put
// the directives between statements (or between the statements of a function body).
//
// When a region starts or ends inside a statement and formatting the rest of that statement
// would break it (a comma moved across the hidden lines, a statement that no longer parses
// without them), the whole statement is left as written.
//
// The data of COPY … FROM stdin (the lines after the statement up to the `\.` line, or to
// the end of the input) is no SQL: it is treated as such a region too, so a dump made by
// pg_dump can be formatted.
//
// A line that only looks like a directive because it is a line of a multi-line string
// constant, quoted identifier or /* … */ comment is data and starts no region.

var directiveRE = regexp.MustCompile(`(?i)^[ \t]*(?:--|/\*)[ \t]*pg_procrustes:[ \t]*(off|on)[ \t]*(?:\*/)?[ \t]*$`)

const verbatimPrefix = "-- __pgp_verbatim_"

type verbatimRegion struct {
	text       string // the original lines, without the final line break
	maskedLine int    // 1-based line of the placeholder in the masked text
	maskedOff  int    // byte offset of the placeholder in the masked text
	lines      int    // number of lines the region had
	copyData   bool   // data of COPY … FROM stdin: must follow its statement directly
}

func verbatimPlaceholder(i int) string { return fmt.Sprintf("%s%d__", verbatimPrefix, i) }

// maskVerbatimRegions replaces every off…on region of sql (LF line endings) by a
// placeholder line. It returns sql unchanged when there is none.
func maskVerbatimRegions(sql string) (string, []verbatimRegion) {
	lower := strings.ToLower(sql)
	if !(strings.Contains(lower, "pg_procrustes:") || strings.Contains(lower, "stdin")) || strings.Contains(sql, verbatimPrefix) {
		return sql, nil
	}
	lines := strings.Split(sql, "\n")
	scan := scanLines(lines)
	var regions []verbatimRegion
	var out strings.Builder
	line, off := 1, 0
	for i := 0; i < len(lines); i++ {
		m := directiveRE.FindStringSubmatch(lines[i])
		if last, ok := scan.copyData[i]; ok {
			// COPY … FROM stdin: lines i..last.
			ph := verbatimPlaceholder(len(regions))
			regions = append(regions, verbatimRegion{
				text:       strings.Join(lines[i:last+1], "\n"),
				maskedLine: line,
				maskedOff:  out.Len(),
				lines:      last - i + 1,
				copyData:   true,
			})
			out.WriteString(ph)
			if last < len(lines)-1 {
				out.WriteByte('\n')
			}
			line++
			off += len(ph) + 1
			i = last
			continue
		}
		if m == nil || !strings.EqualFold(m[1], "off") || scan.open[i] {
			out.WriteString(lines[i])
			if i < len(lines)-1 {
				out.WriteByte('\n')
			}
			line++
			off += len(lines[i]) + 1
			continue
		}
		end := len(lines) - 1
		for j := i + 1; j < len(lines); j++ {
			if m2 := directiveRE.FindStringSubmatch(lines[j]); m2 != nil && strings.EqualFold(m2[1], "on") {
				end = j
				break
			}
		}
		ph := verbatimPlaceholder(len(regions))
		regions = append(regions, verbatimRegion{
			text:       strings.Join(lines[i:end+1], "\n"),
			maskedLine: line,
			maskedOff:  out.Len(),
			lines:      end - i + 1,
		})
		out.WriteString(ph)
		if end < len(lines)-1 {
			out.WriteByte('\n')
		}
		line++
		off += len(ph) + 1
		i = end
	}
	return out.String(), regions
}

// lineScan is what maskVerbatimRegions needs to know about the lines of a text.
type lineScan struct {
	// copyData maps the index of the first line of a COPY … FROM stdin region to the index of
	// its last one (the `\.` line, or the last line of the text).
	copyData map[int]int
	// open marks the lines that start inside a string constant, a quoted identifier or a
	// /* … */ comment. The inside of a dollar-quoted text does not count: it may be a function
	// body, whose directives are honoured.
	open []bool
}

var copyMetaRE = regexp.MustCompile(`(?i)^\\copy\b.*\bfrom\s+stdin\b`)

// scanLines walks the text once. It reads only as much SQL as it takes to find the ends of the
// statements, the way psql does: the data of a COPY is no SQL and must not be read as such.
func scanLines(lines []string) lineScan {
	res := lineScan{copyData: map[int]int{}, open: make([]bool, len(lines))}
	var (
		quote     byte // ' or " while inside one
		escapes   bool // the string is E'…'
		comment   int  // depth of /* */
		dollar    string
		depth     int
		first     string // first and previous word of the current statement
		prev      string
		fromStdin bool
		stmtLine  = -1
		copyLine  int // first line of the COPY that ended last
	)
	// data records the region that follows line i and returns the index of its last line.
	data := func(i, start int) int {
		if i+1 >= len(lines) {
			return i
		}
		last := len(lines) - 1
		if lines[last] == "" && last > i+1 {
			last-- // the text's final line break is no data
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimRight(lines[j], " \t") == `\.` {
				last = j
				break
			}
		}
		res.copyData[start] = last
		return last
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		res.open[i] = quote != 0 || comment > 0
		ended, trailing := false, false // a COPY ended on this line; code follows it there
		for p := 0; p < len(line); p++ {
			c := line[p]
			switch {
			case dollar != "":
				if strings.HasPrefix(line[p:], dollar) {
					p += len(dollar) - 1
					dollar = ""
				}
				continue
			case comment > 0:
				if strings.HasPrefix(line[p:], "*/") {
					comment--
					p++
				} else if strings.HasPrefix(line[p:], "/*") {
					comment++
					p++
				}
				continue
			case quote != 0:
				if escapes && c == '\\' {
					p++
				} else if c == quote {
					if p+1 < len(line) && line[p+1] == quote {
						p++
					} else {
						quote = 0
					}
				}
				continue
			case c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v':
				continue
			case strings.HasPrefix(line[p:], "--"):
				p = len(line)
				continue
			case strings.HasPrefix(line[p:], "/*"):
				comment++
				p++
				continue
			}
			// code
			if c == '\\' { // a psql command: the rest of the line belongs to it
				if stmtLine < 0 {
					if copyMetaRE.MatchString(line[p:]) {
						i = data(i, i+1)
					}
				} else {
					if first == "copy" && fromStdin {
						i = data(i, i+1)
					}
					first, prev, fromStdin, stmtLine = "", "", false, -1
				}
				break
			}
			if ended {
				trailing = true
			}
			if c == ';' && depth == 0 {
				if first == "copy" && fromStdin {
					ended = true
					copyLine = stmtLine
					if copyLine < 0 {
						copyLine = i
					}
				}
				first, prev, fromStdin, stmtLine = "", "", false, -1
				continue
			}
			if stmtLine < 0 {
				stmtLine = i
			}
			switch {
			case c == '(':
				depth++
			case c == ')':
				depth = max(depth-1, 0)
			case c == '\'' || c == '"':
				quote = c
				escapes = c == '\'' && p > 0 && (line[p-1] == 'e' || line[p-1] == 'E') && (p == 1 || !isWordByte(line[p-2]))
			case c == '$':
				if m := scanDollarRE.FindString(line[p:]); m != "" {
					dollar = m
					p += len(m) - 1
				}
			case isWordByte(c):
				end := p + 1
				for end < len(line) && (isWordByte(line[end]) || line[end] == '$') {
					end++
				}
				word := strings.ToLower(line[p:end])
				if first == "" {
					first = word
				}
				if depth == 0 && prev == "from" && word == "stdin" {
					fromStdin = true
				}
				prev = word
				p = end - 1
			}
		}
		if ended {
			start := i + 1
			if trailing {
				// more code follows on the line of the COPY: moving it to a line of its own would
				// make it data, so the statement stays as written too
				start = copyLine
			}
			i = data(i, start)
		}
	}
	return res
}

var scanDollarRE = regexp.MustCompile(`^\$([\pL_][\pL\pN_]*)?\$`)

func isWordByte(c byte) bool {
	return c == '_' || c >= 0x80 || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// restoreVerbatimRegions puts the regions back where their placeholder lines ended up.
func restoreVerbatimRegions(out string, regions []verbatimRegion) (string, error) {
	index := make(map[string]int, len(regions))
	for i := range regions {
		index[verbatimPlaceholder(i)] = i
	}
	restored := make([]bool, len(regions))
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if i, ok := index[strings.Trim(line, " \t")]; ok {
			if regions[i].copyData {
				// The data starts on the line after the statement: a blank line the layout put
				// in front of the placeholder would become a data row.
				for n := len(lines); n > 1 && strings.Trim(lines[n-1], " \t") == ""; n-- {
					lines = lines[:n-1]
				}
			}
			lines = append(lines, regions[i].text)
			restored[i] = true
			continue
		}
		// a placeholder that ended up behind other text on its line
		for p := strings.Index(line, verbatimPrefix); p >= 0; p = strings.Index(line, verbatimPrefix) {
			end := strings.Index(line[p+len(verbatimPrefix):], "__")
			if end < 0 {
				break
			}
			end += p + len(verbatimPrefix) + 2
			i, ok := index[line[p:end]]
			if !ok || restored[i] {
				break
			}
			line = line[:p] + regions[i].text + line[end:]
			restored[i] = true
		}
		lines = append(lines, line)
	}
	for i, ok := range restored {
		if !ok {
			return "", fmt.Errorf("pg_procrustes: off/on region %d was lost while formatting; please report this", i+1)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// shiftDiagnostics maps error positions in the masked text back to the original input.
func shiftDiagnostics(diags []SyntaxError, regions []verbatimRegion) []SyntaxError {
	for k := range diags {
		// The masked position decides which regions lie before the error; the shifts of the
		// earlier regions must not take part in the comparison.
		line, off := diags[k].Line, diags[k].Offset
		for i, r := range regions {
			if r.maskedLine < line {
				diags[k].Line += r.lines - 1
			}
			if r.maskedOff < off {
				diags[k].Offset += len(r.text) - len(verbatimPlaceholder(i))
			}
		}
	}
	return diags
}

// brokenByRegions reports whether formatting around the off/on regions went wrong for a
// script that is valid as a whole: it was refused, or the result means something else (the
// parser and the output check saw only the text outside the regions).
func brokenByRegions(cfg *config.Config, in, out string, diags []SyntaxError, err error, regions []verbatimRegion) bool {
	if len(regions) == 0 || syntaxMode(cfg) == config.SyntaxErrorIgnore {
		return false
	}
	for _, r := range regions {
		if r.copyData {
			return false // the data is no SQL: there is no whole script to compare with
		}
	}
	if _, perr := pg_query.Parse(in); perr != nil {
		return false
	}
	if err != nil {
		return true
	}
	for _, d := range diags {
		if !d.Warning {
			return true
		}
	}
	return treeDiff(cfg, in, out) != nil
}

// widenRegions masks in again with every region that cuts into a statement extended to the
// lines of the whole statement (and of a comment that starts on them). ok is false when no region cuts into one.
func widenRegions(in string, regions []verbatimRegion) (masked string, wider []verbatimRegion, ok bool) {
	chunks, err := splitStatements(in)
	if err != nil {
		return "", nil, false
	}
	type span struct{ first, last int } // 0-based line numbers
	lineOf := func(off int) int { return strings.Count(in[:off], "\n") }
	var stmts []span
	for _, ch := range chunks {
		res, err := pg_query.Scan(ch.text)
		if ch.meta || err != nil {
			continue
		}
		start, end := -1, 0
		for _, t := range res.Tokens {
			if text := ch.text[t.Start:t.End]; isCommentText(text) {
				if strings.Contains(text, "\n") { // (nor may a region end inside a comment)
					stmts = append(stmts, span{lineOf(ch.start + int(t.Start)), lineOf(ch.start + int(t.End) - 1)})
				}
				continue
			}
			if start < 0 {
				start = int(t.Start)
			}
			end = int(t.End)
		}
		if start >= 0 {
			stmts = append(stmts, span{lineOf(ch.start + start), lineOf(ch.start + end - 1)})
		}
	}
	var spans []span
	shift := 0
	for _, r := range regions {
		first := r.maskedLine - 1 + shift
		spans = append(spans, span{first, first + r.lines - 1})
		shift += r.lines - 1
	}
	for i := range spans {
		for grown := true; grown; {
			grown = false
			for _, s := range stmts {
				r := &spans[i]
				if r.first > s.last || r.last < s.first || (r.first <= s.first && r.last >= s.last) {
					continue
				}
				r.first, r.last = min(r.first, s.first), max(r.last, s.last)
				ok, grown = true, true
			}
		}
	}
	if !ok {
		return "", nil, false
	}
	merged := spans[:1]
	for _, s := range spans[1:] {
		if last := &merged[len(merged)-1]; s.first <= last.last {
			last.last = max(last.last, s.last)
		} else {
			merged = append(merged, s)
		}
	}

	lines := strings.Split(in, "\n")
	var out strings.Builder
	next := 0 // first line not written yet
	emit := func(to int) {
		for ; next < to; next++ {
			out.WriteString(lines[next])
			if next < len(lines)-1 {
				out.WriteByte('\n')
			}
		}
	}
	removed := 0
	for i, s := range merged {
		emit(s.first)
		wider = append(wider, verbatimRegion{
			text:       strings.Join(lines[s.first:s.last+1], "\n"),
			maskedLine: s.first - removed + 1,
			maskedOff:  out.Len(),
			lines:      s.last - s.first + 1,
		})
		out.WriteString(verbatimPlaceholder(i))
		if s.last < len(lines)-1 {
			out.WriteByte('\n')
		}
		removed += s.last - s.first
		next = s.last + 1
	}
	emit(len(lines))
	return out.String(), wider, true
}
