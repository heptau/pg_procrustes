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

// Words that are keywords only in one place of the grammar, and the same words as names.
func TestContextWords(t *testing.T) {
	for _, stmt := range []string{
		"CREATE ROLE r LOGIN SUPERUSER NOCREATEDB;", "ALTER USER u WITH NOLOGIN NOSUPERUSER;", "CREATE ROLE login;",
		"ALTER ROLE login SET search_path TO login;", "COMMENT ON ROLE login IS 'x';",
		"GRANT USAGE ON SCHEMA s TO x;", "GRANT CONNECT, TEMPORARY ON DATABASE d TO x;", "GRANT usage TO login;",
		"REVOKE ADMIN OPTION FOR a FROM b;", "GRANT a TO c WITH ADMIN OPTION, INHERIT FALSE;",
		"CREATE DATABASE d WITH CONNECTION LIMIT -1 OWNER template;", "ALTER DATABASE owner OWNER TO x;",
		"CREATE USER MAPPING FOR public SERVER s OPTIONS (user 'x', password 'y');",
		"ALTER USER MAPPING FOR CURRENT_USER SERVER s OPTIONS (SET user 'b', DROP type);",
		"SELECT rollup(1), usage, epoch, login, minvalue\nFROM maintain\nGROUP BY ROLLUP (a, b), CUBE (c);",
		"SELECT EXTRACT(EPOCH FROM epoch), epoch(x), path '(1,1)';",
		"SELECT x IS NOT JSON SCALAR, y IS JSON OBJECT WITH UNIQUE KEYS;",
		"SELECT *\nFROM JSON_TABLE(a, '$' COLUMNS (path text PATH '$.path')) AS j;",
		"CREATE TABLE q PARTITION OF w FOR VALUES FROM (MINVALUE, 1) TO (1, MAXVALUE);",
		"CREATE TABLE storage (\n    storage main,\n    a text STORAGE MAIN,\n    minvalue integer CHECK (minvalue > 1)\n);",
		"CREATE TYPE base (INPUT = a, OUTPUT = b, PASSEDBYVALUE);", "CREATE TYPE tt AS (login text, input integer);",
		"CREATE COLLATION c (PROVIDER = icu, LOCALE = 'cs');", "CREATE TEXT SEARCH CONFIGURATION c (COPY = simple);",
		"ALTER DOMAIN d ADD CONSTRAINT c CHECK (VALUE <> '');", "ALTER TABLE t ENABLE REPLICA TRIGGER tr;",
		"SHOW TIME ZONE;", "SET XML OPTION DOCUMENT;", "SELECT interval '1' DAY TO SECOND(3), a OPERATOR(pg_catalog.+) b;",
		"DO $$\nDECLARE\n    constant integer;\n    alias CONSTANT text := 'x';\n    z ALIAS FOR a;\nBEGIN\n    constant := 1;\n" +
			"    SELECT a INTO x FROM t GROUP BY ROLLUP (a);\n    GRANT USAGE ON SCHEMA s TO x;\nEND;\n$$;",
	} {
		c := postgresTemplate(t)
		if got := formatTwice(t, c, strings.ToLower(stmt)+"\n"); !strings.Contains(stmt, "INTO") && got != stmt+"\n" {
			t.Errorf("wanted\n%s\ngot\n%s", stmt, got)
		} else if strings.Contains(stmt, "INTO") && (!strings.Contains(got, "ROLLUP (a)") || !strings.Contains(got, "GRANT USAGE") || !strings.Contains(got, " constant := 1")) {
			t.Errorf("body:\n%s", got)
		}
	}
}

