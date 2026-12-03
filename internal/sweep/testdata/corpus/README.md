Statements for the option sweep, chosen by `scripts/corpus_select.go` (`make corpus-select`) as the smallest set that reaches the same formatter code as the whole sources:

- `golden.sql` — inputs of `formatter/testdata`
- `pg_regress.sql`, `pg_contrib.sql`, `pg_pl.sql` — statements of the PostgreSQL source tree (`src/test`, `contrib`, `src/pl`), © PostgreSQL Global Development Group, PostgreSQL License

Add other sources only if they hold no customer data.
