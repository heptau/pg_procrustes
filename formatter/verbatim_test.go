package formatter_test

import (
	"errors"
	"strings"
	"testing"

	pg_query "github.com/pganalyze/pg_query_go/v6"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

func verbatimCfg(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load("/nonexistent/.pg_procrustes.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c.ReservedKeywords.Case = config.CaseLower
	formatLayout(c)
	c.Layout.Clauses.Break = config.BreakAlways
	return c
}

func TestOffOnKeepsRegionVerbatim(t *testing.T) {
	c := verbatimCfg(t)
	in := "SELECT a FROM t;\n\n-- pg_procrustes: off\nINSERT  INTO t   VALUES\n  (1,   'a'),\n  (22,  'bb');\n-- pg_procrustes: on\n\nSELECT b FROM u;\n"
	want := "select a\nfrom t;\n\n-- pg_procrustes: off\nINSERT  INTO t   VALUES\n  (1,   'a'),\n  (22,  'bb');\n-- pg_procrustes: on\n\nselect b\nfrom u;\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again, _ := formatter.Format(got, c); again != got {
		t.Errorf("not idempotent:\n%s\n---\n%s", got, again)
	}
}

func TestOffWithoutOnRunsToTheEnd(t *testing.T) {
	c := verbatimCfg(t)
	in := "SELECT a FROM t;\n/* pg_procrustes: off */\nSELECT   b  FROM   u;\nSELECT c FROM v;\n"
	want := "select a\nfrom t;\n/* pg_procrustes: off */\nSELECT   b  FROM   u;\nSELECT c FROM v;\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestStrayOnIsJustAComment(t *testing.T) {
	c := verbatimCfg(t)
	got, err := formatter.Format("-- pg_procrustes: on\nSELECT a FROM t;\n", c)
	if err != nil {
		t.Fatal(err)
	}
	if got != "-- pg_procrustes: on\nselect a\nfrom t;\n" {
		t.Errorf("got %q", got)
	}
}

func TestOffOnInsideFunctionBody(t *testing.T) {
	c := verbatimCfg(t)
	c.PLpgSQLAssignment = config.AssignColonEquals
	in := "create function f() returns void as $$\nbegin\n  x = 1;\n  -- pg_procrustes: off\n  y   =   2;\n  -- pg_procrustes: on\n  z = 3;\nend\n$$ language plpgsql;\n"
	want := "create function f() returns void as $$\nbegin\n  x := 1;\n  -- pg_procrustes: off\n  y   =   2;\n  -- pg_procrustes: on\n  z := 3;\nend\n$$ language plpgsql;\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again, _ := formatter.Format(got, c); again != got {
		t.Errorf("not idempotent:\n%s\n---\n%s", got, again)
	}
}

func TestOffOnKeepsCRLFAndLineNumbersOfErrors(t *testing.T) {
	c := verbatimCfg(t)
	in := "select 1;\n-- pg_procrustes: off\nfoo   bar;\nbaz;\n-- pg_procrustes: on\nselect from from;\n"
	_, err := formatter.Format(in, c)
	var se formatter.SyntaxErrors
	if !errors.As(err, &se) || len(se) != 1 {
		t.Fatalf("expected one syntax error, got %v", err)
	}
	if se[0].Line != 6 {
		t.Errorf("error reported on line %d, want 6 (the original line)", se[0].Line)
	}
	crlf := strings.ReplaceAll("SELECT a FROM t;\n-- pg_procrustes: off\nX   Y;\n-- pg_procrustes: on\n", "\n", "\r\n")
	c.LineEndings = config.LineEndingPreserve
	got, err := formatter.Format(crlf, c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "X   Y;\r\n") {
		t.Errorf("verbatim region lost its CRLF: %q", got)
	}
}

// A line that looks like a directive but is a line of a string constant (or of a /* … */
// comment) is data: it starts no region and the text around it is formatted.
func TestDirectiveLineInsideStringOrCommentIsData(t *testing.T) {
	c := verbatimCfg(t)
	for _, in := range []string{
		"SELECT '\n-- pg_procrustes: off\n' FROM t;\nSELECT a FROM t;\n",
		"/* note\n-- pg_procrustes: off\n*/\nSELECT a FROM t;\n",
		"SELECT \"x\n-- pg_procrustes: off\n\" FROM t;\nSELECT a FROM t;\n",
	} {
		got, err := formatter.Format(in, c)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if !strings.Contains(got, "\n-- pg_procrustes: off\n") {
			t.Errorf("%q: the line was changed: %q", in, got)
		}
		if !strings.HasSuffix(got, "select a\nfrom t;\n") {
			t.Errorf("%q: the statement after the string/comment was not formatted: %q", in, got)
		}
	}
	// Inside a function body the directive still works, also after a string in the body.
	in := "DO $$\nBEGIN\n  x := 'a';\n  -- pg_procrustes: off\n  y   :=   2;\n  -- pg_procrustes: on\nEND $$;\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "  y   :=   2;\n") {
		t.Errorf("region in a body was not kept: %q", got)
	}
}

