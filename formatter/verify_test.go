package formatter_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

// The output check compares the parse tree of the result with that of the input. These tests
// drive it through Format with options that rewrite tokens on purpose (they must pass) and
// through formatter.TreeDiff with texts that differ in meaning (they must be reported).

func TestTreeDiffReportsChangedMeaning(t *testing.T) {
	cfg := wsCfg(t, func(*config.Config) {})
	for name, c := range map[string]struct{ in, out string }{
		"constant":      {"select 1 from t", "select 2 from t"},
		"column":        {"select a from t", "select b from t"},
		"string":        {"select 'x\n   y'", "select 'x\n  y'"},
		"operator":      {"select a from t where x < 1", "select a from t where x > 1"},
		"statements":    {"select 1; select 2", "select 1"},
		"body constant": {"create function f() returns text language plpgsql as $$ begin return 'a'; end $$", "create function f() returns text language plpgsql as $$ begin return 'b'; end $$"},
		"body query":    {"create function f() returns int language plpgsql as $$ begin return (select a from t); end $$", "create function f() returns int language plpgsql as $$ begin return (select b from t); end $$"},
		"sql body":      {"create function f() returns int language sql as $$ select a from t $$", "create function f() returns int language sql as $$ select b from t $$"},
		"unparsable":    {"select 1", "select from from"},
	} {
		if d := formatter.TreeDiff(cfg, c.in, c.out); d == nil {
			t.Errorf("%s: a change of meaning was not found", name)
		}
	}
}

func TestTreeDiffAcceptsSpellings(t *testing.T) {
	cfg := wsCfg(t, func(c *config.Config) {
		c.OrderAsc = config.OrderAscAdd
		c.DataTypes.Form = config.TypeFormShort
	})
	for name, c := range map[string]struct{ in, out string }{
		"case and blanks":  {"select a,b from t where x=1", "SELECT a, b\nFROM t\nWHERE x = 1"},
		"comments":         {"select 1 -- a\n", "select 1"},
		"not equal":        {"select 1 where a != b", "select 1 where a <> b"},
		"as":               {"select a x from t y", "select a as x from t as y"},
		"asc":              {"select a from t order by a", "select a from t order by a asc"},
		"asc in index":     {"create index i on t (a, b desc)", "create index i on t (a asc, b desc)"},
		"types":            {"create table t (a int, b timestamp with time zone, c double precision)", "create table t (a integer, b timestamptz, c float8)"},
		"quoted":           {`select "a" from "t"`, "select a from t"},
		"body layout":      {"create function f() returns int language plpgsql as $$ begin if a then return 1; end if; return 2; end $$", "create function f() returns int language plpgsql as $$\nbegin\n  if a\n  then\n    return 1;\n  end if;\n  return 2;\nend\n$$"},
		"body type":        {"create function f() returns int language plpgsql as $$ declare x int; begin return x; end $$", "create function f() returns int language plpgsql as $$ declare x integer; begin return x; end $$"},
		"body assignment":  {"create function f() returns int language plpgsql as $$ declare x int; begin x := 1; return x; end $$", "create function f() returns int language plpgsql as $$ declare x int; begin x = 1; return x; end $$"},
		"body no language": {"create function f() returns int as $$ begin return 1; end $$", "create function f() returns int as $$\nbegin\n  return 1;\nend\n$$"},
	} {
		if d := formatter.TreeDiff(cfg, c.in, c.out); d != nil {
			t.Errorf("%s: reported as a change: %v", name, d)
		}
	}
}

