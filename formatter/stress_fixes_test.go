package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// Regressions found by formatting random scripts, function bodies, off/on regions and line ranges.

func TestCommentsInColumnListsKeepTheirCase(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) {
		c.Columns.Case = config.CaseUpper
		c.Aliases.Case = config.CaseUpper
	})
	got := formatTwice(t, c, "select * from f(1) as t(a, -- note one\n b, /* note two */ c);\n")
	for _, want := range []string{"-- note one", "/* note two */", "B,", "C)"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestLineCommentsAreNotJoined(t *testing.T) {
	for _, tpl := range []string{"ai", "modern", "postgresql"} {
		c, err := config.Load("../templates/" + tpl + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range []string{
			"select a -- c1\n, -- c2\n -- c3\n b from t;\n",
			"select 1 from t where x = 1 -- c1\nand -- c2\n -- c3\n y = 2;\n",
			"select 1 -- c1\n; -- c2\n -- c3\nselect 2;\n",
		} {
			got := formatTwice(t, c, in)
			var found []string
			for _, l := range strings.Split(got, "\n") {
				if i := strings.Index(l, "-- c"); i >= 0 {
					found = append(found, l[i:])
				}
			}
			if s := strings.Join(found, "|"); s != "-- c1|-- c2|-- c3" {
				t.Errorf("%s: comments %q in:\n%s", tpl, s, got)
			}
		}
	}
}

func TestFinalSemicolonBeforeRegionOrBrokenStatement(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) { c.Semicolons = config.SemicolonRemove })
	in := "SELECT 1;\n-- pg_procrustes: off\nselect   2;\n-- pg_procrustes: on\n"
	if got := formatTwice(t, c, in); got != in {
		t.Errorf("the semicolon between two statements was removed:\n%s", got)
	}
	c.SyntaxErrors = config.SyntaxErrorSkip
	in = "SELECT 1;\nselct 2;\n"
	if got, _, err := formatter.FormatWithDiagnostics(in, c); err != nil || got != in {
		t.Errorf("a statement that does not parse was changed (%v):\n%s", err, got)
	}
}

func TestFetchCountIsNoSubtraction(t *testing.T) {
	in := "do $$\nbegin\n  fetch absolute -1 from c into x;\n  move -1 from c;\n  set local time zone -8;\n  x := a -1;\nend\n$$;\n"
	for _, mode := range []config.ArithmeticSpacingMode{config.ArithmeticSpacingNormalize, config.ArithmeticSpacingCompact} {
		c := wsCfg(t, func(c *config.Config) { c.ArithmeticSpacing = mode })
		got := formatTwice(t, c, in)
		for _, want := range []string{"absolute -1 from", "move -1 from", "zone -8;"} {
			if !strings.Contains(strings.ToLower(got), want) {
				t.Errorf("%s: missing %q in:\n%s", mode, want, got)
			}
		}
	}
}

// The directive must keep a line of its own, or the region is none on the next run.
func TestRegionAtTheStartOfABody(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) {
		formatLayout(c)
		c.Layout.DollarQuote.NewlineAfterOpen = config.BlankLineRemove
	})
	region := "-- pg_procrustes: off\ndeclare   x int;\n-- pg_procrustes: on"
	got := formatTwice(t, c, "do $$\n"+region+"\nbegin null; end\n$$;\n")
	if !strings.Contains(got, "$$\n"+region+"\n") {
		t.Errorf("got:\n%s", got)
	}
}

func TestRegionEndsInsideNoComment(t *testing.T) {
	c := wsCfg(t, formatLayout)
	in := "insert into t values (1),\n-- pg_procrustes: off\n  (2); create table u (\n-- pg_procrustes: on\n  a int); /*\n note */\nselect 1;\n"
	if got := formatTwice(t, c, in); !strings.Contains(got, "  (2); create table u (") || !strings.Contains(got, "note */") {
		t.Errorf("got:\n%s", got)
	}
}