// The positions of errors after off…on regions are those of the original text: also for an
// error that makes the whole text unreadable (unterminated string), and with several regions
// of which only the first lies before the error.
func TestOffOnErrorPositionsAfterRegions(t *testing.T) {
	c := verbatimCfg(t)
	in := "-- pg_procrustes: off\nfoo;\nbar;\n-- pg_procrustes: on\nselect 'abc;\n"
	_, err := formatter.Format(in, c)
	var se formatter.SyntaxErrors
	if !errors.As(err, &se) || len(se) != 1 {
		t.Fatalf("expected one syntax error, got %v", err)
	}
	if se[0].Line != 5 || se[0].Offset != strings.Index(in, "'abc") {
		t.Errorf("unterminated string reported at line %d offset %d, want line 5 offset %d", se[0].Line, se[0].Offset, strings.Index(in, "'abc"))
	}
	if _, _, err = formatter.FormatRange(in, c, 5, 5); !errors.As(err, &se) || len(se) != 1 || se[0].Line != 5 {
		t.Errorf("FormatRange: want the error on line 5, got %v", err)
	}

	region := "-- pg_procrustes: off\n" + strings.Repeat("x;\n", 10) + "-- pg_procrustes: on\n"
	in = region + "select 1;\nselect from from;\nselect 2;\nselect 3;\n" + region
	_, err = formatter.Format(in, c)
	if !errors.As(err, &se) || len(se) != 1 {
		t.Fatalf("expected one syntax error, got %v", err)
	}
	if se[0].Line != 14 {
		t.Errorf("error reported on line %d, want 14 (the region after it must not shift it)", se[0].Line)
	}
}

// A UTF-8 byte order mark at the start of a file stays there and the SQL after it is formatted.
func TestByteOrderMarkIsKept(t *testing.T) {
	c := verbatimCfg(t)
	const bom = "\uFEFF"
	got, err := formatter.Format(bom+"SELECT a FROM t;\n", c)
	if err != nil {
		t.Fatal(err)
	}
	if want := bom + "select a\nfrom t;\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if again, _ := formatter.Format(got, c); again != got {
		t.Errorf("not idempotent: %q", again)
	}
	got, _, err = formatter.FormatRange(bom+"SELECT a FROM t;\nSELECT b FROM t;\n", c, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := bom + "SELECT a FROM t;\nselect b\nfrom t;\n"; got != want {
		t.Errorf("FormatRange: got %q, want %q", got, want)
	}
	in := bom + "select from from;\n"
	_, err = formatter.Format(in, c)
	var se formatter.SyntaxErrors
	if !errors.As(err, &se) || len(se) != 1 {
		t.Fatalf("expected one syntax error, got %v", err)
	}
	if se[0].Line != 1 || se[0].Col != 13 || se[0].Offset != strings.LastIndex(in, "from") {
		t.Errorf("error at line %d col %d offset %d, want 1, 13, %d", se[0].Line, se[0].Col, se[0].Offset, strings.LastIndex(in, "from"))
	}
	if got, err := formatter.Format(bom, c); err != nil || got != bom {
		t.Errorf("a file that is only a byte order mark: %q, %v", got, err)
	}
}

func TestCopyFromStdinDataIsVerbatim(t *testing.T) {
	data := "copy public.t (a, b) from stdin;\n1\tselect   x\n2\tO'Brien\n\\N\t-- pg_procrustes: off\n\\.\n"
	in := "select  1;\n" + data + "\nselect  2;\n"
	for name, mod := range map[string]func(c *config.Config){
		"layout":      func(c *config.Config) {},
		"blank lines": func(c *config.Config) { c.BlankLinesBetweenStatements = "2" },
		"statement break": func(c *config.Config) {
			c.StatementBreak = config.StatementBreakAlways
		},
	} {
		c := verbatimCfg(t)
		mod(c)
		got, err := formatter.Format(in, c)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(got, data) {
			t.Errorf("%s: the data lines were changed or separated from COPY:\n%s", name, got)
		}
		if !strings.Contains(got, "select\n  1;") && !strings.Contains(got, "select 1;") && !strings.Contains(got, "select\n 1;") {
			t.Errorf("%s: the statements around the data were not formatted:\n%s", name, got)
		}
		if again, _ := formatter.Format(got, c); again != got {
			t.Errorf("%s: not idempotent:\n%s\n---\n%s", name, got, again)
		}
	}
}

