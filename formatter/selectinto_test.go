package formatter_test

import (
	"strings"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
)

const selectIntoBody = `create function f(_year int) returns void language plpgsql as $$
declare
  _period record;
  a int;
  b int;
begin
  SELECT INTO _period * FROM accounting.periods WHERE period = _year :: varchar;
  select into r.x, b count(*), max(y) from t where z = 1 for update;
  select into strict a 1;
  select into a (select 1 from u), case when a = 1 then 2 end from t;
  select x, y into a, b from t;
  select into a -- why
    b from t;
  insert into t select 1;
  execute 'select into a 1';
end
$$;
select a :: text, b ::int, c:: int[], e /* c */ :: int, f
  :: text from t;
`

func intoCfg(t *testing.T, into config.PLpgSQLIntoMode, cast config.CastSpacingMode) *config.Config {
	t.Helper()
	c, err := config.Load("/nonexistent/.pg_procrustes.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c.PLpgSQLInto = into
	c.CastSpacing = cast
	return c
}

func TestSelectIntoAndCastSpacingPreserveChangeNothing(t *testing.T) {
	got, err := formatter.Format(selectIntoBody, intoCfg(t, config.PLpgSQLIntoPreserve, config.CastSpacingPreserve))
	if err != nil {
		t.Fatal(err)
	}
	if got != selectIntoBody {
		t.Errorf("changed:\n%s", got)
	}
}

func TestPLpgSQLIntoAfterList(t *testing.T) {
	c := intoCfg(t, config.PLpgSQLIntoAfterList, config.CastSpacingPreserve)
	want := `create function f(_year int) returns void language plpgsql as $$
declare
  _period record;
  a int;
  b int;
begin
  SELECT * INTO _period FROM accounting.periods WHERE period = _year :: varchar;
  select count(*), max(y) into r.x, b from t where z = 1 for update;
  select 1 into strict a;
  select (select 1 from u), case when a = 1 then 2 end into a from t;
  select x, y into a, b from t;
  select into a -- why
    b from t;
  insert into t select 1;
  execute 'select into a 1';
end
$$;
select a :: text, b ::int, c:: int[], e /* c */ :: int, f
  :: text from t;
`
	got, err := formatter.Format(selectIntoBody, c)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again, _ := formatter.Format(got, c); again != got {
		t.Errorf("not idempotent:\n%s", again)
	}
}

func TestCastSpacingRemove(t *testing.T) {
	c := intoCfg(t, config.PLpgSQLIntoPreserve, config.CastSpacingRemove)
	got, err := formatter.Format(selectIntoBody, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		"period = _year::varchar;",
		"select a::text, b::int, c::int[], e /* c */ ::int, f\n  ::text from t;",
	} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in:\n%s", s, got)
		}
	}
	if again, _ := formatter.Format(got, c); again != got {
		t.Errorf("not idempotent:\n%s", again)
	}
}

// The ai template with both options: the example from a real migration.
func TestAITemplateSelectIntoAndCast(t *testing.T) {
	c, err := config.Load("../templates/ai.yaml")
	if err != nil {
		t.Fatal(err)
	}
	in := "create function f(_year int) returns void language plpgsql as $$\nBEGIN\n  SELECT INTO _period * FROM accounting.obdobia WHERE obdobie = _year :: varchar;\n  SELECT INTO _company * FROM public.vlastna_firma WHERE plati_od <= date_cz() ORDER BY plati_od DESC LIMIT 1;\nEND\n$$;\n"
	want := "create function f(_year int) returns void language plpgsql as $$\nbegin\n  select *\n  into _period\n  from accounting.obdobia\n  where obdobie=_year::varchar;\n  select *\n  into _company\n  from vlastna_firma\n  where plati_od<=date_cz()\n  order by plati_od desc\n  limit 1;\nend\n$$;"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// plpgsql_keywords covers GET [STACKED | CURRENT] DIAGNOSTICS; get / diagnostics as names stay names.
func TestGetDiagnosticsIsPLpgSQLKeyword(t *testing.T) {
	c, err := config.Load("/nonexistent/.pg_procrustes.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c.PLpgSQLKeywords.Case = config.CaseUpper
	in := "do $$\nbegin\n  get diagnostics n = row_count;\n  get stacked diagnostics n = message_text;\n  get current /* c */ diagnostics n = row_count;\n  select get, diagnostics from t;\n  n := get + diagnostics;\nend $$;\n"
	want := "do $$\nbegin\n  GET DIAGNOSTICS n = row_count;\n  GET STACKED DIAGNOSTICS n = message_text;\n  GET CURRENT /* c */ DIAGNOSTICS n = row_count;\n  select get, diagnostics from t;\n  n := get + diagnostics;\nend $$;\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The postgresql template writes the PL/pgSQL keywords upper case like the SQL ones (no `END loop`).
func TestPostgresqlTemplateUppercasesPLpgSQLKeywords(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	in := "do $$\nbegin\n  for r in select a from t loop\n    perform 1;\n  end loop;\n  raise notice 'x';\nend $$;\n"
	got, err := formatter.Format(in, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"LOOP", "END LOOP;", "PERFORM 1", "RAISE NOTICE"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

// The templates indent the items of a broken list under their keyword even when the source has the
// continuation lines at the level of the keyword (layout.content.align: indent).
func TestTemplatesIndentListUnderKeyword(t *testing.T) {
	in := "select budget_section_id, budget_item_id, budget_purpose_id, budget_instrument_id, budget_resource_id,\nnew.datum, usuma, 'ID', new.department_id, new.cislo, vd_typ, vd_kod, vd_cislo, popis, true\nfrom accounting.id_p;\n"
	for name, want := range map[string]string{
		"ai":         "select\n  budget_section_id,\n  budget_item_id,",
		"modern":     "select\n  budget_section_id\n, budget_item_id",
		"postgresql": "SELECT budget_section_id,\n    budget_item_id,",
	} {
		c, err := config.Load("../templates/" + name + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		got, err := formatter.Format(in, c)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, want) {
			t.Errorf("%s: missing %q in:\n%s", name, want, got)
		}
	}
}

// A line break beside "::" was joined to a blank by the layout, which only the next run removed.
func TestCastSpacingRemoveLineBreakWithLayout(t *testing.T) {
	c, err := config.Load("../templates/postgresql.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"seleCt(0\n::A)":   "SELECT (0::A);\n",
		"select a::\nint;": "SELECT a::integer;\n",
	} {
		if got := formatTwice(t, c, in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
