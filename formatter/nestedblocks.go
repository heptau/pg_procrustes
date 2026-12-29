package formatter

import (
	"slices"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// plBlock is a BEGIN … END block inside a section of the outer block, by line numbers.
type plBlock struct {
	declare, begin, exception, end int // declare and exception are -1 when the block has none
	statements                     []plStatement
	direct                         bool // stands in the section itself, in no block, IF or LOOP
	label                          int  // line of the <<label>> in front of it, or -1
}

// plStatement is a declaration, statement or exception arm that stands directly in a block.
type plStatement struct {
	first, last int // lines
	level       int // units below the BEGIN of its block
}

// first is the line the block starts on, without its label.
func (b *plBlock) first() int {
	if b.declare >= 0 {
		return b.declare
	}
	return b.begin
}

// findPLBlocks returns the blocks of a section, outer ones first, with what stands in them.
func findPLBlocks(text string) []*plBlock {
	res, err := pg_query.Scan(text)
	if err != nil {
		return nil
	}
	var (
		words       []string
		first, last []int // the lines a word starts and ends on
		line, seen  int
	)
	for _, t := range res.Tokens {
		line += strings.Count(text[seen:t.Start], "\n")
		seen = int(t.Start)
		w := strings.ToLower(text[t.Start:t.End])
		if isCommentText(w) {
			continue
		}
		words = append(words, w)
		first = append(first, line)
		last = append(last, line+strings.Count(w, "\n"))
	}
	word := func(k int) string {
		if k < 0 || k >= len(words) {
			return ""
		}
		return words[k]
	}
	statementStart := func(k int) bool {
		switch word(k - 1) {
		case "", ";", "begin", "then", "else", "loop", ">>":
			return true
		}
		return false
	}
	type frame struct {
		block   *plBlock // nil for IF, LOOP and the CASE statement
		current int      // index of the statement that is still open, or -1
		arm     bool     // in front of the THEN of an exception arm
		after   bool     // the next word starts a statement
		inArm   int      // level of the statements of the exception arm
	}
	var (
		done           []*plBlock
		open           []*frame
		declarations   []plStatement
		declare        = -1
		parens, expres int // open parentheses and CASE expressions
	)
	top := func() *frame {
		if len(open) == 0 {
			return &frame{current: -1}
		}
		return open[len(open)-1]
	}
	for k := 0; k < len(words); k++ {
		w := words[k]
		ownLine := k == 0 || last[k-1] < first[k]
		f := top()
		// declarations of a block that has not begun yet
		if declare >= 0 && w != "begin" && (word(k-1) == "declare" || word(k-1) == ";") && ownLine {
			declarations = append(declarations, plStatement{first: first[k], last: first[k], level: 1})
		}
		if declare >= 0 && w != "begin" && len(declarations) > 0 {
			declarations[len(declarations)-1].last = last[k]
		}
		// a statement or exception arm standing directly in a block
		if f.block != nil && declare < 0 {
			starts := f.after || word(k-1) == ";" && parens == 0 && expres == 0
			f.after = false
			switch {
			case w == "exception" && word(k+1) == "when":
				f.current = -1
			case w == "end" && starts:
				f.current = -1
			case starts:
				f.current = -1
				if w == "when" && f.block.exception >= 0 {
					// (`EXCEPTION WHEN … THEN` on one line: the arm has no line of its own to be below)
					f.inArm = 1
					if ownLine {
						f.inArm = 2
					}
				}
				if ownLine {
					level := 1
					if f.block.exception >= 0 && w != "when" {
						level = f.inArm
					}
					f.current = len(f.block.statements)
					f.block.statements = append(f.block.statements, plStatement{first: first[k], last: first[k], level: level})
				}
				f.arm = f.block.exception >= 0 && w == "when"
			}
		}
		// every open block's current statement reaches this word
		if w != "end" || !(f.block != nil && f.current < 0) {
			for _, o := range open {
				if o.block != nil && o.current >= 0 {
					o.block.statements[o.current].last = last[k]
				}
			}
		}
		switch w {
		case "(", "[":
			parens++
		case ")", "]":
			parens--
		case "declare":
			if statementStart(k) && expres == 0 {
				declare = first[k]
				declarations = nil
			}
		case "begin":
			if (statementStart(k) || declare >= 0) && expres == 0 {
				b := &plBlock{declare: declare, begin: first[k], exception: -1, statements: declarations, direct: len(open) == 0, label: -1}
				start := k // of the block: its DECLARE or BEGIN
				for start > 0 && b.declare >= 0 && word(start) != "declare" {
					start--
				}
				if word(start-1) == ">>" && word(start-3) == "<<" {
					b.label = first[start-3]
				}
				open = append(open, &frame{block: b, current: -1, after: true})
				declare, declarations = -1, nil
			}
		case "exception":
			if f.block != nil && word(k+1) == "when" {
				f.block.exception = first[k]
				f.after = true
			}
		case "then":
			if f.block != nil && f.arm && expres == 0 && parens == 0 {
				f.arm, f.after = false, true
			}
		case "if":
			if statementStart(k) && expres == 0 && word(k-1) != "" {
				open = append(open, &frame{current: -1})
			}
		case "loop":
			open = append(open, &frame{current: -1})
		case "case":
			if statementStart(k) && expres == 0 {
				open = append(open, &frame{current: -1})
			} else {
				expres++
			}
		case "end":
			switch next := word(k + 1); {
			case next == "if" || next == "loop" || next == "case" && expres == 0:
				if f.block == nil && len(open) > 0 {
					open = open[:len(open)-1]
				}
				k++
			case expres > 0:
				expres--
			case f.block != nil && word(k-1) != "." && word(k-1) != "as":
				f.block.end = first[k]
				done = append(done, f.block)
				open = open[:len(open)-1]
			}
		}
	}
	if len(open) > 0 {
		return nil // unbalanced: leave the section alone
	}
	slices.SortStableFunc(done, func(a, b *plBlock) int { return a.first() - b.first() })
	return done
}

// indentNestedBlocks puts every declaration and statement of a block inside a section one unit
// below its BEGIN (the statements of an exception arm two), and DECLARE, BEGIN, EXCEPTION and END
// at the same level. The other lines of a statement move together with its first one, comment lines
// go with the code next to them.
// outer says that section is the body of the outer BEGIN, one unit in.
func indentNestedBlocks(section, unit string, outer bool) string {
	blocks := findPLBlocks(section)
	if len(blocks) == 0 {
		return section
	}
	lines := strings.Split(section, "\n")
	inside := linesInsideTokens(section, len(lines)) // (string constants, block comments: data)
	indentOf := func(l string) string { return l[:len(l)-len(strings.TrimLeft(l, " \t"))] }
	set := func(i int, indent string) { lines[i] = indent + strings.TrimLeft(lines[i], " \t") }

	// shift puts line first at target and moves the lines up to last along with it.
	shift := func(first, last int, target string) {
		old := indentOf(lines[first])
		for i := first; i <= last && i < len(lines); i++ {
			if inside[i] || trimSQLSpace(lines[i]) == "" {
				continue
			}
			if rest, ok := strings.CutPrefix(indentOf(lines[i]), old); ok {
				set(i, target+rest)
			} else {
				set(i, target)
			}
		}
	}

	for _, b := range blocks {
		// The first line of the section follows the BEGIN of the outer block on its line: a block
		// that starts there has no indent of its own to go by.
		if b.first() == 0 {
			continue
		}
		if outer && b.direct && !inside[b.first()] && startsWithWord(lines[b.first()], map[bool]string{true: "declare", false: "begin"}[b.declare >= 0]) {
			shift(b.first(), b.end, unit)
		}
		base := indentOf(lines[b.first()])
		if b.label >= 0 && b.label < b.first() && b.label > 0 && !inside[b.label] {
			set(b.label, base)
		}
		for _, kw := range []struct {
			line int
			word string
		}{{b.begin, "begin"}, {b.exception, "exception"}, {b.end, "end"}} {
			if kw.line > b.first() && !inside[kw.line] && startsWithWord(lines[kw.line], kw.word) {
				set(kw.line, base)
			}
		}
		for _, st := range b.statements {
			if st.first == 0 || inside[st.first] {
				continue
			}
			shift(st.first, st.last, base+strings.Repeat(unit, st.level))
		}
	}
	// A comment line stands where the code below it does; in front of a line that closes a part it
	// ends that part and stands where the code above it does, at least one unit deeper than the
	// closing line. control_flow moves the code and not always the comment.
	code := func(i, step int) int {
		for k := i + step; k >= 0 && k < len(lines); k += step {
			if t := trimSQLSpace(lines[k]); !inside[k] && t != "" && !isCommentText(t) {
				return k
			}
		}
		return -1
	}
	for i := 1; i < len(lines); i++ {
		if inside[i] || !isCommentText(trimSQLSpace(lines[i])) {
			continue
		}
		k := code(i, 1)
		if k < 0 {
			continue
		}
		indent := indentOf(lines[k])
		for _, w := range []string{"end", "else", "elsif", "exception"} {
			if startsWithWord(lines[k], w) {
				indent += unit
				if above := code(i, -1); above >= 0 && len(indentOf(lines[above])) > len(indent) {
					indent = indentOf(lines[above])
				}
				break
			}
		}
		set(i, indent)
	}
	return strings.Join(lines, "\n")
}
