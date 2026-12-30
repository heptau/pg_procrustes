package sweep_test

import (
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/heptau/pg_procrustes/config"
	"github.com/heptau/pg_procrustes/formatter"
	"github.com/heptau/pg_procrustes/internal/sweep"
)

// No layout option is there for nothing: any two values of it give another text for some statement of the
// corpus. The options and their values are those the Config Builder offers.
func TestEveryLayoutValueHasAnEffect(t *testing.T) {
	raw, err := os.ReadFile("../../docs/config-builder-options.js")
	if err != nil {
		t.Fatal(err)
	}
	_, text, _ := strings.Cut(string(raw), "window.CB_OPTIONS = ")
	var data struct {
		Groups []struct {
			Opts []struct {
				Key    string
				Values [][]string
			}
		}
	}
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimSpace(text), ";")), &data); err != nil {
		t.Fatal(err)
	}
	// what the option is tried with: as much broken as possible, and as the line length asks for
	bases := []sweep.Assignment{
		{"layout.clauses.break": "always", "layout.content.break": "always", "layout.subquery.break": "always"},
		{"layout.line_length": 60},
		{"layout.line_length": 100},
		{"layout.clauses.break": "never", "layout.content.break": "always"},
	}
	extra := strings.Split(effectStatements, "\n\n")
	stmts := append(extra, corpus(t)...)
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for _, g := range data.Groups {
		for _, o := range g.Opts {
			if !strings.HasPrefix(o.Key, "layout.") || o.Key == "layout.mode" || len(o.Values) < 2 {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				same := map[[2]string]bool{}
				for i, a := range o.Values {
					for _, b := range o.Values[:i] {
						same[[2]string{b[0], a[0]}] = true
					}
				}
				for _, base := range bases {
					cfgs := map[string]*config.Config{}
					for _, v := range o.Values {
						as := sweep.Assignment{o.Key: v[0]}
						for k, x := range base {
							if k != o.Key {
								as[k] = x
							}
						}
						c, err := as.Config()
						if err != nil {
							t.Errorf("%s: %s: %v", o.Key, v[0], err)
							return
						}
						cfgs[v[0]] = c
					}
					for _, st := range stmts {
						for _, in := range sweep.Variants(st) {
							if len(same) == 0 {
								return
							}
							out := map[string]string{}
							for v, c := range cfgs {
								out[v], _ = formatter.FormatOnce(in, c)
							}
							for p := range same {
								if out[p[0]] != out[p[1]] {
									delete(same, p)
								}
							}
						}
					}
				}
				for p := range same {
					t.Errorf("%s: %s and %s give the same text", o.Key, p[0], p[1])
				}
			}()
		}
	}
	wg.Wait()
}

// Statements with what the options are about, so that the corpus is searched for the rest only.
const effectStatements = `select a from t join u on a = b group by a order by a

select a from t window w as (order by a) limit 1 offset 2

update t set a = 1 returning a

with a as (select 1) merge into t using a on b = c when matched then delete;

with a as (select 1), b as (select 2) select a, b as c, sum(d) over w as e from t join u on t.a = u.a and t.b = u.b and t.cccccccccccccc = u.ccccccccccccccc where a = 1 and b = 2 group by a, b having c > 1 and d > 2 window w as (partition by a), w2 as (order by b) order by a, b limit 1 offset 2

insert into t (a, b) values (1, 2), (3, 4) on conflict (a) do update set a = 1, bb = 2 where t.b = 1 returning a, b

select a from t union all select b from u

create view v (a, b) as select 1, 2

create type e as enum ('a', 'b')

create type c as (a int, b text)

alter table t add constraint k foreign key (a) references u (a) on delete cascade, add b int

insert into t with a as (select 1) select * from a

with a as (select 1) merge into t using a on t.a = a.a when matched then delete

merge into t using u on some_long_name_0 = 0 and some_long_name_1 = 1 and some_long_name_2 = 2 and some_long_name_3 = 3 and some_long_name_4 = 4 when matched then update set a = 1 when not matched then do nothing

select a from t group by some_long_name_0, some_long_name_1, some_long_name_2, some_long_name_3, some_long_name_4, some_long_name_5 having some_long_name_0 = 0 and some_long_name_1 = 1 and some_long_name_2 = 2 and some_long_name_3 = 3 and some_long_name_4 = 4

select a from t window w as (partition by some_long_name_1 order by some_long_name_2), w2 as (partition by some_long_name_3)

update t set some_long_name_0 = 0, some_long_name_1 = 1, some_long_name_2 = 2, some_long_name_3 = 3, some_long_name_4 = 4 returning some_long_name_0, some_long_name_1, some_long_name_2, some_long_name_3, some_long_name_4, some_long_name_5

create sequence some_long_name_1 increment by 1 minvalue 1 maxvalue 1000 start with 1 cache 1

create type some_long_name_1 as enum ('some_long_name_1', 'some_long_name_2', 'some_long_name_3')

create view v (some_long_name_0, some_long_name_1, some_long_name_2, some_long_name_3, some_long_name_4, some_long_name_5) as select 1

drop table some_long_name_0, some_long_name_1, some_long_name_2, some_long_name_3, some_long_name_4, some_long_name_5 cascade`
