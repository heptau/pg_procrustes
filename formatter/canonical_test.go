package formatter_test

import (
	"os"
	"path/filepath"
	"strconv"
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
		{"names of several CTEs start their lines", "postgresql",
			"with a as (select column_one, column_two from table_one where column_one > 100000), b as (select 1) select * from a, b;",
			"WITH a AS (\n    SELECT column_one, column_two\n    FROM table_one\n    WHERE column_one > 100000\n),\nb AS (SELECT 1)\nSELECT *\nFROM a, b;\n"},
		{"a single name in parentheses stays there, long constraints are broken into parts", "postgresql",
			"create table some_schema.t (id int, constraint fk_some_long_constraint_name foreign key (id) references some_schema.other_table (id_other_table));",
			"CREATE TABLE some_schema.t (\n    id integer,\n    CONSTRAINT fk_some_long_constraint_name\n        FOREIGN KEY (id)\n        REFERENCES some_schema.other_table (id_other_table)\n);\n"},
		{"a long concatenation is broken in front of ||", "postgresql",
			"do $$ begin raise exception using message = 'a rather long message that says what went wrong id=' || quote_nullable\n(_id_of_the_thing); end; $$;",
			"DO $$\nBEGIN\n    RAISE EXCEPTION USING message = 'a rather long message that says what went wrong id='\n        || quote_nullable(_id_of_the_thing);\nEND;\n$$;\n"},
		{"INTO at the end of a query", "ai",
			"do $$ begin select a.b from t as a where a.b = 1 into x; end $$;",
			"do $$\nbegin\n  select a.b\n  from t a\n  where a.b=1\n  into x;\nend\n$$;\n"},
		{"token types behind IF EXISTS", "postgresql",
			"alter text search configuration c.x drop mapping if exists for float, int;",
			"ALTER TEXT SEARCH CONFIGURATION c.x DROP MAPPING IF EXISTS FOR float, int;\n"},
		{"INSERT INTO t AS i keeps its AS behind a comment", "ai",
			"insert into s.t /* c */ as i (a) values (1);",
			"insert into s.t /* c */ as i (a)\nvalues (1);\n"},
		{"option values keep their case", "modern",
			"create user mapping for public server s options (\"user\" 'Bob');",
			"create user mapping for public server s options (\"user\" 'Bob');\n"},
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
	c := loadYAML(t, "template: "+strconv.Quote(templatePath(t, "ai"))+"\nlayout:\n  engine: classic\n")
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
	if _, diags, err := formatter.FormatWithDiagnostics(in, template(t, "ai")); err != nil || len(diags) > 0 {
		t.Errorf("canonical: %v %v", diags, err)
	}
}

func templatePath(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs("../templates/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func loadYAML(t *testing.T, text string) *config.Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ON goes to a line of its own when the JOIN is too long, also behind a derived table.
func TestCanonicalJoinOn(t *testing.T) {
	in := "select a from orders o join customers c on c.id = o.customer_id join (select id from items where kind = 1) items on items.identifier = o.item_identifier and items.active;"
	for pos, want := range map[string]string{
		"auto":    "from orders o\njoin customers c on c.id = o.customer_id\njoin (select id from items where kind = 1) items\n  on items.identifier = o.item_identifier and items.active;",
		"inline":  "from orders o\njoin customers c on c.id = o.customer_id\njoin (select id from items where kind = 1) items on items.identifier = o.item_identifier\n  and items.active;",
		"newline": "from orders o\njoin customers c on c.id = o.customer_id\njoin (select id from items where kind = 1) items\n  on items.identifier = o.item_identifier and items.active;",
	} {
		c := loadYAML(t, "layout:\n  engine: canonical\n  line_length: 90\n  content: {join_on_position: "+pos+"}\n")
		if got := formatTwice(t, c, in); !strings.HasSuffix(got, want) {
			t.Errorf("%s: got\n%s\nwant the end\n%s", pos, got, want)
		}
	}
}

// json_build_object: a key and its value on a line; an odd number of arguments is a plain list.
func TestCanonicalKeyValuePairs(t *testing.T) {
	c := loadYAML(t, "layout:\n  engine: canonical\n  line_length: 40\n")
	for in, want := range map[string]string{
		"select jsonb_build_object('id', o.id, 'items', json_build_object('count', count(i.id), 'total', sum(i.amount)), 'at', now());": "select jsonb_build_object(\n  'id', o.id,\n  'items', json_build_object(\n    'count', count(i.id),\n    'total', sum(i.amount)\n  ),\n  'at', now()\n);",
		"select jsonb_build_object('identifier', o.id, 'something');":                                                                   "select jsonb_build_object(\n  'identifier',\n  o.id,\n  'something'\n);",
		"select jsonb_build_object('a', 1, 'b', 2);":                                                                                    "select jsonb_build_object(\n  'a', 1,\n  'b', 2\n);",
	} {
		if got := formatTwice(t, c, in); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
}

// Blank lines right inside a block go by default and stay with preserve; those between statements stay.
func TestCanonicalBlankLinesInBlocks(t *testing.T) {
	in := `do $$

declare

  a int;

begin

  a := 1;

  if a = 1 then

    a := 2;

  else

    a := 3;

  end if;

  loop

    exit;

  end loop;

exception

  when others then

    raise;

end;

$$;`
	tight := `do $$
declare
  a int;
begin
  a := 1;

  if a = 1 then
    a := 2;
  else
    a := 3;
  end if;

  loop
    exit;
  end loop;
exception
  when others then
    raise;
end;
$$;`
	if got := formatTwice(t, loadYAML(t, "layout:\n  engine: canonical\n"), in); got != tight {
		t.Errorf("default: got\n%s", got)
	}
	keep := loadYAML(t, `layout:
  engine: canonical
  dollar_quote:
    plpgsql:
      declare: {blank_line_before: preserve, blank_line_after: preserve}
      begin_body: {blank_line_before: preserve, blank_line_after: preserve}
      control_flow:
        if: {blank_line_before: preserve, blank_line_after: preserve}
        loop: {blank_line_before: preserve, blank_line_after: preserve}
`)
	want := strings.Replace(strings.Replace(in, "$$\n\ndeclare", "$$\ndeclare", 1), "end;\n\n$$", "end;\n$$", 1)
	if got := formatTwice(t, keep, in); got != want {
		t.Errorf("preserve: got\n%s", got)
	}
}
