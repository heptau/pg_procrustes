package formatter

import (
	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/internal/canon"
)

// formatScript formats a script, or one statement of it, that is known to parse. midLine says that it
// continues a line of the script. With layout.mode: format the three steps follow one another and
// none depends on the line breaks of the input: flatten, token rules, layout.
func formatScript(sql string, cfg *config.Config, parsed *pg_query.ParseResult, midLine bool) (string, error) {
	out, err := formatScriptOnce(sql, cfg, parsed, midLine)
	if unstableForTest != nil && err == nil {
		out = unstableForTest(out)
	}
	return out, err
}

// unstableForTest, set by tests only, changes the result of every pass, to have one that does not settle.
var unstableForTest func(out string) string

func formatScriptOnce(sql string, cfg *config.Config, parsed *pg_query.ParseResult, midLine bool) (string, error) {
	if cfg.Layout.Mode != config.LayoutFormat {
		return formatParsed(sql, cfg, parsed)
	}
	if trimSQLSpace(sql) == "" {
		return sql, nil
	}
	flat := canon.Flatten(sql, cfg, midLine)
	if flat != sql {
		var err error
		if parsed, err = pg_query.Parse(flat); err != nil {
			return "", err
		}
	}
	tokens := *cfg
	tokens.Layout = config.LayoutConfig{Mode: config.LayoutPreserve, Indent: cfg.Layout.Indent}
	tokens.StatementBreak = config.StatementBreakPreserve // (the layout does it)
	tokens.Comments.AlignTrailing = config.CommentAlignPreserve
	out, err := formatParsed(flat, &tokens, parsed)
	if err != nil {
		return "", err
	}
	lc := cfg.Layout
	lc.ParenSpacing, lc.CommaSpacing = cfg.ParenSpacing, cfg.CommaSpacing
	return canon.Layout(out, &lc, midLine, func(text string) string {
		if cfg.Comments.AlignTrailing == config.CommentAlignAlign {
			return alignTrailingComments(text, tabIndent(cfg))
		}
		return text
	}), nil
}
