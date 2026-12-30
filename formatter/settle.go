package formatter

import (
	"errors"
	"slices"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
)

// Idempotence by construction. A pass of the formatter is a function from text to text, and the
// output has to be a fixed point of it: a text the next run leaves alone. Nearly every first pass is
// one. For the rest, formatDiagnostics goes on until it has one:
//
//   - the passes settle: the text they settle at is the result;
//   - they run in a circle (a → b → a): the smallest text of the circle is the result. A later run
//     that starts from it goes round the same circle and comes to the same choice;
//   - they do neither (a text that grows on every pass): the statements to blame stay as written.

// settleRounds is how many passes are tried. An unstable rule settles after two or three.
const settleRounds = 8

// settle repeats step, starting from its first result, up to the text that stands for the end of the
// sequence. ok is false when there is none within settleRounds.
func settle(first string, step func(string) (string, bool)) (result string, ok bool) {
	seen := []string{first}
	for range settleRounds {
		next, ok := step(seen[len(seen)-1])
		if !ok {
			return "", false
		}
		if i := slices.Index(seen, next); i >= 0 {
			return slices.Min(seen[i:]), true
		}
		seen = append(seen, next)
	}
	return "", false
}

// formatDiagnostics is formatOnce up to a text that formatting does not change any more. With
// output_check: off (and syntax_errors: ignore, where nothing is checked) it is a single pass.
func formatDiagnostics(sql string, cfg *config.Config) (string, []SyntaxError, error) {
	out, diags, err := formatOnce(sql, cfg)
	if singlePass(cfg) || err != nil || out == "" {
		return out, diags, err
	}
	pass := func(s string) (string, bool) {
		next, _, err := formatOnce(s, cfg)
		return next, err == nil && next != ""
	}
	if settled, ok := settle(out, pass); ok {
		return settled, diags, nil
	}
	out, stuck := settleStatementwise(sql, cfg)
	return out, mergeDiagnostics(diags, stuck), nil
}

// settleStatementwise settles every statement of its own; one that has no stable result stays as
// written and is reported.
func settleStatementwise(sql string, cfg *config.Config) (string, []SyntaxError) {
	chunks, err := splitStatements(sql)
	if err != nil {
		return sql, nil
	}
	per := *cfg
	per.BlankLines = config.BlankLinesPreserve
	per.Semicolons = config.SemicolonPreserve
	per.TrailingNewline = config.TrailingNewlinePreserve
	var b strings.Builder
	var warns []SyntaxError
	lastValid := true
	for _, ch := range chunks {
		// (what stands before the statement on its line)
		line := sql[strings.LastIndexByte(sql[:ch.start], '\n')+1 : ch.start]
		pass := func(text string) (string, bool) {
			parsed, err := pg_query.Parse(text)
			if err != nil {
				return "", false
			}
			at := chunk{start: len(line), end: len(line) + len(text), text: text, parsed: parsed}
			out, err := formatChunk(line+text, at, &per)
			var changed *OutputChangedError
			if errors.As(err, &changed) && cfg.OutputCheck == config.OutputCheckSkip {
				out, _ = rescueChunk(line+text, at, &per, changed)
				err = nil
			}
			return out, err == nil
		}
		text := ch.text
		lastValid = true
		if !ch.meta {
			var first string
			if first, lastValid = pass(text); lastValid {
				if settled, ok := settle(first, pass); ok {
					text = settled
				} else {
					w := outputWarning(sql, ch, &OutputChangedError{}, true)
					w.Message = "left as written, every pass of the formatter gives another text: a bug in pg_procrustes, please report it"
					warns = append(warns, w)
				}
			}
		}
		b.WriteString(text)
	}
	return finishWholeText(b.String(), cfg, lastValid && !endsInMetaCommand(chunks)), warns
}

func singlePass(cfg *config.Config) bool {
	return cfg.SinglePass || cfg.OutputCheck == config.OutputCheckOff || syntaxMode(cfg) == config.SyntaxErrorIgnore
}

// FormatOnce is Format without the repetition that makes an unstable result stable: for tests and
// tools that look for formatting rules that need a second pass.
func FormatOnce(sql string, cfg *config.Config) (string, error) {
	once := *cfg
	once.SinglePass = true
	return Format(sql, &once)
}
