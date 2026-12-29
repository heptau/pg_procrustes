package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

func TestPsqlVariables(t *testing.T) {
	in := "\\set tbl orders\n" +
		"select A, :'Label' from :schema.:\"Tbl\" where b = :v and c = :V and d::int = 1 limit :n;\n" +
		"select ':no', \":no\", $$:no$$, x[1:n], array[:v] /* :no */ from t; -- :no\n"
	for _, tmpl := range []string{"postgresql", "ai", "modern"} {
		c, err := config.Load("../templates/" + tmpl + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		got := formatTwice(t, c, in)
		for _, s := range []string{":'Label'", ":schema.", `:"Tbl"`, ":v", ":V", ":n", "':no'", "$$:no$$", "/* :no */", "-- :no"} {
			if !strings.Contains(got, s) {
				t.Errorf("%s: missing %q in:\n%s", tmpl, s, got)
			}
		}
		if strings.ContainsAny(got, "ǂǁǀ") {
			t.Errorf("%s: a stand-in was left in:\n%s", tmpl, got)
		}
	}
}

func TestPsqlVariablesErrorPosition(t *testing.T) {
	c := wsCfg(t, func(*config.Config) {})
	_, err := formatter.Format("select :a, :bb from from;\n", c)
	errs, ok := err.(formatter.SyntaxErrors)
	if !ok || len(errs) != 1 {
		t.Fatalf("got %v", err)
	}
	if errs[0].Offset != 20 || errs[0].Col != 21 {
		t.Errorf("offset %d, column %d", errs[0].Offset, errs[0].Col)
	}
}

func TestPsqlVariablesInRange(t *testing.T) {
	c := wsCfg(t, func(c *config.Config) { c.ReservedKeywords.Case = config.CaseUpper })
	got, _, err := formatter.FormatRange("select :a from t;\nselect :b from t;\n", c, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := "select :a from t;\nSELECT :b FROM t;\n"; got != want {
		t.Errorf("got %q", got)
	}
}

// A variable can stand for any piece of SQL: no AS in front of it, and the tests of psql and
// operators that end in other characters are variables too.
func TestPsqlVariableIsNoAlias(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"select * from t :lim;\n":                            "t :lim",
		"select 'a' :x;\n":                                   "'a' :x",
		"select * from :tbl :alias where :cond;\n":           ":tbl :alias",
		"select :{?foo} as x;\n":                             ":{?foo} AS x",
		"select * from t where a = :a or b=@:b;\n":           ":b",
		"select 1 :\"name\";\n":                              "AS :\"name\"",
		"create statistics s on cast(a as int), b from t;\n": "CAST",
		"select xmlpi(name int, 'x');\n":                     "NAME int",
	} {
		if got := formatTwice(t, c, in); !strings.Contains(got, want) {
			t.Errorf("%q: got %q, want %q in it", in, got, want)
		}
	}
}