func TestUtilityStatementLayout(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"rule", "create rule r as on update to some_view do instead (update aaa set x = new.x where id = old.id; insert into b (a) values (new.a));",
			"DO INSTEAD (\n    UPDATE aaa\n    SET x = new.x\n    WHERE id = old.id;\n    INSERT INTO b (a)\n    VALUES (new.a)\n);"},
		{"role", "create role application_reader with login password 'x' connection limit 5 in role aaaaaaaaaa, bbbbbbbbbb admin c;",
			"WITH\n    LOGIN\n    PASSWORD 'x'\n    CONNECTION LIMIT 5\n    IN ROLE aaaaaaaaaa, bbbbbbbbbb\n    ADMIN c;"},
		{"server", "create server if not exists s type 't' foreign data wrapper w options (host 'some.host', port '5432');",
			"s\n    TYPE 't'\n    FOREIGN DATA WRAPPER w\n    OPTIONS (host 'some.host', port '5432');"},
		{"schema elements", "create schema s authorization x create table a (b int) create view v as select 1;",
			"AUTHORIZATION x\n    CREATE TABLE a (\n        b integer\n    )\n    CREATE VIEW v AS\n    SELECT 1;"},
		{"domain", "create domain d as text collate \"C\" default 'x' constraint c1 not null constraint a_long_name check (value ~ '^a');",
			"    CONSTRAINT c1 NOT NULL\n    CONSTRAINT a_long_name CHECK"},
		{"attributes", "alter type c add attribute ddddddddd int cascade, drop attribute if exists aaaaaaaaa, alter attribute b type text;",
			"c\n    ADD ATTRIBUTE ddddddddd integer CASCADE,\n    DROP ATTRIBUTE IF EXISTS aaaaaaaaa,\n    ALTER"},
		{"for read only", "select a from t for read only;", "FROM t\nFOR READ ONLY;"},
		{"identity", "create table t (id bigint generated always as identity (start with 10 increment by 2) primary key);",
			"IDENTITY (START WITH 10 INCREMENT BY 2)\n        PRIMARY KEY"},
		{"operand is a query", "update accounts set balance = balance - (select sum(amount) from transactions t where t.account_id = accounts.id);",
			"balance - (\n    SELECT"},
	} {
		if got := formatTwice(t, postgresTemplate(t), tc.in+"\n"); !strings.Contains(got, tc.want) {
			t.Errorf("%s: wanted\n%s\ngot\n%s", tc.name, tc.want, got)
		}
	}
	c := wsCfg(t, func(c *config.Config) { c.OperatorSpacing = config.OperatorSpacingCompact })
	in := "create operator class o for type int using btree as operator 1 <, operator 2 <= for search;\n"
	if got := formatTwice(t, c, in); !strings.Contains(got, "1 <, ") || !strings.Contains(strings.ToLower(got), "2 <= for") {
		t.Errorf("operator class: %s", got)
	}
}

// The alias of JOIN … USING (…) AS x needs its AS, also when a join in parentheses has the same alias.
func TestJoinUsingAlias(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) { c.Aliases.As = config.AliasAsRemove })
	got := formatTwice(t, c, "select * from (a join b using (i)) as x; select * from a join b using (i) as x;\nselect * from (a join b using (i)) as x join (c join d using (i) as x) on true;\n")
	if !strings.Contains(got, "(i)) x;") || strings.Count(strings.ToLower(got), "(i) as x") != 2 {
		t.Error(got)
	}
}

