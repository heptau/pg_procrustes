package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// A sign or an inheritance star is no binary operator: the parse tree says which + - * are.
// treeArithCfg is the reference config with everything but the arithmetic spacing left as written.
func treeArithCfg(t *testing.T, mode config.ArithmeticSpacingMode) *config.Config {
	t.Helper()
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.ReservedKeywords.Case, cfg.Keywords.Case, cfg.DataTypes.Case = config.CasePreserve, config.CasePreserve, config.CasePreserve
	cfg.DataTypes.Form = config.TypeFormPreserve
	cfg.Aliases.As = config.AliasAsPreserve
	cfg.Layout = config.DefaultLayout()
	cfg.ArithmeticSpacing = mode
	return cfg
}

func TestArithmeticSpacingKnowsSignsFromTheTree(t *testing.T) {
	for _, mode := range []config.ArithmeticSpacingMode{config.ArithmeticSpacingNormalize, config.ArithmeticSpacingCompact} {
		cfg := treeArithCfg(t, mode)
		in := "FETCH ABSOLUTE -1 c;\nALTER TABLE t ALTER b SET STATISTICS -1;\nSET LOCAL TIME ZONE -8;\nSELECT * FROM b_star* x;\n"
		got, err := formatter.Format(in, cfg)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if got != in {
			t.Errorf("%s: a sign or a star was taken for an operator:\n%s", mode, got)
		}
	}
	cfg := treeArithCfg(t, config.ArithmeticSpacingNormalize)
	got, err := formatter.Format("select a+1, -2, b*c, a - -1 from t;\n", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if want := "select a + 1, -2, b * c, a - -1 from t;\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// The same inside a PL/pgSQL body: the statements of it whose tree was read know their signs.
func TestArithmeticSpacingKnowsSignsInPLpgSQLBody(t *testing.T) {
	cfg := treeArithCfg(t, config.ArithmeticSpacingNormalize)
	in := "do $$\nbegin\n  alter table t alter b set statistics -1;\n  create sequence s minvalue -5 increment -1;\n  select * from b_star* x;\n  perform a+1, b*c;\nend\n$$;\n"
	got, err := formatter.Format(in, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"set statistics -1;", "minvalue -5 increment -1;", "from b_star* x;", "PERFORM a + 1, b * c;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}
