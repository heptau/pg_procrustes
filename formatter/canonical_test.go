package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// Tests of layout.engine: canonical as a whole. That its result does not depend on the line breaks of
// the input is checked on the sweep corpus (internal/sweep, TestCanonicalIgnoresInputLayout).

func template(t *testing.T, name string) *config.Config {
	t.Helper()
	c, err := config.Load("../templates/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	if c.Layout.Engine != config.EngineCanonical {
		t.Fatalf("template %s does not use the canonical engine", name)
	}
	return c
}

func TestCanonicalLayout(t *testing.T) {
	for _, tc := range []struct{ name, tmpl, in, want string }{
		{"with recursive", "postgresql",
			"with recursive t as (select 1 as n union all select n+1 from t where n < 5 and n <> 3) select * from t;",
			"WITH RECURSIVE t AS (\n    SELECT 1 AS n\n    UNION ALL\n    SELECT n + 1\n    FROM t\n    WHERE n < 5 AND n <> 3\n)\nSELECT *\nFROM t;\n"},
		{"comment after the last column", "postgresql",
			"select a -- first\n, b -- second\nfrom t;",
			"SELECT a, -- first\n    b -- second\nFROM t;\n"},
		{"comment in front of the semicolon", "modern",
			"select a from t\n/* note */;\nselect 2;",
			"select\n  a\nfrom t;\n\n/* note */\nselect\n  2;\n"},
		{"comment before a removed ASC", "ai",
			"select a from t order by a -- c\nasc;",
			"select a\nfrom t\norder by a; -- c\n"},
		{"nested blocks", "ai",
			"do $$ begin perform f(); begin null; exception when others then return; end; end $$;",
			"do $$\nbegin\n  perform f();\n  begin\n    null;\n  exception\n    when others then\n      return;\n  end;\nend\n$$;\n"},
		{"begin atomic", "postgresql",
			"create function f(a int) returns void language sql begin atomic insert into t values (a); end;",
			"CREATE FUNCTION f(a integer) RETURNS void LANGUAGE SQL\nBEGIN ATOMIC\n    INSERT INTO t\n    VALUES (a);\nEND;\n"},
		{"token types are no data types", "postgresql",
			"alter text search configuration c.x alter mapping for asciiword, int with simple;",
			"ALTER TEXT SEARCH CONFIGURATION c.x ALTER MAPPING FOR asciiword, int WITH SIMPLE;\n"},
	} {
		if got := formatTwice(t, template(t, tc.tmpl), tc.in); strings.TrimRight(got, "\n") != strings.TrimRight(tc.want, "\n") {
			t.Errorf("%s:\n--- got\n%s--- want\n%s", tc.name, got, tc.want)
		}
	}
}

// A classic layout that needs two passes comes out settled.
func TestFormatRepeatsAnUnstablePass(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) {
		c.Layout.Clauses.Align = config.AlignIndent
		c.Layout.Clauses.Break = config.BreakAlways
		c.Layout.Content.Break = config.BreakAlways
		c.Layout.Indent.Normalize = config.IndentNormalizeChange
		c.Layout.Indent.Type = config.IndentTypeTab
	})
	in := "select\nfrom\n  (values\n    ($$ i @> '{1}' and j @> '{10}' $$)\n  ) q(query),\n  lateral execute_text_query_heap($$select string_agg((i, j)::text, ' ') from t where $$ || query) res_heap;\n"
	one, err := formatter.FormatOnce(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if two, _ := formatter.FormatOnce(one, c); two == one {
		t.Skip("no unstable example any more")
	}
	formatTwice(t, c, in)
}

// output_check: skip — a statement the layout would break keeps its line breaks but gets the token rules.
func TestOutputCheckSkipFallsBackToTokenRules(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) {
		c.OutputCheck = config.OutputCheckSkip
		c.ReservedKeywords.Case = config.CaseUpper
		c.Layout.Clauses.Break = config.BreakAlways
	})
	formatter.SetCorruptForTest(func(out string) string { return strings.ReplaceAll(out, "\nFROM", "\nFROM x,") })
	defer formatter.SetCorruptForTest(nil)
	out, diags, err := formatter.FormatWithDiagnostics("select a from t;\n", c)
	if err != nil || out != "SELECT a FROM t;\n" {
		t.Fatalf("got %q, %v", out, err)
	}
	if len(diags) != 1 || !diags[0].Warning || !strings.Contains(diags[0].Message, "line breaks left as written") {
		t.Errorf("diagnostics: %v", diags)
	}
}

// A statement no number of passes settles stays as written; the others are formatted as usual.
func TestStatementWithoutStableResultStaysAsWritten(t *testing.T) {
	c := template(t, "ai")
	c.Layout.Engine = config.EngineClassic
	fn := `create function explain_sort() returns setof text
language plpgsql as
$$
declare ln text;
begin
    for ln in
        explain (analyze, timing off, summary off, costs off, buffers off)
          select * from
          (select ten from tenk1 where ten < 100 order by ten) ss
          right join (values (1),(2),(3)) v(x) on true
    loop
        ln := regexp_replace(ln, 'Memory: \S*',  'Memory: xxx');
        return next ln;
    end loop;
end;
$$;`
	in := "SELECT 1;\n\n" + fn + "\n\nSELECT 2;\n"
	out, diags, err := formatter.FormatWithDiagnostics(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(diags) == 0 {
		t.Skip("the classic engine settles this function now")
	}
	if want := "select 1;\n" + fn + "\nselect 2;"; strings.TrimSpace(out) != want {
		t.Errorf("got:\n%s", out)
	}
	formatTwice(t, c, in)
	// the canonical engine has no trouble with it
	c.Layout.Engine = config.EngineCanonical
	if _, diags, err := formatter.FormatWithDiagnostics(in, c); err != nil || len(diags) > 0 {
		t.Errorf("canonical: %v %v", diags, err)
	}
}
