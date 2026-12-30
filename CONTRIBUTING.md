# Contributing to pg_procrustes

## Project structure

```
pg_procrustes/
├── cmd/pg_procrustes/      # CLI entry point
├── config/
│   ├── config.go           # All config structs, defaults, validation
│   └── template.go         # `template:` resolution (names, files, chains, merging)
├── formatter/
│   ├── formatter.go        # Token loop (casing, operators, spacing), dollar-quoted bodies
│   ├── syntax.go           # Format() entry point, syntax_errors policy, statement chunking
│   ├── canonical.go        # layout.mode: flatten → token rules → layout
│   ├── verify.go           # output_check: parse tree of the result vs. the input
│   ├── rangefmt.go         # FormatRange (--lines, LSP range formatting)
│   ├── verbatim.go         # -- pg_procrustes: off / on regions
│   ├── testdata/           # Golden cases (input.sql, config.yaml, want.sql)
│   └── *_test.go
├── internal/
│   ├── canon/              # The layout (layout.mode: format) — flatten, printer, clauses, DDL, PL/pgSQL
│   ├── sweep/              # Every option value and pair on a small corpus
│   └── lsp/
│       └── server.go       # pg_procrustes --lsp (LSP over stdio)
├── editors/
│   ├── vscode/             # VS Code extension (TypeScript, client of --lsp)
│   └── zed/                # Zed extension (Rust → WASM)
├── templates/              # Shipped template configs (postgresql, ai, modern)
├── scripts/                # Release, corpus_check and docs generators
├── docs/                   # Website (index.html, Config Builder), llms.txt, llms-full.txt
├── doc/, lua/, plugin/     # Neovim plugin and its help file
├── .githooks/              # pre-push hook (make install-hooks)
└── .pg_procrustes.yaml     # Reference config (all options, all commented)
```

## Architecture

```
Input SQL
    │
    ▼
canon.Flatten()          ← takes the line breaks out of the input       (layout.mode: format only)
    │
    ▼
token rules              ← casing, spelling, spacing inside a line      (always; formatter/formatter.go)
    │
    ▼
canon.Layout()           ← the gap before every token: nothing,         (layout.mode: format only)
    │                       a blank, or a line break and an indent
    ▼
output check             ← same parse tree as the input, or an error    (formatter/verify.go)
```

`formatter/canonical.go` runs the steps. The token rules never change line breaks (unless an option such as `statement_break` says so); the layout never changes tokens and never looks at the line breaks of the input. With `layout.mode: preserve` only the token rules run. [AGENTS.md](AGENTS.md) describes the internals in detail.

## Building and testing

```bash
go build ./...
go test ./... -count=1
go test ./formatter/... -run TestPLpgSQL -v   # specific subset
make sweep                                   # all options on a small corpus, seconds
make lint            # golangci-lint, pinned version (same as CI)
make install-hooks   # pre-push hook: gofmt, lint and tests before every push
```

### Editor extensions

The extensions are thin clients of `pg_procrustes --lsp`; the formatting logic stays in Go, so a formatting change needs no change in `editors/`.

```bash
# VS Code (Node 20+): typecheck and build editors/vscode/pg-procrustes-<version>.vsix
cd editors/vscode && npm ci && npm run package
code --install-extension pg-procrustes-*.vsix   # or press F5 in the folder for a dev host

# Zed: cargo check here; in Zed run "zed: install dev extension" and pick editors/zed
cd editors/zed && cargo check --locked
```

Both have their own version (`package.json`, `extension.toml` + `Cargo.toml`) independent of the formatter's `VERSION`; bump it when the extension itself changes. Publishing (VS Code Marketplace, a pull request to `zed-industries/extensions`) is done by hand.

## Adding a new config option

1. **Add the struct field** in `config/config.go`. Use a new named type (`type MyMode string`) with `const` values if the option is an enum.
2. **Set the default** in `defaultLayout()` or `defaultFormatter()` (usually `preserve`; for a layout option the value that suits `mode: format`).
3. **Validate** in `validate()` — a `switch` checking all legal values.
4. **Implement** in the relevant layer:
   - Formatter options: edit the appropriate file under `formatter/`.
   - Layout options: edit `internal/canon/` (they have no `preserve`; see `config/layoutmode.go`).
5. **Add tests** covering at least: preserve (no-op) if the option has it, each non-trivial value, and idempotence (applying the same config twice produces the same result).
6. **Document** in `.pg_procrustes.yaml` with inline comments and in `README.md` under the relevant section.

## Token rules (`formatter/`)

The SQL is tokenized with `pg_query.Scan()` and rewritten in a single left-to-right pass. Each token is classified (reserved keyword, identifier, literal, operator, …) with the help of the parse tree and rewritten per config.

Dollar-quoted blocks (`$$…$$`, `$func$…$func$`) are detected by `formatDollarQuoted()`; the token rules apply inside them as well.

## Layout (`internal/canon/`)

- `token.go` — the tokens with their comments; `flatten.go` — `Flatten()`.
- `print.go` — the printer: whether something fits on the line, parentheses, lists, AND/OR conditions, `CASE` expressions. `printer.emit()` is the only place code is written.
- `query.go` — the clauses of a query and their options; `ddl.go` — `CREATE`, `ALTER`, `DROP`, `GRANT`, ….
- `plpgsql.go` — a parser of PL/pgSQL blocks (`IF`, `LOOP`, `CASE` statements, exception handlers) and their layout. A body it does not understand stays as written.

A `CASE` expression (`caseExpr` in `print.go`) and a PL/pgSQL `CASE` statement (`caseStmt` in `plpgsql.go`) are separate code with separate options.

## Test patterns

- `formatTwice(t, cfg, input)` formats, checks that a second pass changes nothing and returns the text; `wsCfg(t, mutate)` builds a config. A test of a layout option needs `layout.mode: format` (`formatLayout`), or the option has no effect.
- Golden cases are folders in `formatter/testdata` (`input.sql`, optional `config.yaml`, `want.sql`); `make test-update` rewrites `want.sql` after an intended change.
- `internal/sweep` runs every option value and pair over a small corpus and checks that the result parses, means the same and is stable.

## Known limitations

- Some text cannot be broken and may be longer than `line_length`: string constants, bodies in languages other than SQL and PL/pgSQL, a few rare constructs.
- A PL/pgSQL body with `#variable_conflict` lines or incomplete code keeps its layout.