// The options that change the tree on purpose are known to the check.
func TestTreeDiffKnowsOptionsThatRewrite(t *testing.T) {
	removePublic := wsCfg(t, func(c *config.Config) { c.SchemaQual = config.SchemaQualRemovePublic })
	if d := formatter.TreeDiff(removePublic, "select * from public.t join public.u using (id) where public.f(1) > 0", "select * from t join u using (id) where f(1) > 0"); d != nil {
		t.Errorf("remove_public: %v", d)
	}
	preserve := wsCfg(t, func(*config.Config) {})
	if d := formatter.TreeDiff(preserve, "select * from public.t", "select * from t"); d == nil {
		t.Error("public. removed without remove_public: not reported")
	}
	notIn := wsCfg(t, func(c *config.Config) { c.NotIn = config.NotInNotEqualsAll })
	for _, c := range []struct{ in, out string }{
		{"select 1 where a not in (1, 2)", "select 1 where a <> all (array[1, 2])"},
		{"select 1 where a not in (select b from u)", "select 1 where a <> all (select b from u)"},
	} {
		if d := formatter.TreeDiff(notIn, c.in, c.out); d != nil {
			t.Errorf("not_in: %v", d)
		}
		if d := formatter.TreeDiff(preserve, c.in, c.out); d == nil {
			t.Errorf("NOT IN rewritten without the not_in option: not reported: %s", c.in)
		}
	}
	// (a <> ALL list is not the same as a = ANY, nor is NOT IN of another expression)
	if d := formatter.TreeDiff(notIn, "select 1 where a not in (1, 2)", "select 1 where b <> all (array[1, 2])"); d == nil {
		t.Error("not_in: another expression was not reported")
	}
}

// A spelling is accepted only when the option that rewrites it is on.
func TestTreeDiffSpellingsNeedTheirOption(t *testing.T) {
	cfg := wsCfg(t, func(c *config.Config) {
		c.OrderAsc = config.OrderAscPreserve
		c.DataTypes.Form = config.TypeFormPreserve
	})
	for name, c := range map[string]struct{ in, out string }{
		"asc":      {"select a from t order by a", "select a from t order by a asc"},
		"asc idx":  {"create index i on t (a)", "create index i on t (a asc)"},
		"datetime": {"create table t (a timestamptz)", "create table t (a timestamp with time zone)"},
	} {
		if d := formatter.TreeDiff(cfg, c.in, c.out); d == nil {
			t.Errorf("%s: a rewrite without its option was not reported", name)
		}
	}
}

func TestOutputCheckOffAndDefault(t *testing.T) {
	cfg := wsCfg(t, func(*config.Config) {})
	if cfg.OutputCheck != config.OutputCheckFail {
		t.Errorf("output_check default is %q, want fail", cfg.OutputCheck)
	}
	// The error is a typed one with the statement in it.
	err := formatter.CheckOutput(cfg, "select 1; select a from t", "select 1; select b from t")
	var changed *formatter.OutputChangedError
	if !errors.As(err, &changed) || changed.Statement != 2 || !strings.Contains(changed.Snippet, "select b") && !strings.Contains(changed.Snippet, "select a") {
		t.Errorf("got %v, want an OutputChangedError for statement 2", err)
	}
	cfg.OutputCheck = config.OutputCheckOff
	if err := formatter.CheckOutput(cfg, "select 1", "select 2"); err != nil {
		t.Errorf("output_check: off still reports: %v", err)
	}
	if err := config.Validate(&config.Config{OutputCheck: "maybe"}); err == nil {
		t.Error("an unknown output_check value is accepted")
	}
}