func TestCopyFromStdinWithoutTerminatorRunsToTheEnd(t *testing.T) {
	c := verbatimCfg(t)
	in := "copy t from stdin;\nselect   1\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if got != in {
		t.Errorf("got %q", got)
	}
}

// COPY after another statement on the line was not seen, so its data was a syntax error.
func TestCopyFromStdinAfterStatementOnTheSameLine(t *testing.T) {
	data := "1\tselect   x\n\\.\n"
	for name, mod := range map[string]func(c *config.Config){
		"layout": func(c *config.Config) {},
		"statement break": func(c *config.Config) {
			c.StatementBreak = config.StatementBreakAlways
		},
	} {
		c := verbatimCfg(t)
		mod(c)
		got := formatTwice(t, c, "select 1; copy t from stdin;\n"+data+"select 2;\n")
		if !strings.Contains(got, "stdin;\n"+data) {
			t.Errorf("%s: the data was changed or separated from COPY:\n%s", name, got)
		}
	}
	// a ";" inside a comment or a string starts no statement
	for _, in := range []string{"-- x; copy t from stdin;\nselect 1;\n", "select '; copy t from stdin;\nselect 1';\n"} {
		c := verbatimCfg(t)
		if got := formatTwice(t, c, in); strings.Count(got, "select") != strings.Count(in, "select") {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

// A region inside a statement must not let the layout break the statement around it, and a
// statement that only parses with the hidden lines is no syntax error.
func TestDirectiveInsideStatement(t *testing.T) {
	c := verbatimCfg(t)
	formatLayout(c)
	c.Layout.Content.Break = config.BreakAlways
	c.Layout.Content.CommaPosition = config.CommaStart
	c.Layout.DDL.CreateTable.Break = config.BreakAlways
	for _, in := range []string{
		"create table t (\n  a int,\n  -- pg_procrustes: off\n  b    int,\n  -- pg_procrustes: on\n  c int\n);\n",
		"select 1,\n-- pg_procrustes: off\n  2  ,3\n-- pg_procrustes: on\nfrom t;\n",
		"insert into t values\n-- pg_procrustes: off\n(1),\n(2)\n-- pg_procrustes: on\n;\nselect 2;\n",
		"select 1\n-- pg_procrustes: off\n;\n-- pg_procrustes: on\nselect 2;\n",
	} {
		got := formatTwice(t, c, in)
		if _, err := pg_query.Parse(got); err != nil {
			t.Errorf("%q: output does not parse: %v\n%s", in, err, got)
		}
		start := strings.Index(in, "-- pg_procrustes: off")
		end := strings.Index(in, "-- pg_procrustes: on")
		if !strings.Contains(got, in[start:end]) {
			t.Errorf("%q: the region changed:\n%s", in, got)
		}
	}
}

// Every way psql can start a COPY must keep the data lines byte for byte.
func TestCopyDataVariants(t *testing.T) {
	c := verbatimCfg(t)
	c.ReservedKeywords.Case = config.CaseUpper
	c.Keywords.Case = config.CaseUpper
	c.SyntaxErrors = config.SyntaxErrorSkip
	c.StatementBreak = config.StatementBreakAlways
	data := "it''s;select   x from  y;\na;b\n\\.\n"
	for _, stmt := range []string{
		"copy t from stdin;\n",
		"copy t from stdin delimiter ';';\n",
		"copy t from stdin with (delimiter ';');\n",
		"copy t (\"a;b\") from stdin;\n",
		"copy t /* ; */ from stdin;\n",
		"copy t from stdin; select   2;\n",
		"copy t\nfrom stdin; -- c\n",
		"\\copy t from stdin\n",
		"select 1; copy public.t (a, b)\n  from   stdin;\n",
	} {
		got := formatTwice(t, c, stmt+data+"select   3;\n")
		if !strings.Contains(got, data) {
			t.Errorf("%q: data changed:\n%s", stmt, got)
		}
		if !strings.HasSuffix(got, "SELECT 3;\n") {
			t.Errorf("%q: the statement after the data was not formatted:\n%s", stmt, got)
		}
	}
}
