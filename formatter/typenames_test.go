package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

func typeCfg(t *testing.T, typeCase, kwCase config.CaseRule) *config.Config {
	t.Helper()
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataTypes.Case = typeCase
	cfg.Keywords.Case = kwCase
	cfg.ReservedKeywords.Case = kwCase
	return cfg
}

// A built-in type that is no keyword of the type list (`name`, `regclass`, …) is a data type where
// the parse tree has a TypeName, and a name where it has a column.
func TestDataTypesFromParseTree(t *testing.T) {
	cfg := typeCfg(t, config.CaseLower, config.CaseUpper)
	in := "create table t (a NAME, b Regclass, c pg_catalog.NAME, d Name[]);\n" +
		"select 'x'::NAME, cast(1 as Regclass) from t;\n" +
		"create function f(a NAME) returns setof NAME language sql as 'select 1';\n"
	got, err := formatter.Format(in, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(a name, b regclass, c pg_catalog.name, d name[])", "'x'::name, CAST(1 AS regclass)", "f(a name)", "SETOF name"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if again, _ := formatter.Format(got, cfg); again != got {
		t.Errorf("not idempotent:\n%s\n--\n%s", got, again)
	}
}

func TestDataTypeCaseUpperOnlyForTypes(t *testing.T) {
	cfg := typeCfg(t, config.CaseUpper, config.CaseLower)
	got, err := formatter.Format("create table t (a name, b regclass);\nselect name, t.name from t where name = 'x';\n", cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a NAME, b REGCLASS", "select name, t.name from t where name = 'x'"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

// Types of the user, and a type named like a built-in one in another schema, keep their spelling.
func TestUserTypesKeepSpelling(t *testing.T) {
	cfg := typeCfg(t, config.CaseUpper, config.CaseLower)
	in := "create table t (a Order_Status, b myschema.Name, c Citext);\n"
	got, err := formatter.Format(in, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a Order_Status", "c Citext"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

// A built-in type named with its schema keeps its name whatever data_types.form says:
// pg_catalog.bigint does not exist, pg_catalog.int8 does.
func TestQualifiedTypeKeepsItsNameUnderTypeForm(t *testing.T) {
	for _, form := range []config.TypeForm{config.TypeFormLong, config.TypeFormShort, config.TypeFormLongNoSpace} {
		cfg := typeCfg(t, config.CaseLower, config.CaseUpper)
		cfg.DataTypes.Form = form
		in := "create function f() returns pg_catalog.int8 language sql as 'select 1';\ncreate table t (a pg_catalog.int4, b pg_catalog.varchar(3));\n"
		got, err := formatter.Format(in, cfg)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		for _, want := range []string{"pg_catalog.int8", "pg_catalog.int4", "pg_catalog.varchar(3)"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: missing %q in\n%s", form, want, got)
			}
		}
	}
}