func TestRangeLeavesCommentBehindStatement(t *testing.T) {
	c, err := config.Load("../templates/modern.yaml")
	if err != nil {
		t.Fatal(err)
	}
	in := "commit; /*\n    UP   x\n*/\n\nselect\n  1;\n"
	got, _, err := formatter.FormatRange(in, c, 1, 9)
	if err != nil || got != in {
		t.Errorf("%v, got:\n%s", err, got)
	}
}

func TestPsqlVariableAsTypeAndBound(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c.Columns.Case = config.CaseUpper
	got := formatTwice(t, c, "select cast(a as :v), b:::w, c[:x], d[1:2] from t;\n")
	if slice := formatTwice(t, c, "select a[:lo], b[1:n] from t;\n"); !strings.Contains(slice, "A[:lo], B[1:N]") {
		t.Errorf("slice in a text that parses: %s", slice)
	}
	for _, want := range []string{"A:::v", "B:::w", "C[:x]", "D[1:2]"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestLongStatementsWithoutALayoutOfTheirOwn(t *testing.T) {
	c := wsCfg(t, formatLayout)
	c.Layout.LineLength = 40
	for _, tc := range [][2]string{
		{"select first_condition or second_condition or third_one as x;", "select first_condition | or second_condition | or third_one as x;"},
		{"select first_summand + second_summand - third_summand as x;", "select first_summand + second_summand | - third_summand as x;"},
		{"create publication p for table table_one, table_two, table_three;", "p | for table table_one, table_two, | table_three;"},
		{"create rule r as on update to v do instead update w set a = 1 where b = 2;", "do instead | update w"},
		{"create function f(a int) returns int as 'library', 'symbol' language c strict;", "f(a integer) | returns integer | as 'library', 'symbol' | language c | strict;"},
		{"alter default privileges in schema s grant select on tables to some_role;", "schema s | grant select | on tables | to some_role;"},
	} {
		got := formatTwice(t, c, tc[0]+"\n")
		for _, l := range strings.Split(got, "\n") {
			if len(l) > 44 {
				t.Errorf("long line in:\n%s", got)
				break
			}
		}
		lines := strings.Join(strings.Fields(strings.ReplaceAll(strings.ToLower(got), "\n", " | ")), " ")
		if !strings.Contains(lines, tc[1]) {
			t.Errorf("wanted %q, got:\n%s", tc[1], got)
		}
	}
	// never keeps its promise
	c.Layout.Content.Break = config.BreakNever
	c.Layout.DDL.Drop.Break = config.BreakNever
	if got := formatTwice(t, c, "drop table if exists order_items, orders, customers cascade;\n"); strings.Count(got, "\n") != 1 {
		t.Errorf("drop.break: never was broken:\n%s", got)
	}
	if got := formatTwice(t, c, "select 1 from t where first_condition or second_condition or third_one;\n"); !strings.Contains(strings.ToLower(got), "first_condition or second_condition or third_one") {
		t.Errorf("content.break: never was broken:\n%s", got)
	}
}

func TestAlignedAliasGluedToItsValue(t *testing.T) {
	c := wsCfg(t, formatLayout)
	c.Layout.Content.Break = config.BreakAlways
	c.Layout.Content.AlignAliases = config.AlignItemsAlign
	got := formatTwice(t, c, "select '1'as active, some_name as other;\n")
	if once, err := formatter.FormatOnce("select '1'as active, some_name as other;\n", c); err != nil || once != got {
		t.Errorf("one pass gives (%v):\n%s\nthen:\n%s", err, once, got)
	}
}

// A lone \r breaks the line in a string, too: only its longest line counts for the line length.
func TestStringWithCarriageReturnsIsNoLongLine(t *testing.T) {
	c := wsCfg(t, formatLayout)
	c.Layout.LineLength = 40
	text := "'first line of the text%sthe second line of it%sthird'"
	for _, in := range []string{"select f(" + text + ", 1);\n", "select f(1, " + text + ");\n"} {
		lf := formatTwice(t, c, strings.ReplaceAll(in, "%s", "\n"))
		cr := formatTwice(t, c, strings.ReplaceAll(in, "%s", "\r"))
		if strings.ReplaceAll(cr, "\r", "\n") != lf {
			t.Errorf("with \\r:\n%q\nwith \\n:\n%q", cr, lf)
		}
	}
}
