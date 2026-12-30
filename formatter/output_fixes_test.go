package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
)

// What the output of the shipped templates looks like where it used to read badly.
func TestTemplateOutput(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"rows from", "select * from a join b using (id), rows from (f(1), g(2)) as r (x, y);",
			"SELECT *\nFROM a\nJOIN b USING (id), ROWS FROM (f(1), g(2)) AS r (x, y);"},
		{"rows as a column", "select rows from (select 1 as rows) as x;", "SELECT rows\nFROM (SELECT 1 AS rows) AS x;"},
		{"items behind a join", "select * from a join b using (id), c, some_other_table_with_long_name, and_yet_another_table_name_that_is_long;",
			"JOIN b USING (id),\n    c,\n    some_other_table_with_long_name,\n    and_yet_another"},
		{"on conflict predicate", "insert into t (a) values (1) on conflict (a) where b is not null do update set b = 1 where t.b = 2;",
			"ON CONFLICT (a) WHERE b IS NOT NULL DO UPDATE\nSET b = 1\nWHERE t.b = 2;"},
		{"default values", "insert into archive default values returning id;", "INSERT INTO archive DEFAULT VALUES\nRETURNING id;"},
		{"insert columns", "insert into very_long_table_name_for_testing (first_column_name, second_column_name, third) values (1, 2, 3);",
			"testing (\n    first_column_name,\n    second_column_name,\n    third\n)\nVALUES"},
		{"column constraints", "create table t (parent_id uuid constraint a_table_with_long_name_parent_fk references parents (id) on delete cascade, b int);",
			"    parent_id uuid\n        CONSTRAINT a_table_with_long_name_parent_fk REFERENCES parents (id)\n        ON DELETE CASCADE,\n    b integer\n"},
		{"option names", "explain (analyze, buffers) select 1; vacuum (analyze, skip_locked) t;", "EXPLAIN (ANALYZE, BUFFERS)\nSELECT 1;\nVACUUM (ANALYZE, SKIP_LOCKED) t;"},
		{"partition by hash", "create table t (id int) partition by hash (id);", ") PARTITION BY HASH (id);"},
		{"hash is a function elsewhere", "select row_number() over (partition by hash(id)), parallel from safe;", "(PARTITION BY hash(id)), parallel\nFROM safe"},
		{"copy columns", "copy t (force_null, a) to stdout with (format csv, force_quote (a));", "COPY t (force_null, a) TO STDOUT WITH (FORMAT CSV, FORCE_QUOTE (a));"},
	} {
		if got := formatTwice(t, postgresTemplate(t), tc.in+"\n"); !strings.Contains(got, tc.want) {
			t.Errorf("%s: wanted\n%s\ngot\n%s", tc.name, tc.want, got)
		}
	}
}

// Names spelled like keywords keep their case, whatever keywords.case says.
func TestObjectNamesSpelledLikeKeywords(t *testing.T) {
	for _, stmt := range []string{
		"GRANT SELECT, INSERT, UPDATE ON location TO data WITH GRANT OPTION;", "GRANT EXECUTE ON FUNCTION location(integer) TO data;",
		"CREATE TABLE data PARTITION OF location DEFAULT;", "CREATE INDEX ON t USING gin (data jsonb_ops);",
		"SELECT EXTRACT(YEAR FROM a), interval '1' DAY;", "SELECT sum(a) OVER (ROWS UNBOUNDED PRECEDING);",
		"DROP TABLE location;", "DROP FUNCTION IF EXISTS location(integer, cube), data.format(text) CASCADE;",
		"COMMENT ON TABLE location IS 'x';", "COMMENT ON TRIGGER data ON location IS 'x';", "ALTER TYPE cube RENAME TO data;",
		"CREATE SEQUENCE location;", "GRANT SELECT ON location TO admin, session;", "GRANT admin TO location;",
		"REVOKE ALL ON SCHEMA data FROM session;", "VACUUM FULL ANALYZE location, data (name);", "ANALYZE location;",
		"REINDEX INDEX CONCURRENTLY location;", "SET search_path TO data, public;", "ALTER TABLE location OWNER TO admin;",
		"ALTER ROLE admin SET search_path TO data;", "ROLLBACK TO SAVEPOINT location;", "CREATE TYPE cube;",
		"CREATE CAST (text AS cube) WITH FUNCTION cube_in(text);", "CREATE FUNCTION f() RETURNS SETOF cube LANGUAGE SQL AS 'x';",
		"COPY location (name, value) TO STDOUT;", "CREATE POLICY name ON location TO admin;",
		"DO $$\nDECLARE\n    x cube;\nBEGIN\n    x := '1'::cube;\n    DROP TABLE location;\nEND;\n$$;",
	} {
		if got := formatTwice(t, postgresTemplate(t), stmt+"\n"); got != stmt+"\n" {
			t.Errorf("wanted\n%s\ngot\n%s", stmt, got)
		}
	}
}

