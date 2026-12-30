# AGENTS.md — pg_procrustes

Context for AI agents working on this codebase.

## What this project is

A PostgreSQL SQL formatter in Go. It reads `.sql` files (or stdin), applies style rules from `.pg_procrustes.yaml`, and writes normalized SQL back. It has two layers:

1. **Token rules** (`formatter/`) — keyword and identifier casing, spelling (types, operators, casts), blanks inside a line. They always run.
2. **Layout** (`internal/canon/`) — line breaks and indents, DDL, CASE, PL/pgSQL blocks. Runs only with `layout.mode: format` (used by the templates); with `layout.mode: preserve` (the default) line breaks and indents stay as written.

With `mode: format` a statement goes through three steps (`formatter/canonical.go`):

1. `canon.Flatten` takes the line breaks out of the input (comments keep their place relative to the code),
2. the token rules run (`formatParsed`),
3. `canon.Layout` decides the gap before every token — nothing, a blank, or a line break and an indent — from the tokens and the config alone.

The tokens are never edited in step 3 (`printer.emit` is the only place code is written), so it cannot break SQL, and nothing in it may look at a line break of the input (`tok.nl` counts only for comments and between statements). `TestFormatIgnoresInputLayout` (`internal/sweep`) checks that differently typed SQL gives the same text.

Up to 0.7.1 there was another engine (`internal/layout`, plus PL/pgSQL restructuring in `formatter.go`) that edited the line breaks of the input option by option. It was removed because that never became stable; do not bring back an option that keeps or changes *part* of the layout of the input.

There are two safety nets. `formatter/settle.go`: `formatDiagnostics` repeats a pass (`formatOnce`) until its text does not change any more, so an unstable rule cannot reach the user; tests that look for one use `FormatOnce`. `rescueChunk` (`output_check: skip`): a statement whose tree changed gets the token rules without the layout, and stays as written only when that fails too.

## Key files

