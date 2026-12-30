package formatter

import (
	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/internal/canon"
)

// formatScript formats a script, or one statement of it, that is known to parse. midLine says that it
// continues a line of the script. With layout.engine: canonical the three steps follow one another and
// none depends on the line breaks of the input: flatten, token rules, layout.
func formatScript(sql string, cfg *config.Config, parsed *pg_query.ParseResult, midLine bool) (string, error) {
	if cfg.Layout.Engine != config.EngineCanonical {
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
	tokens.Layout = config.LayoutConfig{Indent: cfg.Layout.Indent}
	tokens.Layout.Indent.Normalize = config.IndentNormalizePreserve
	tokens.StatementBreak = config.StatementBreakPreserve // (the layout does it)
	tokens.Comments.AlignTrailing = config.CommentAlignPreserve
	out, err := formatParsed(flat, &tokens, parsed)
	if err != nil {
		return "", err
	}
	out = canon.Layout(out, layoutConfig(cfg), midLine)
	if cfg.Comments.AlignTrailing == config.CommentAlignAlign {
		out = alignTrailingComments(out, tabIndentAfterLayout(cfg), blankIndentTabWidth(cfg))
	}
	return out, nil
}