// Statements that ran over the line although they have places to break at.
func TestLongStatementsAreBroken(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"add column", "alter table orders add column customer_reference_number text not null default 'unknown' references customers (reference_number) on delete cascade;",
			"    ADD COLUMN customer_reference_number text NOT NULL DEFAULT 'unknown'\n        REFERENCES customers (reference_number) ON DELETE CASCADE;"},
		{"commented column", "create table t (a int not null -- first\ndefault 5, b text);", "    a integer NOT NULL -- first\n        DEFAULT 5,\n"},
		{"foreign table", "alter foreign table ft add column a int, drop column b;", "ft\n    ADD COLUMN a integer,\n    DROP COLUMN b;"},
		{"merge", "merge into m using n on m.a = n.a when matched then update set peaktemp = greatest(m.peaktemp, n.peaktemp), unitsales_total = 100 when not matched then insert (city_id, logdate, peaktemp, unitsales) values (city_id, logdate, peaktemp, unitsales);",
			"    UPDATE SET\n        peaktemp = GREATEST(m.peaktemp, n.peaktemp),\n        unitsales_total = 100\nWHEN NOT MATCHED THEN\n    INSERT (city_id, logdate, peaktemp, unitsales)\n    VALUES (city_id, logdate, peaktemp, unitsales);"},
		{"joins in parentheses", "select * from (int8_tbl t1 join int8_tbl t2 on t1.q1 = t2.q1 left join int8_tbl t3 on t2.q2 = t3.q2) j;",
			"FROM (\n    int8_tbl AS t1\n    JOIN int8_tbl AS t2 ON t1.q1 = t2.q1\n    LEFT JOIN int8_tbl AS t3 ON t2.q2 = t3.q2\n) AS j;"},
		{"nested alias", "select * from ((select a from b) s join t on s.a = t.a);", "((SELECT a FROM b) AS s JOIN"},
		{"JOIN of an operator", "create operator <= (procedure = isnle, leftarg = ismn13, rightarg = ismn, restrict = scalarlesel, join = scalarlejoinsel);",
			"    LEFTARG = ismn13,\n    RIGHTARG = ismn,\n    RESTRICT = scalarlesel,\n    JOIN = scalarlejoinsel\n"},
		{"comment", "comment on column some_schema.some_table_name.some_column_name is 'some comment text';", "some_column_name\n    IS 'some comment text';"},
		{"partition by", "select sum(x) over (partition by aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa, bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb order by c) from t;",
			"PARTITION BY aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa,\n        bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n    ORDER BY c"},
		{"frame", "select count(*) over (order by x range between '1 year 2 months'::interval preceding and '1 year 2 months'::interval following) from t;",
			"RANGE BETWEEN '1 year 2 months'::interval PRECEDING\n        AND '1 year"},
		{"one-line body", "create function f(a int) returns boolean language internal strict immutable parallel safe as $$int4eq_long_name$$;", "f(a integer)\nRETURNS boolean\nLANGUAGE internal\n"},
		{"rule", "create rule rules_foorule_with_long_name as on insert to rules_foo where f1 < 100 and f2 > 5 do instead nothing;",
			"rules_foo\n    WHERE f1 < 100 AND f2 > 5\n    DO INSTEAD NOTHING;"},
		{"drop trigger", "drop trigger if exists tr_tabconfigvalues_lastchange_with_long_name on some_schema.tab_config_values;", "long_name\n    ON some_schema"},
		{"alter owner", "alter sequence some_schema.a_sequence_with_a_long_name_id_seq owner to some_application_owner_role;", "id_seq\n    OWNER TO"},
		{"subscription", "alter subscription regress_testsub6 set publication some_publication_name, another_publication with (refresh = false);",
			"sub6\n    SET PUBLICATION some_publication_name, another_publication\n    WITH (refresh = FALSE);"},
		{"xmltable", "select * from xmltable('/rows/row' passing data_with_long_name columns id int path '@id', name text path 'name' not null);",
			"XMLTABLE(\n    '/rows/row' PASSING data_with_long_name\n    COLUMNS\n        id integer PATH '@id',\n        name text PATH 'name' NOT NULL\n);"},
		{"in a schema", "create schema s create table t (a int) partition by list (a);", ") PARTITION BY LIST (a);"},
		{"format json", "explain (format json) select json_array(x format json);", "EXPLAIN (FORMAT JSON)\nSELECT JSON_ARRAY(x FORMAT JSON);"},
	} {
		if got := formatTwice(t, postgresTemplate(t), tc.in+"\n"); !strings.Contains(got, tc.want) {
			t.Errorf("%s: wanted\n%s\ngot\n%s", tc.name, tc.want, got)
		}
	}
}

// A parenthesis behind a comment stands at the indent of its closing one, its content one level deeper.
func TestParenthesisBehindComment(t *testing.T) {
	for in, want := range map[string]string{
		"create temporary table t -- why\n(a text, b int);": "t -- why\n(\n    a text,\n    b integer\n);",
		"insert -- why\ninto some_table_name (aaaaaaaaaaaaaaaaaaaaaaa, bbbbbbbbbbbbbbbbbbbbbbbbbbbb, cccccccccccccccc) values (1, 2, 3);":                                   "INSERT -- why\n    INTO some_table_name (\n        aaaaaaaaaaaaaaaaaaaaaaa,\n        bbbbbbbbbbbbbbbbbbbbbbbbbbbb,\n        cccccccccccccccc\n    )",
		"select 1 from a where a = 1 and not exists -- no duplicates\n(select from b where b.x = a.x and b.yyyyyyyyyyyyyyyyyyyyy = a.yyyyyyyyyyyyyyyyyyyyy and b.z = a.z);": "duplicates\n    (\n        SELECT\n        FROM b\n        WHERE b.x = a.x\n            AND b.yyyyyyyyyyyyyyyyyyyyy = a.yyyyyyyyyyyyyyyyyyyyy\n            AND b.z = a.z\n    );",
	} {
		if got := formatTwice(t, postgresTemplate(t), in+"\n"); !strings.Contains(got, want) {
			t.Errorf("wanted\n%s\ngot\n%s", want, got)
		}
	}
}

