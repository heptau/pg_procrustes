package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// Statements of PostgreSQL's regression tests that a template changed in meaning (output_check
// refused them).
func TestShippedTemplatesKeepRegressionStatements(t *testing.T) {
	cases := []string{
		"select * from cast('foo' is normalized as boolean) as isn;",
		"select * from rows from (cast(1 as int), cast(2 as int)) x;",
		"create index on t (cast(a as int));",
		"create view v as select * from xmltable(xmlnamespaces('http://x.y' as \"Zz\"), '/a' passing '<a/>' columns a int path 'a');",
		"select xmlelement(name int, xmlattributes(a as decimal)), xmlforest(b as float) from t;",
		"create table t (check (json_exists(js, '$' passing i + 5 as int, i::text as \"TXT\")));",
		"select 1 from json_table(j, '$' as int passing x as float columns (a int path '$', nested path '$.b' as decimal columns (b int))) x;",
		"create subscription s connection 'dbname=x' publication p with (connect = false, binary = foo);",
		"do $$ declare r record; begin raise notice 'x %', r.\"foreach\"; end $$;",
	}
	for _, tmpl := range []string{"postgresql", "ai", "modern"} {
		c, err := config.Load("../templates/" + tmpl + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range cases {
			got, err := formatter.Format(in+"\n", c)
			if err != nil {
				t.Errorf("%s: %q: %v", tmpl, in, err)
				continue
			}
			if again, _ := formatter.Format(got, c); again != got {
				t.Errorf("%s: not idempotent:\n%s\n--\n%s", tmpl, got, again)
			}
		}
	}
}

// COPY … FROM stdin in a function body has no data lines behind it.
func TestCopyFromStdinInFunctionBody(t *testing.T) {
	c := verbatimCfg(t)
	in := "do $$\nbegin\n  copy t from stdin;\nend;\n$$;\nselect 1;\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "stdin;\n") || strings.Contains(got, "  select") {
		t.Errorf("got %q", got)
	}
}

// Statements after one another on a line, then a psql meta-command: the second run indented the
// lines of the later statements once more, and semicolons: add put a ";" behind the command.
func TestStatementsBeforeMetaCommand(t *testing.T) {
	c, err := config.Load("../templates/modern.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got := formatTwice(t, c, "SELECT 1; SELECT 2; SELECT 3\n\\echo :PIPELINE_RESULT_COUNT\n")
	if !strings.HasSuffix(got, "\\echo :PIPELINE_RESULT_COUNT\n") || strings.Contains(got, "  select\n") {
		t.Errorf("got:\n%s", got)
	}
}

// An alias longer than PostgreSQL keeps (63 bytes) was not recognised, so AS came only on the
// second run.
func TestLongAliasGetsAS(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 70)
	for _, alias := range []string{long, `"` + long + `"`, `"0` + long + "\r\r\""} {
		if got := formatTwice(t, c, "select 0 "+alias+";\n"); !strings.Contains(got, "0 AS ") {
			t.Errorf("%q: got %q", alias, got)
		}
	}
}

func TestNationalCharacterAndUnicodeIdentifiers(t *testing.T) {
	c, err := config.Load("../templates/modern.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c.Columns.Case, c.Tables.Case = config.CaseUpper, config.CaseUpper
	for in, want := range map[string]string{
		"select national character varying(3) 'x';\n":         "national character varying(3) 'x'",
		"create table t (a national character varying(3));\n": "national character varying(3)",
		"select U&\"Data\", u&\"d\\0061t\" from U&\"Tbl\";\n": "U&\"Data\"",
	} {
		if got := formatTwice(t, c, in); !strings.Contains(got, want) {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

// The first statement of a BEGIN ATOMIC body is a statement of its own for the layout.
func TestBeginAtomicBodyLayout(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c.Layout.Engine = config.EngineClassic // (canonical: canonical_test.go)
	in := "create function f(a int) returns void language sql\nbegin atomic\n  insert into t values (a);\nend;\n"
	if got := formatTwice(t, c, in); !strings.Contains(got, "\n  INSERT INTO t\n  VALUES (a);\n") {
		t.Errorf("got %q", got)
	}
}

func TestStatementBreakInBeginAtomic(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	in := "create function f() returns void language sql begin atomic select case when true then 1 end; select 2; end;\n"
	got := formatTwice(t, c, in)
	for _, want := range []string{"ATOMIC\n", "END;\n", "SELECT 2;\nEND;"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in %q", want, got)
		}
	}
}

func TestNestedCastIsStable(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"select cast(cast(0 as A)as A);\n":                   "0::A::A",
		"select cast(cast(cast(x as int)as text)as name);\n": "x::integer::text::name",
		"select cast(x as int)as y;\n":                       "x::integer AS y",
	} {
		if got := formatTwice(t, c, in); !strings.Contains(got, want) {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

// A parenthesis in a comment over several lines is text to every layout step.
func TestParenInMultilineCommentIsStable(t *testing.T) {
	c, err := config.Load("../templates/modern.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"select/*\n(\n--\n)*/0;\n", "seleCt/*\r(\r--\r)*/0"} {
		formatTwice(t, c, in)
	}
}