| File | Purpose |
|---|---|
| `config/config.go` | All config structs, defaults (`defaultConfig`, `defaultLayout`), `Validate()` |
| `config/layoutmode.go` | What `layout.mode` means for the options: `formatDefaults` (options outside `layout` that refuse `preserve` with `mode: format`, and their default there), `removedOptions` (options of earlier versions, with the message for the user), `checkLayoutSection` (layout options without a `mode` are an error). The Config Builder gets the table through `make builder-templates` |
| `formatter/formatter.go` | The token rules: `formatTolerant()`/`formatParsed()` (the token loop), AST pre-scan (`collectASTPositions`, `walkNode`, `walkSetTargetList`, `resolveOnConflictCols`), token classification (`classify()` plus the overrides in the token loop), operator / cast / paren spacing (`processGap`), dollar-quoted bodies (`formatDollarQuoted`, token rules only), `finishWholeText` |
| `formatter/syntax.go` | `Format()` / `FormatWithDiagnostics()` entry points: syntax check, `syntax_errors` policy (fail/skip/ignore), statement chunking, `SyntaxErrors` |
| `formatter/typenames.go` | Data types from the tree: `collectTypeNames` records every `TypeName` node (`pos.typeLocs`), `resolveTypes` turns the locations into tokens (`pos.types`) when the name is built in (`builtinTypeNames`, `dataTypeNames`); the classifier gives them `classDataType`. User types are not touched. Add a built-in type here when `data_types.case` misses it |
| `formatter/verify.go` | `output_check`: after formatting, `treeDiff` compares the normalized parse trees (`ParseToJSON`, positions dropped; function bodies through `ParsePlPgSqlToJSON`, queries in them as trees) of input and result and `Format` returns `*OutputChangedError`. Hooked in `formatDiagnostics` (whole script) and `formatChunk` (per statement); never in `formatTolerant` (fragments). `output_check: skip`: the whole script is refused, then `formatStatementwise` formats statement by statement and a statement that changes stays as written with a `SyntaxError{Warning: true}` (CLI/LSP show warnings, `Format` ignores them). Tests can make the check see a corrupted result with `SetCorruptForTest` (`export_test.go`) Spellings an option rewrites on purpose (`order_asc`, `data_types.form`, `not_in`, `schema_qualification`) are canonicalized in `treeNorm.canonicalize`, each only while its option is on |
| `formatter/whitespace.go` | Whole-text whitespace rules: line endings, blank lines, `statement_break` (`breakSameLineStatements`, also DECLARE lines of a body), `gluesUnchanged` |
| `formatter/psqlvars.go` | psql variables: swapped for stand-ins (`ǂ` `ǁ` `ǀ` + name) before formatting and put back after, only when the input does not parse |
| `formatter/labels.go` | names after `AS` in XML / JSON constructs (`markXMLJSONLabels`): no data types, `AS` is mandatory |
| `formatter/assignment.go` | `plpgsql_assignment` (`normalizeAssignments`) |
| `formatter/selectinto.go` | `plpgsql_into` (`moveSelectInto`) |
| `formatter/objectnames.go` | names spelled like unreserved keywords (`DROP TABLE location`): `markKeywordNames` asks the grammar — a word that an identifier can replace is a name — for every such word the tree has no location for; `isWordOfPhrase` lists the exceptions (EXTRACT fields, privileges, option values) |
| `formatter/contextwords.go` | the opposite: words the scanner calls identifiers but that are keywords where they stand (`EXPLAIN (BUFFERS)`, `PARALLEL SAFE`, `%ROWTYPE`); `collectBodyExpressions` reads the expressions of a PL/pgSQL body that belong to no statement |
| `formatter/getdiagnostics.go` | `GET [STACKED] DIAGNOSTICS` as PL/pgSQL keywords (`isGetDiagnosticsWord`) |
| `formatter/arithmetic.go` | `arithmetic_spacing`: which `+ - * / % ^` are binary (`binaryArithmetic` proposes them from the tokens, `astBinaryArithmetic` keeps those of two-operand `A_Expr` nodes when the text parsed as a whole) |
| `formatter/astgeneric.go`, `formatter/builtins.go` | Generic AST walk for nodes `walkNode` has no case for; the list of built-in functions (`builtin_functions.case`) |
| `formatter/rangefmt.go`, `formatter/verbatim.go`, `formatter/space.go` | `--lines` range formatting (`FormatRange`); `-- pg_procrustes: off/on`; SQL white space (`trimSQLSpace`) |
| `internal/canon/` | the layout: `token.go` (tokens with their comments, `settle` moves comments over separators), `flatten.go`, `print.go` (the printer: `fits`, `group`, lists, conditions, CASE), `query.go` (clauses, `clauseRule` / `contentRule` for the per-section overrides), `ddl.go`, `plpgsql.go` (block parser and printer; a body it does not understand stays as written), `layout.go` (`Layout`) |
| `formatter/canonical.go`, `formatter/settle.go` | `formatScript` (what `layout.mode` does, the three steps); repetition of an unstable pass |
| `formatter/*_test.go` | Formatter tests (keyword, PL/pgSQL, operators, …) |
| `internal/lsp/server.go` | `pg_procrustes --lsp`: JSON-RPC/LSP server over stdio (initialize, full-text sync, formatting, range formatting, syntax-error diagnostics); `Serve(in, out, Options)`; tests in `server_test.go` drive it with scripted messages |
| `editors/vscode/` | VS Code extension: TypeScript client of `pg_procrustes --lsp` (`src/extension.ts`, bundled by esbuild, `npm run package` → `.vsix`); CI builds it |
| `editors/zed/` | Zed extension: Rust → WASM crate (`src/pg_procrustes.rs`, `extension.toml`) that registers `pg_procrustes` as the language server of SQL; CI runs `cargo check --locked` |
| `.pg_procrustes.yaml` | Reference config with all options and inline comments |

## Core patterns

### Config enums

Every enum option is a `type XMode string` with `const` values named `XModeValue`. Examples:
- `config.BreakMode`: `BreakNever | BreakAlways | BreakAuto`
- `config.BodyIndentMode`: `BodyIndentNone | BodyIndentIndent`
- `config.CaseMode`: `CaseModeUpper | CaseModeLower | CaseModePreserve`

Adding a new enum: define the type + constants in `config.go`, add to the relevant struct field, set a default in `defaultLayout()` or `defaultConfig()`, validate in `validate()`.