// The tables of VACUUM, ANALYZE and publications are tables, not function calls.
func TestTablesOfUtilityStatements(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) { c.Tables.Case = config.CaseUpper })
	for in, want := range map[string]string{
		"analyze a (x), b (y), s.c (z);":                    "A (x), B (y), s.C (z)",
		"create publication p for table a (x), only b (y);": "A (x), ONLY B (y)",
	} {
		if got := formatTwice(t, c, in+"\n"); !strings.Contains(got, want) {
			t.Errorf("wanted %s, got %s", want, got)
		}
	}
}

func TestColumnListIsNoCall(t *testing.T) {
	for in, want := range map[string]string{
		"analyze a (x), b (y);":                          "ANALYZE a (x), b (y);",
		"create publication p for table a (x), s.b (y);": "a (x), s.b (y);",
		"with a (x) as (select 1), b (y) as not materialized (select 2) select f (x), g (y) from a, b;": "b (y) AS NOT",
		"select f (x), g (y) from h (1) as i(j int), k (2) as l(m int);":                                "k(2) AS l(m integer)",
	} {
		if got := formatTwice(t, postgresTemplate(t), in+"\n"); !strings.Contains(got, want) {
			t.Errorf("wanted %s, got %s", want, got)
		}
	}
}

func TestTableFunctionAlias(t *testing.T) {
	in := "select * from json_table(jsonb '{}', '$' columns (a int path '$.a')) sub, xmltable('/a' passing x columns id int) xt;\n"
	got := formatTwice(t, postgresTemplate(t), in)
	if !strings.Contains(got, ") AS sub") || !strings.Contains(got, ") AS xt") {
		t.Error(got)
	}
	c := wsCfg(t, func(c *config.Config) { c.Aliases.As = config.AliasAsRemove })
	got = formatTwice(t, c, "select * from json_table(j, '$' passing (1) as jt, 2 as x columns (a int)) as jt, xmltable(xmlnamespaces(('a') as x), '/a' passing y columns id int) as x;\n")
	got = strings.ToLower(got)
	if !strings.Contains(got, "(1) as jt, 2 as x") || !strings.Contains(got, "('a') as x") || !strings.Contains(got, ")) jt") || !strings.HasSuffix(got, ") x;\n") {
		t.Error(got)
	}
}

// Items that are always broken put the clauses on lines of their own, although the statement is short.
func TestAlwaysBrokenItemsBreakClauses(t *testing.T) {
	c := wsCfg(t, formatLayout)
	c.Layout.Content.SelectList.Break = config.BreakAlways
	c.Layout.Content.WhereConds.Break = config.BreakAlways
	for in, want := range map[string]string{
		"select a, b from t where x = 1 and y = 2;":                         "SELECT\n   a,\n   b\nFROM t\nWHERE\n   x = 1\n   AND y = 2;\n",
		"update t set a = 1 where x = 1;":                                   "UPDATE t\nSET a = 1\nWHERE\n   x = 1;\n",
		"values (1), (2);":                                                  "VALUES (1), (2);\n",
		"create view v as select a from t;":                                 "CREATE VIEW v AS\nSELECT\n   a\nFROM t;\n",
		"do $$ begin return query select a from t; end $$;":                 "   RETURN QUERY\n      SELECT\n         a\n      FROM t;\n",
		"do $$ begin for r in select a from t loop null; end loop; end $$;": "   FOR r IN\n      SELECT\n         a\n      FROM t\n   LOOP\n",
	} {
		if got := formatTwice(t, c, in+"\n"); !strings.Contains(strings.ToLower(got), strings.ToLower(want)) {
			t.Errorf("wanted\n%s\ngot\n%s", want, got)
		}
	}
}