// A statement that is formatted without a change of meaning gives no error (not even a typed nil).
func TestFormatWithCheckGivesNoError(t *testing.T) {
	cfg := wsCfg(t, func(*config.Config) {})
	for _, in := range []string{"select 1;\n", "select a,b from t where x=1;\nselect 2;\n", "do $$ begin perform 1; end $$;\n"} {
		if _, err := formatter.Format(in, cfg); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
	cfg.SyntaxErrors = config.SyntaxErrorSkip
	if _, _, err := formatter.FormatWithDiagnostics("select 1;\nselect from from;\nselect 2;\n", cfg); err != nil {
		t.Errorf("skip mode: %v", err)
	}
}

// output_check: skip leaves the statement whose result would have another tree as written, formats
// the others and reports the first as a warning.
func TestOutputCheckSkipLeavesOnlyTheBadStatement(t *testing.T) {
	t.Cleanup(func() { formatter.SetCorruptForTest(nil) })
	formatter.SetCorruptForTest(func(out string) string { return strings.ReplaceAll(out, "'bad'", "'worse'") })
	cfg := wsCfg(t, func(c *config.Config) { c.OutputCheck = config.OutputCheckSkip })
	in := "select  1 ;\nselect   'bad'  from t ;\nselect  2 ;\n"
	out, diags, err := formatter.FormatWithDiagnostics(in, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if want := "SELECT  1 ;\nselect   'bad'  from t ;\nSELECT  2 ;\n"; out != want {
		t.Errorf("got %q want %q", out, want)
	}
	if len(diags) != 1 || !diags[0].Warning || diags[0].Line != 2 || diags[0].Col != 1 || !strings.Contains(diags[0].Message, "left as written") {
		t.Errorf("diagnostics: %+v", diags)
	}
	// Format itself gives the text (the warning is for FormatWithDiagnostics)
	if got, err := formatter.Format(in, cfg); err != nil || got != out {
		t.Errorf("Format: %q, %v", got, err)
	}
	// fail refuses the whole script, off does not look
	cfg.OutputCheck = config.OutputCheckFail
	var changed *formatter.OutputChangedError
	if _, err := formatter.Format(in, cfg); !errors.As(err, &changed) {
		t.Errorf("fail: got %v", err)
	}
	cfg.OutputCheck = config.OutputCheckOff
	if got, err := formatter.Format(in, cfg); err != nil || !strings.Contains(got, "'bad'") {
		t.Errorf("off: %q, %v", got, err)
	}
}

// With syntax_errors: skip as well, the syntax error and the warning both come, in the order of the text.
func TestOutputCheckSkipWithSyntaxErrorsSkip(t *testing.T) {
	t.Cleanup(func() { formatter.SetCorruptForTest(nil) })
	formatter.SetCorruptForTest(func(out string) string { return strings.ReplaceAll(out, "'bad'", "'worse'") })
	cfg := wsCfg(t, func(c *config.Config) {
		c.OutputCheck = config.OutputCheckSkip
		c.SyntaxErrors = config.SyntaxErrorSkip
	})
	in := "select 'bad';\nselect from from;\nselect 2;\n"
	out, diags, err := formatter.FormatWithDiagnostics(in, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if want := "select 'bad';\nselect from from;\nSELECT 2;\n"; out != want {
		t.Errorf("got %q want %q", out, want)
	}
	if len(diags) != 2 || !diags[0].Warning || diags[1].Warning || diags[0].Line != 1 || diags[1].Line != 2 {
		t.Errorf("diagnostics: %+v", diags)
	}
	// and with syntax_errors: fail the warning alone is no failure
	cfg.SyntaxErrors = config.SyntaxErrorFail
	if _, err := formatter.Format("select 'bad';\nselect 2;\n", cfg); err != nil {
		t.Errorf("a warning made Format fail: %v", err)
	}
}

func TestOutputCheckSkipInRangeFormatting(t *testing.T) {
	t.Cleanup(func() { formatter.SetCorruptForTest(nil) })
	formatter.SetCorruptForTest(func(out string) string { return strings.ReplaceAll(out, "'bad'", "'worse'") })
	cfg := wsCfg(t, func(c *config.Config) { c.OutputCheck = config.OutputCheckSkip })
	out, diags, err := formatter.FormatRange("select  1;\nselect  'bad';\nselect  3;\n", cfg, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := "SELECT  1;\nselect  'bad';\nselect  3;\n"; out != want {
		t.Errorf("got %q want %q", out, want)
	}
	if len(diags) != 1 || !diags[0].Warning || diags[0].Line != 2 {
		t.Errorf("diagnostics: %+v", diags)
	}
}