### Tokenization

Both layers use `pg_query.Scan(sql)` which returns a `[]ScanToken` with `Start`, `End`, and `Token` (type code). Extract raw text with `sql[tok.Start:tok.End]`. Token types are pg_query constants (`pg_query.Token_SQL_RESERVED_WORD`, etc.).

Internal helper `rawTok` struct used in layout: `{start, end int, lower string}`.

### Formatter: token rewrite loop

`Format()` iterates tokens left-to-right. For each token it decides the replacement string. Output is built as `strings.Builder`. The formatter does **not** change whitespace structure (that is layout's job) — it only rewrites token text.

## Test approach

### Formatter tests

- Each feature has its own `_test.go` file.
- Tests call `formatter.Format(input, cfg)`; `formatTwice(t, cfg, input)` (`systematic_test.go`) also checks idempotence, `wsCfg(t, mutate)` (`whitespace_test.go`) builds a config.
- Always test: `preserve` (no change), the active value(s), idempotence (two passes produce identical output).
- `defaultLayout()`, `formatLayout(c)` (`style_test.go`) turn `layout.mode: format` on. A test that sets a layout option without it tests nothing: the option has no effect.
- PL/pgSQL tests are in `formatter/plpgsql_test.go`; layout tests in `formatter/canonical_test.go`, `style_test.go` and the golden cases in `formatter/testdata`.
- `TestEveryLayoutValueHasAnEffect` (`internal/sweep`) fails for a layout option whose values all give the same output on the sample of the Config Builder.

## Important invariants

1. **Idempotence**: applying the same config twice must produce the same output. Break this and the tool is unusable in CI.
2. **The input's line breaks do not count** with `layout.mode: format`: the same tokens and comments give the same lines.
3. **`mode: preserve` keeps them all**: no token rule may add, remove or move a line break unless an option says so (`statement_break`, `blank_lines`, …).
4. **No option is silently ignored**: an option or value that cannot do what it says is a config error (the one exception: layout options next to a written-out `mode: preserve`).
5. **Output check (`output_check`)**: the formatter must never change the parse tree. When you add an option that rewrites tokens so that the tree changes (not just its text: `ASC` written out, `NOT IN` ↔ `<> ALL`, `public.` removed), teach `treeNorm.canonicalize` that spelling **and only while the option is on**, and add a case to `formatter/verify_test.go`. A failure of the check is a formatter bug (this is how `begin_body.indent` corrupted multi-line strings): fix the formatter, do not widen the check. `go test ./internal/sweep` runs it for every option pair/value. Never `return treeDiff(...)` from a function that returns `error` (typed nil).

## What to be careful about

- **Line breaks and indents belong in `internal/canon`** — the token rules produce token text and the blanks inside a line.
- **Dollar-quote delimiter detection**: `formatDollarQuoted` finds the closing delimiter with `strings.Index(s[1:], "$")` to handle named delimiters like `$func$`. Don't change this to a simple `$$` search.
- **CASE statement vs CASE expression**: a PL/pgSQL `CASE` statement (ends with `END CASE;`) is `caseStmt` in `internal/canon/plpgsql.go`, a SQL `CASE` expression (ends with `END`) is `caseExpr` in `print.go`. They are separate code paths with separate options.

## Formatter internals — detailed code map

### rawToken and token scanning

```go
type rawToken struct {
    start, end int           // byte offsets in source SQL
    text       string        // raw text: sql[start:end]
    kind       pg_query.KeywordKind
}
```

`pg_query.Scan(sql)` → `[]ScanToken`. Converted to `[]rawToken` in `Format()`. `kind` values:
`RESERVED_KEYWORD`, `UNRESERVED_KEYWORD`, `COL_NAME_KEYWORD`, `TYPE_FUNC_NAME_KEYWORD`, or 0 (non-keyword).

### tokenClass and classification priority

Every token gets a `tokenClass` from `classify()` and the overrides after it in the token loop (`formatter/formatter.go`). Priority (first match wins):

1. `classSchema` / `classTable` / `classFunction*` — byte offset in the corresponding `pos.*` map
2. `classAlias` — offset in `pos.aliases`
3. `classColumn` — offset in `pos.columns`
4. `classDataType` — name in `dataTypeNames` map AND not a keyword-override case
5. `classLiteral` — name in `literalNames` (`true`, `false`, `null`, `unknown`)
6. `classOperator` — name in `operatorKeywords` (`and`, `or`, `not`, `in`, …)
7. `classReservedKeyword` — `kind == RESERVED_KEYWORD`
8. `classKeyword` — any other keyword kind (UNRESERVED, COL_NAME, TYPE_FUNC)
9. `classOther` — punctuation, numbers, symbolic operators

**Trap**: names like `event`, `type`, `status` are `UNRESERVED_KEYWORD` in pg_query, so they fall through to `classKeyword` and get uppercased unless their byte offset appears in `pos.columns`. Always register conflict-target columns and SET assignment targets explicitly.

### astPositions — the pre-scan map

Populated by `collectASTPositions(sql)` before the token rewrite loop. Maps byte offsets → category.

```go
type astPositions struct {
    schemas, tables, functions, conditionalFunctions, systemFunctions map[int]bool
    aliases, columns                                                  map[int]bool
    pendingAliases    []pendingAlias  // SELECT aliases resolved post-scan
    sortByDefaultLocs []int           // ORDER BY ordinal positions (not identifiers)
    castFuncLocs      []int           // CAST(x AS t) keyword positions
    sql               string
}
```

### pendingAliases — two-pass alias resolution

`ResTarget.Location` in pg_query points to the expression START (e.g., the `1` in `1+2 AS total`), not to the alias. So:

1. `walkNode()` adds each `ResTarget` with a non-empty `.Name` to `pos.pendingAliases`.
2. After tree walk, `pos.resolveAliases(tokens)` calls `findAliasToken()` per alias.
3. `findAliasToken()` scans forward from `exprStart` for the token with the alias name that is followed by a clause boundary, `,`, `)`, or EOF.

**Trap**: `walkSetTargetList()` must be used (not `walkNode()`) for UPDATE SET and ON CONFLICT SET lists. In those lists, `ResTarget.Name` is the assignment target column, NOT an alias — it must go to `pos.columns`, not `pendingAliases`. Using `walkNode()` on a SET list causes the column to be registered as an alias, and `findAliasToken` then inserts a spurious `AS` keyword.

### walkNode vs walkSetTargetList

- `walkNode(node, pos)` — generic recursive tree walker. For `Node_ResTarget` always appends to `pendingAliases`. Use for SELECT list.
- `walkSetTargetList(nodes, pos)` — SET-list walker. Registers `ResTarget.Name` directly to `pos.columns` at `r.Location`, then recurses into the value expression with `walkNode`. Use for UPDATE and ON CONFLICT SET clauses.

### resolveOnConflictCols

ON CONFLICT conflict-target columns (`ON CONFLICT (col1, col2) DO UPDATE`) appear as `IndexElem` nodes which have NO `Location` field. The AST walk cannot register them.

`resolveOnConflictCols(tokens, pos)` does a token-stream scan: finds `ON CONFLICT (` sequences, then scans depth-1 to register each depth-1 comma-separated token as `pos.columns`. Called after `pos.resolveAliases(tokens)` in `Format()`.

### `-- pg_procrustes: off` / `on` (formatter/verbatim.go)

`FormatWithDiagnostics` swaps every off…on region for a one-line placeholder comment (`-- __pgp_verbatim_N__`) before the whole pipeline runs and puts the original lines back afterwards (error positions are mapped back). Because it works on text, it also covers directives inside `$$` bodies. A placeholder that is not found in the output is an error, never silently dropped text.

### Format() entry points

`Format()` (`syntax.go`) is the public entry. It parses the input once; if it parses it calls `formatParsed()` (the pipeline below, reusing that parse). If not, it splits the script into statements (`splitStatements`, psql meta-commands become verbatim chunks), parses each, and applies `syntax_errors`: `fail` returns `SyntaxErrors`, `skip` formats valid chunks and copies the rest verbatim (whole-text settings — blank_lines, semicolons add, trailing_newline — are applied once at the end via `finishWholeText`), `ignore` skips the check. Internal callers that format fragments (PL/pgSQL bodies, extracted statements) must call `formatTolerant()`, never `Format()`.

### Format pipeline — full sequence

```
Format(sql, cfg):
  1. pg_query.Scan(sql)          → []rawToken
  2. collectASTPositions(sql)    → *astPositions (AST tree walk)
  3. pos.resolveAliases(tokens)  → populate pos.aliases from pendingAliases
  4. resolveOnConflictCols(...)  → populate pos.columns for ON CONFLICT targets
  5. main token loop             → rewrite each token: casing, type normalization,
                                   paren spacing, semicolons, operators, aliases,
                                   dollar-quoted bodies (inline PL/pgSQL reformat)
```

These are the token rules (`formatParsed`); with `layout.mode: format` they run between `canon.Flatten` and `canon.Layout`. Dollar-quoted bodies are processed inside step 5 by `formatDollarQuoted()`: `moveSelectInto` / `normalizeAssignments` run, then the token rules on the body (`formatBody`). Their layout is done by `canon` together with the rest.

### Multi-token type sequences

`multiTokenTypes` maps the first token of a multi-word type (e.g., `character`) to `[]multiTokenSeq`. Each entry has `next []string` (follow-on tokens, lowercase), `longForm`, and `shortForm`. The token loop does greedy longest-match. When matched, follow-on tokens are consumed (skipped) and a single replacement string is emitted. Type rewriting MUST happen in the main token loop because it consumes future tokens.

### Adding a new formatter option

1. Define `type XMode string` + constants in `config/config.go`.
2. Add the field to the relevant config struct and set a default in `defaultConfig()` / `defaultLayout()`.
3. Add validation in `validate()` if needed.
4. Consume the value in the token loop (`formatter/`) or in `internal/canon` (layout).
5. A layout option has no `preserve` (only `layout.mode` has). Does an option outside `layout` with a `preserve` value keep anything with `mode: format`? If not, add it to `formatDefaults` (`config/layoutmode.go`).
6. Add it to `docs/config-builder-options.js` with a sample on which its values differ, then `make builder-examples`.
7. Add a golden test case in `formatter/testdata/<name>/` with `input.sql` + optional `config.yaml` + `want.sql`.

## Templates

`templates/*.yaml` are ordinary config files shipped with the program (not embedded in the binary): they are installed next to it (`make install`, release archives, Homebrew formula) and referenced from a config as `template: name` (`config/template.go` resolves names, files, chains and merging). The Config Builder is generated from that folder: `make builder-templates` (also run by `make build`) writes `docs/config-builder-templates.js`; CI runs `go run scripts/gen_builder_templates.go -check`. To add or remove a template just add or remove a file — header comments `# title:`, `# title.<lang>:` and `# description:` give its label. `pg_procrustes --install-templates` (`config/install.go`) downloads the release's `templates.zip` (built by `.github/workflows/release.yml` from `templates/*.yaml`) for users who installed with `go install`. `TestShippedTemplatesLoad` and `TestShippedTemplatesFormatSafely` cover every file in the folder.

## Changelog discipline

Every user-visible change (code, docs, or website) gets an entry in `CHANGELOG.md` under `[Unreleased]`. When a feature or fix touches multiple turns/edits, keep it to **one bullet per logical change**, not one bullet per edit:

- Before adding a new bullet, check whether `[Unreleased]` already has an entry for the same thing (same file/feature). If it does, edit that entry in place to describe the complete, final behavior instead of appending a new one.
- A bullet should read as the net effect a user/release-note reader would care about, not a diary of intermediate edits (e.g. not "added X" followed later by "fixed X" followed later by "restyled X" as three separate lines — fold them into one bullet describing the finished feature).
- Keep the existing Keep-a-Changelog category structure (`Added` / `Changed` / `Fixed` / `Security` / …) and match the terse, specific style of past entries (name the concrete file/option/flag, not just "improved X").

## Checking against real files

`go run scripts/corpus_check.go [-fp] [-t postgresql,ai,modern,none | -t some.yaml,…] [-o report.txt] <dir>` formats every `.sql` file below `<dir>` with the given templates (or config files) and reports output that does not parse (including the SQL inside PL/pgSQL function bodies, which the SQL parser sees only as a string), changes the text of a string constant (`string-changed`; a fingerprint ignores constant values), is not idempotent (`-fp`: or changes the parse tree) or — for `none`, the empty config — differs from the input. Nothing is written to `<dir>`. Run it on a large real schema before a release.

`go run scripts/body_diff.go <config.yaml> <dir>` is a differential check for PL/pgSQL bodies: it formats every single statement of the `.sql` files below `<dir>` at the top level and again wrapped in `DO $$ BEGIN … END $$;`, and reports statements that read differently (whitespace aside). A body is no SQL text as a whole, so anything that depends on the parse tree (aliases, column names spelled like keywords, `AS`) must be recovered by `collectBodyPositions` (formatter.go); this check finds what it misses.

`go run scripts/stmt_matrix.go <dir> <max-reports> <config.yaml>...` runs every single statement of a corpus through the given configs (bare and wrapped in `DO $$ … $$`) and reports output that does not parse or is not idempotent; single statements make small test cases.

`go run scripts/error_rate.go [-n 20000] [-seed 1] [-mode preserve] [-dep] [-show 3] <dir>...` measures how often a single pass fails on cases no test has seen: random statements × a template or a random value for every option, as written / with scrambled white space / with comments put in; `-dep` also counts results that depend on the white space of the input. The number to compare before and after a change (same seed = same cases).

### Fast option sweep (`internal/sweep`) — the loop to use after a change

`go test ./internal/sweep/ -short` (`make sweep`, seconds) formats the small corpus `internal/sweep/testdata/corpus` with a pairwise cover of all options (read from the comments of `.pg_procrustes.yaml`, so a new documented option is covered at once; `make sweep-full` also runs every single option value) and checks: output parses, is idempotent, string constants and comments are unchanged, parse tree unchanged. A failure is shrunk to a minimal statement + config and saved in `internal/sweep/testdata/failures/<kind>-<hash>.{sql,yaml}`; `go test ./internal/sweep -run FailuresOnly -v` (`make sweep-failures`) replays only those (instant), so: fix → replay the saved failures → rerun the sweep. Saved cases are kept after the fix as regression tests. The corpus is chosen by `scripts/corpus_select.go` (coverage-based set cover, `make corpus-select DIRS="label=dir …"`); rerun it after a big formatter change or when the big corpora below find something the corpus misses, and never commit statements with customer data. The big sweeps below are for nightly/pre-release runs only.

### Systematic sweep over the options (big corpora, slow)

`stmt_matrix.go` also checks that the string constants (and dollar-quoted texts that are no function body) come out exactly as they went in (`data-changed`) — the parse-tree fingerprint ignores constant values — and `stmt_matrix.go -check <config> <file.sql>` prints what is wrong with one file. To cover the option space instead of random configs:

```bash
go build -o /tmp/smx scripts/stmt_matrix.go
python3 scripts/option_sweep.py .pg_procrustes.yaml /tmp/sweep 1     # reads the options from the comments of the reference config
/tmp/smx <dir of .sql> 3 $(for f in /tmp/sweep/pair/*.yaml; do echo fp:$f; done)   # every pair of option values (~50 configs)
/tmp/smx <dir of .sql> 3 $(for f in /tmp/sweep/ofat/*.yaml; do echo $f; done)      # every single option value (~300 configs, no tree check needed)
python3 scripts/matrix_triage.py /tmp/smx <dir> <failing configs…>                  # shrinks each failure to the options that matter
```

Rebuild `smx` after every code change (it links the formatter). Fix a failure first, add a regression test that fails without the fix, then repeat until the sweep is clean over several corpora (a large real schema, `pg/src/test/regress`, `pg/contrib`, `pg/src/pl`).

## Running tests

```bash
go test ./... -count=1                          # all tests
go test ./formatter/... -v -run PLSQL  # PL/pgSQL subset
go test ./formatter/... -run TestGolden -update  # regenerate golden files
go test ./formatter/... -run '^$' -bench=. -benchmem  # benchmarks
```

All tests must pass before committing. The idempotence tests are part of the normal test suite and will catch regressions in most formatting logic.
