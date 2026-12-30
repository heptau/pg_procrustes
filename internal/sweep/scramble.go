package sweep

import (
	"math/rand"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
)

// Scramble replaces the white space between tokens by other white space (never next to a -- comment,
// nor inside a dollar-quoted text) — the same SQL as somebody else would have typed it.
// With heavy every gap is replaced and comments are put between tokens.
func Scramble(sql string, r *rand.Rand, heavy bool) string {
	res, err := pg_query.Scan(sql)
	if err != nil {
		return sql
	}
	gaps := []string{" ", " ", " ", "  ", "\n", "\n  ", "\n\t", "\n      ", "\n\n"}
	var b strings.Builder
	cur, prev := 0, ""
	for _, t := range res.Tokens {
		gap := sql[cur:t.Start]
		if gap != "" && !strings.HasPrefix(prev, "--") && (heavy || r.Intn(3) == 0) {
			gap = gaps[r.Intn(len(gaps))]
			if heavy && r.Intn(12) == 0 && !strings.HasPrefix(sql[t.Start:t.End], "'") {
				gap = []string{" /* c */ ", " -- c\n", "\n-- c\n", "\n  /* c\n  d */\n"}[r.Intn(4)]
			}
		}
		b.WriteString(gap)
		prev = sql[t.Start:t.End]
		b.WriteString(prev)
		cur = int(t.End)
	}
	b.WriteString(sql[cur:])
	return b.String()
}

// NoBlankLines drops the blank lines: the ones between statements are kept on purpose.
func NoBlankLines(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