func TestLineLengthCountsTheSemicolon(t *testing.T) {
	// 81 columns with the semicolon
	in := "SELECT range_minus_multi(numrange(10.1, 12.2, '[)'), numrange(0.0, 120.2, '()'));\n"
	in = strings.Replace(in, "120.2", strings.Repeat("1", 81-len(in)+1+5), 1)
	for _, l := range strings.Split(formatTwice(t, postgresTemplate(t), in), "\n") {
		if len(l) > 80 {
			t.Errorf("%d columns: %s", len(l), l)
		}
	}
}

func TestOperatorClassItems(t *testing.T) {
	got := formatTwice(t, postgresTemplate(t), "create operator class cube_ops default for type cube using btree as operator 1 <, function 1 cube_cmp(cube, cube);\n")
	if !strings.Contains(got, "btree AS\n    OPERATOR 1 <,\n    FUNCTION 1 cube_cmp(cube, cube);") {
		t.Errorf("got\n%s", got)
	}
}

func TestTemplateOutputInBodies(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"rowtype", "v := 1;", "r orders%ROWTYPE;"},
		{"names in subqueries", "v := (select max(name) n from t where level = 1);", "v := (SELECT max(name) AS n FROM t WHERE level = 1);"},
		{"calls", "execute format('x', left(name, 1)); v := format('%s', 1);", "    EXECUTE format('x', left(name, 1));\n    v := format('%s', 1);"},
		{"return next", "return next; return next name;", "RETURN NEXT;\n    RETURN NEXT"},
		{"raise using", "raise exception 'no orders for the customer % found', r.customer_id using errcode = 'P0002', hint = 'x';",
			"found', r.customer_id\n        USING errcode = 'P0002', hint = 'x';"},
		{"raise using only", "raise exception using errcode = 'P0002', message = 'some long message of the function', hint = 'x';", "RAISE EXCEPTION USING errcode"},
		{"execute into using", "execute 'select count(*) from some_table_name where id = $1 and x = $2' into strict v using r.id_client, r.id;",
			"$2'\n        INTO STRICT v\n        USING r.id_client, r.id;"},
		{"for in execute", "for r in execute 'select * from some_schema.some_table_name where id = $1 and x = $2' using r.id_client loop null; end loop;",
			"$2'\n        USING r.id_client\n    LOOP\n"},
		{"returning into", "insert into t select 1 returning id into v;", "RETURNING id INTO v;"},
	} {
		in := "do $$ declare r orders%rowtype; v text; begin " + tc.in + " end $$;\n"
		if got := formatTwice(t, postgresTemplate(t), in); !strings.Contains(got, tc.want) {
			t.Errorf("%s: wanted\n%s\ngot\n%s", tc.name, tc.want, got)
		}
	}
}

func postgresTemplate(t *testing.T) *config.Config {
	t.Helper()
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return c
}
