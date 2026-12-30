# pg_procrustes

[![CI](https://img.shields.io/github/actions/workflow/status/heptau/pg_procrustes/ci.yml?branch=main&label=CI)](https://github.com/heptau/pg_procrustes/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/heptau/pg_procrustes)](https://github.com/heptau/pg_procrustes/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/heptau/pg_procrustes.svg)](https://pkg.go.dev/github.com/heptau/pg_procrustes)
[![Go version](https://img.shields.io/github/go-mod/go-version/heptau/pg_procrustes)](go.mod)
[![License: MIT](https://img.shields.io/github/license/heptau/pg_procrustes)](LICENSE)
[![Stars](https://img.shields.io/github/stars/heptau/pg_procrustes?style=flat&logo=github)](https://github.com/heptau/pg_procrustes/stargazers)

[![Install with Homebrew](https://img.shields.io/badge/install%20with-Homebrew-orange?logo=homebrew&logoColor=white)](#installation)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#installation)
[![Downloads](https://img.shields.io/github/downloads/heptau/pg_procrustes/total?label=Downloads&logo=github)](https://github.com/heptau/pg_procrustes/releases)
[![Docs](https://img.shields.io/badge/docs-pg__procrustes.80.cz-indigo?logo=read-the-docs&logoColor=white)](https://pg_procrustes.80.cz/)
[![Config Builder](https://img.shields.io/badge/Config-Builder-blueviolet)](https://pg_procrustes.80.cz/config-builder.html)

[![Parser](https://img.shields.io/badge/parser-libpg__query-336791?logo=postgresql&logoColor=white)](https://github.com/pganalyze/libpg_query)
[![Editors](https://img.shields.io/badge/editors-LSP%20%7C%20Neovim%20%7C%20VS%20Code-blue?logo=visualstudiocode&logoColor=white)](#editor-integration)
[![pre-commit](https://img.shields.io/badge/pre--commit-supported-brightgreen?logo=pre-commit&logoColor=white)](#editor-integration)

A fast, flexible PostgreSQL formatter in Go. Driven by the native PostgreSQL parser, it understands your code like the DB itself. You design the Procrustean bed via rich config, and it shapes your queries with precision. 🛏️📐

## The name

In Greek mythology, Procrustes was a bandit who operated an iron bed on the road to Athens. He invited travellers to spend the night — then made sure they fit the bed perfectly. If a guest was too tall, he cut off their legs. If too short, he stretched them until they matched. Either way, everyone fit.

pg_procrustes works the same way. You define the bed — the formatting rules — via `.pg_procrustes.yaml`. Your SQL will fit. Whether it likes it or not.

## Installation

**Homebrew** (macOS and Linux):
```bash
brew install heptau/tap/pg-procrustes
```

**go install** (requires Go toolchain):
```bash
go install github.com/heptau/pg_procrustes/cmd/pg_procrustes@latest
```
This installs the binary only. Fetch the shipped [templates](#templates) with

```bash
pg_procrustes --install-templates
```

It downloads the `templates.zip` of the release that matches your version (the latest one for a development build) from GitHub into your user templates directory (`~/.config/pg_procrustes/templates`, `~/Library/Application Support/pg_procrustes/templates` on macOS, or the first entry of `$PG_PROCRUSTES_TEMPLATES`) and can be run again to update them. `--templates-from <url|file.zip|folder>` takes them from somewhere else, e.g. `--templates-from ./templates` in a clone of the repository. Only plain `*.yaml` files with valid template names are accepted.

**Binary download**: grab the archive for your platform (macOS Apple Silicon and Intel, macOS 13 or later; Linux arm64 and amd64; Windows amd64) from [GitHub Releases](https://github.com/heptau/pg_procrustes/releases), extract, and place the binary on your `PATH`. Keep the `templates/` folder next to the binary, or move it to `../share/pg_procrustes/templates` relative to the binary.

### Editor integration

**Neovim** (requires the `pg_procrustes` binary on your `PATH` — see above): this repository doubles as a Neovim plugin. With [lazy.nvim](https://github.com/folke/lazy.nvim):

```lua
{
  "heptau/pg_procrustes",
  ft = "sql",
  config = function()
    require("pg_procrustes").setup()
  end,
}
```

With [packer.nvim](https://github.com/wbthomason/packer.nvim):

```lua
use({
  "heptau/pg_procrustes",
  config = function()
    require("pg_procrustes").setup()
  end,
})
```

If [conform.nvim](https://github.com/stevearc/conform.nvim) is installed, `sql` buffers get `pg_procrustes` registered as a formatter automatically — `require("conform").format()` and format-on-save pick it up like any other formatter. Without conform.nvim, use `:PgProcrustesFormat` to format the current buffer directly; with a range (`:'<,'>PgProcrustesFormat`, or conform's range formatting of a visual selection) only the statements touching those lines are formatted. Run `:checkhealth pg_procrustes` to verify the setup. See `:help pg_procrustes` for details, or [pg_procrustes.80.cz](https://pg_procrustes.80.cz).

**Language server (LSP)** — `pg_procrustes --lsp` speaks the Language Server Protocol over stdin/stdout, so any editor with an LSP client can use it without a formatter plugin: *Format Document*, *Format Selection* (only the statements touching the selection are formatted, as with `--lines`) and syntax errors as diagnostics while you type (a warning with `syntax_errors: skip`). The config is looked up from each document's own directory and re-read on every request, so editing `.pg_procrustes.yaml` takes effect at once; `-c path` fixes one config for everything (or pass `initializationOptions: { "configPath": "…" }`). A document that does not parse is left untouched (unless `syntax_errors` is `skip` or `ignore`). Examples:

```lua
-- Neovim 0.11+
vim.lsp.config("pg_procrustes", {
  cmd = { "pg_procrustes", "--lsp" },
  filetypes = { "sql" },
  root_markers = { ".pg_procrustes.yaml", ".git" },
})
vim.lsp.enable("pg_procrustes")
```

```toml
# Helix: ~/.config/helix/languages.toml
[language-server.pg_procrustes]
command = "pg_procrustes"
args = ["--lsp"]

[[language]]
name = "sql"
language-servers = ["pg_procrustes"]
auto-format = true
```

```elisp
;; Emacs (eglot)
(add-to-list 'eglot-server-programs '(sql-mode . ("pg_procrustes" "--lsp")))
```

**Dedicated extensions** for VS Code and Zed live in this repository ([`editors/vscode`](editors/vscode) and [`editors/zed`](editors/zed)); they only start `pg_procrustes --lsp` and add the settings of the editor (binary path, fixed config, trace). They are not on the VS Code Marketplace or in Zed's extension list yet — build and install them from source as described in their READMEs (`npm run package` and `code --install-extension` for VS Code, *zed: install dev extension* for Zed).

Without the extension, VS Code has no setting for "run this binary as the language server for SQL". The settings-only [Generic LSP Client](https://marketplace.visualstudio.com/items?itemName=llllvvuu.llllvvuu-glspc) works (it can register only **one** language server, so it does not combine with another generic-client server):

```json
"glspc.serverCommand": "pg_procrustes",
"glspc.serverCommandArguments": ["--lsp"],
"glspc.languageId": "sql"
```

If VS Code cannot find the binary (it does not always see your shell's `PATH`), give the absolute path in `glspc.serverCommand` or set `glspc.environmentVariables`; `glspc.trace.server: "verbose"` logs the conversation to the "Generic LSP Client" output channel. Zed registers language servers only through extensions, so without [`editors/zed`](editors/zed) keep the external formatter below. Sublime Text's [LSP](https://lsp.sublimetext.io/client_configuration) package takes a custom client with `"enabled": true`, `"command": ["pg_procrustes", "--lsp"]` and `"selector": "source.sql"`.

**Zed** has built-in support for external formatters — no extension needed. Add this to your project (`.zed/settings.json`) or user (`~/.config/zed/settings.json`) settings:

```json
{
  "languages": {
    "SQL": {
      "formatter": {
        "external": {
          "command": "pg_procrustes",
          "arguments": ["--stdin-filepath", "{buffer_path}"]
        }
      }
    }
  }
}
```

Then format with the `editor: format` command, or set `"format_on_save": "on"`.

**VS Code** has no built-in "external formatter" option, but the [Custom Local Formatters](https://marketplace.visualstudio.com/items?itemName=jkillian.custom-local-formatters) extension adds one purely through settings:

```json
"customLocalFormatters.formatters": [
  {
    "command": "pg_procrustes",
    "languages": ["sql"]
  }
],
"[sql]": {
  "editor.defaultFormatter": "jkillian.custom-local-formatters"
}
```

Format Document (`Shift+Alt+F`) and `editor.formatOnSave` will now run `pg_procrustes`.

**DataGrip & other JetBrains IDEs**: DataGrip bundles the *File Watchers* plugin (enable it under `Settings → Tools → File Watchers` if it's off). Add a custom watcher with:

| Field | Value |
| --- | --- |
| File type | `SQL` |
| Program | path to `pg_procrustes` (or just the binary name if it resolves on `PATH`) |
| Arguments | `-w $FilePath$` |
| Output paths to refresh | `$FilePath$` |

The file is reformatted in place on every save. For a manual, on-demand trigger instead, use `Settings → Tools → External Tools` with the same Program/Arguments.

**Emacs**: with [apheleia.el](https://github.com/radian-software/apheleia) (async, keeps point position):

```elisp
(setf (alist-get 'pg-procrustes apheleia-formatters) '("pg_procrustes" "--stdin-filepath" filepath))
(setf (alist-get 'sql-mode apheleia-mode-alist) 'pg-procrustes)
(add-hook 'sql-mode-hook #'apheleia-mode)
```

Or with the lighter [reformatter.el](https://github.com/purcell/reformatter.el):

```elisp
(reformatter-define pg-procrustes-format
  :program "pg_procrustes")
(add-hook 'sql-mode-hook #'pg-procrustes-format-on-save-mode)
```

Either gives you format-on-save without writing a package of your own.

**Helix**: add to `~/.config/helix/languages.toml` (or a project-local `.helix/languages.toml`):

```toml
[[language]]
name = "sql"
formatter = { command = "pg_procrustes" }
auto-format = true
```

Format on demand with `:format`, or let `auto-format` run it on every save.

**Sublime Text**: install [Fmt](https://packagecontrol.io/packages/Fmt) via Package Control, then add to its settings (`Preferences → Package Settings → Fmt → Settings`):

```json
{
  "rules": [
    {
      "selector": "source.sql",
      "cmd": ["pg_procrustes"],
      "format_on_save": true,
      "merge_type": "diff"
    }
  ]
}
```

Or trigger it manually from the command palette with **Fmt: Format Buffer**.

**Vim** (via [ALE](https://github.com/dense-analysis/ale)): define a fixer in your `.vimrc`:

```vim
let g:ale_fixers = {
\   'sql': [
\     {buffer -> {'command': 'pg_procrustes --stdin-filepath ' . shellescape(expand('#' . buffer . ':p'))}},
\   ],
\}
let g:ale_fix_on_save = 1
```

Or run it on demand with `:ALEFix`.

`--stdin-filepath <path>` tells `pg_procrustes` which file the text on stdin belongs to, so the config is the one nearest to *that file* even when the editor runs from another directory (see [Configuration](#configuration)); the Neovim, Zed, apheleia and ALE examples pass it. Zed, VS Code, DataGrip, Emacs, Helix, Sublime Text, and Vim above are config-only integrations — no dedicated plugin required, though one may follow later. If your editor launches as a GUI app rather than from a terminal, it may not see your shell's `PATH`; use the absolute path from `which pg_procrustes` if the command isn't found.

### Automation & CI

**pre-commit**: add a [pre-commit](https://pre-commit.com) local hook (requires `pg_procrustes` on `PATH` — see [Installation](#installation)) to `.pre-commit-config.yaml`:

```yaml
repos:
  - repo: local
    hooks:
      - id: pg_procrustes
        name: pg_procrustes
        language: system
        entry: pg_procrustes --check
        files: \.sql$
```

`--check` fails the commit without touching files, so you review the diff and run `pg_procrustes -w` yourself. Prefer autofix-on-commit instead? Swap the entry for `pg_procrustes -w` — pre-commit detects that files were modified and still fails that run, so you can review, re-stage, and commit again.

**GitHub Actions**: a minimal CI job that fails a pull request if any tracked `.sql` file isn't formatted:

```yaml
name: SQL formatting
on: [pull_request]

jobs:
  pg_procrustes:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: go install github.com/heptau/pg_procrustes/cmd/pg_procrustes@latest
      - run: pg_procrustes --check $(git ls-files '*.sql')
```

Swap the `go install` step for the [Homebrew or binary download](#installation) methods if you'd rather not depend on a Go toolchain in CI.

## Usage

```bash
# Format one or more files in place
pg_procrustes -w query.sql
pg_procrustes -w migrations/*.sql

# Format a whole directory tree (every *.sql below it; .git, other hidden folders and node_modules are skipped)
pg_procrustes -w sql/
pg_procrustes --check .

# ** matches any number of directories (quote it so the shell passes it on as it is)
pg_procrustes -w 'migrations/**/*.sql'

# Print formatted output to stdout
pg_procrustes query.sql

# Read from stdin, write to stdout
cat query.sql | pg_procrustes

# CI mode — exit 1 if any file would change
pg_procrustes --check *.sql
pg_procrustes --check --diff *.sql    # … and print what would change

# Show a unified diff without writing
pg_procrustes --diff query.sql

# Format only the statements that touch lines 10-25 (one line: --lines 12); the rest is copied as written
pg_procrustes -w --lines 10:25 query.sql
cat query.sql | pg_procrustes --lines 10:25

# Format what parses, leave broken statements as written (default is to refuse them)
pg_procrustes -w --syntax-errors skip migrations/*.sql

# The result is checked against the input with PostgreSQL's own parser (same parse tree, else nothing is written);
# switch that off for one run
pg_procrustes -w --output-check off query.sql

# Save original before overwriting (default extension: .bak; an existing backup is kept,
# the new one becomes query.sql.bak.1, .2, …)
pg_procrustes -w --backup query.sql
pg_procrustes -w --backup=.orig query.sql

# Write formatted files to a different directory (the path below the searched directory is kept;
# two inputs that would land on the same file are an error)
pg_procrustes --out-dir formatted/ migrations/*.sql
pg_procrustes --out-dir formatted/ migrations/    # -> formatted/2026/001.sql, …

# Show the configuration that is in effect (templates resolved, every option, which files it came from)
pg_procrustes --print-config

# List the installed templates
pg_procrustes --list-templates
```

### Formatting a selection

`--lines START:END` (1-based, inclusive) formats only the statements that touch those lines of a single file or of stdin, and copies everything else exactly as written. The unit is always the whole statement: one that is only partly inside the range is formatted completely, because a half-formatted statement would not be idempotent. Statements outside the range are not even parsed, so a syntax error elsewhere in the file does not matter (`syntax_errors` applies to the selected ones). Settings that work on the whole text — `blank_lines`, `blank_lines_between_statements`, `statement_break`, `semicolons: add`, `trailing_newline`, `line_endings` — are not applied. In Go: `formatter.FormatRange(sql, cfg, start, end)`. The Neovim plugin and conform.nvim use it for a visual selection / `:'<,'>PgProcrustesFormat`.

### Leaving a part alone

Everything between `-- pg_procrustes: off` and `-- pg_procrustes: on` is copied to the output exactly as written (the two comments included); `/* pg_procrustes: off */` works too. Each directive goes on a line of its own. Without a closing `on` the region runs to the end of the file, and a stray `on` is just a comment. A directive-looking line inside a multi-line string constant or `/* … */` comment is not a directive. A region may also sit inside a statement (a hand-aligned column list); if formatting the rest of that statement around it would break it, the whole statement is left as written.

The data of `COPY … FROM stdin` (the lines after the statement up to the `\.` line) is no SQL and is copied as it is as well, so a `pg_dump` file can be formatted; the formatter keeps it directly below its `COPY` statement.

**psql scripts**: meta-commands (`\set`, `\gset`, …) are copied as written, and variables (`:name`, `:'name'`, `:"name"`) are kept as they are spelled, so `SELECT * FROM :schema.orders WHERE id = :'id'` is formatted like any other statement. A variable is recognised where it stands apart from what precedes it (after a blank, `(`, `,`, `.`, an operator or `ARRAY[`), and only in a script that is no SQL without it — `a[lo:hi]` stays an array slice.

```sql
select a, b from t;

-- pg_procrustes: off
insert into t values
  (1,   'a'),
  (22,  'bb');
-- pg_procrustes: on
```

It also works between the statements of a function body. Put the directives between statements: a region that cuts a statement in two leaves SQL that does not parse (see `syntax_errors`).

### The output check

Before anything is written, pg_procrustes parses the input and the formatted result with PostgreSQL's own parser and compares the two parse trees (function bodies too: PL/pgSQL through its own parser). If they differ, the formatter would have changed what the SQL **means**, so it writes nothing, reports the statement and the difference as `file:line:col` and exits with status 1. A failure of this check is always a bug of pg_procrustes — please [report it](https://github.com/heptau/pg_procrustes/issues) with the statement. Rewrites an option asks for on purpose (`order_asc`, `data_types.form`, `not_in`, `schema_qualification`) are not counted as a change while that option is on.

`output_check` (or `--output-check` for one run) chooses what happens:

| Value | Effect |
|---|---|
| `fail` (default) | refuse a file whose result would have another tree; nothing is written |
| `skip` | format every statement whose result keeps its tree, leave the others exactly as written and warn about them — good for editors and for a run over many files |
| `off` | no comparison (the previous behaviour) |

## Configuration

For every file pg_procrustes looks for `.pg_procrustes.yaml` in **the file's own directory** and then in each parent up to the filesystem root, so the result does not depend on where you run the program (several files in different projects, each with its own config, work in one call). For text on stdin, `--stdin-filepath path/to/file.sql` names the file the text belongs to (the file need not exist); without it the lookup starts in the current directory. When no file's directory has a config, the search continues from the current directory. Specify a custom path with `-c path/to/config.yaml` — it applies to everything (the file must exist). All settings default to `preserve` (no change). An option that does not exist (a typo such as `keywordz:` or `casee: upper`) is an error that names the file, the line and the option — it is never silently ignored.

> **Note:** The `.pg_procrustes.yaml` in this repository root is the reference config: every option with its allowed values, its default and a comment; `layout.mode: preserve` keeps the layout as written. It is documentation, not a recommended style — pick a [template](#templates) or copy the options you need.

### Templates

A config file can start from other config files with `template:`; its own settings are applied last, so they always win.

```yaml
template: ai                          # a template installed with pg_procrustes, by name
# template: ../shared/team.yaml       # or a file, relative to the file that names it
# template: [postgresql, ../shared/team.yaml]   # several, applied in this order (later ones win)

layout:
  indent:
    size: 2                           # your own differences from the template
```

- A value with no `/` and no `.yaml` suffix is the **name of an installed template** (`ai` → `ai.yaml`). They live in the [`templates/`](templates) folder of the repository and are installed next to the binary (Homebrew and the release archives do this; `make install` too), so you never need to know where. Lookup order: `$PG_PROCRUSTES_TEMPLATES` (a directory or a `:`-separated list), your user directory (`~/.config/pg_procrustes/templates`, `~/Library/Application Support/pg_procrustes/templates` on macOS, `%AppData%\pg_procrustes\templates` on Windows), then `templates/` next to the binary and `../share/pg_procrustes/templates`.
- Anything else is a **file**; relative paths are taken from the file that contains the `template:` line, so a shared company template is just a file you keep in a repository of your own (a submodule or a copy works too). Templates are ordinary config files and may use `template:` themselves; cycles are reported as errors, and so is a config that needs more than 100 template files.
- Maps are merged key by key; any other value, lists such as `exceptions` included, is replaced.
- `pg_procrustes --list-templates` shows what is installed, `pg_procrustes --print-config` shows the result with every option and the files it was built from.

Shipped templates (more can be added by dropping a file into `templates/`):

| Name | What it is |
|---|---|
| `postgresql` | Roughly what PostgreSQL itself prints (pg_dump, `psql \d+`): upper-case keywords, lower-case identifiers and types, `::` casts, `<>`, four-space indent, first list item on the keyword line. |
| `ai` | Lean for LLM prompts and context: lower case, short type names, no padding or alignment, two-space indent (function bodies too, tabs converted), redundant words (`AS`, `ASC`, `public.`) removed. |
| `modern` | Readable with syntax highlighting on a wide screen, friendly to git and AI: lower-case keywords, one column per line with leading commas and `AND`/`OR` (a change touches one line), no alignment padding, short types, `::` casts, `!=`, two-space indent, 140 columns. |

The [Config Builder](https://pg_procrustes.80.cz/config-builder.html) offers the same templates and can write a short file (`template: ai` plus your differences).

### Keyword and identifier casing

```yaml
reserved_keywords:
  case: upper     # upper | lower | capitalize | preserve  (SELECT, FROM, WHERE, …)

keywords:
  case: upper     # upper | lower | capitalize | preserve  (ANALYZE, CASCADE, VERBOSE, …)

data_types:
  case: lower     # upper | lower | capitalize | preserve
  form: long      # preserve | long | short | long_no_space
                  #   long:          character varying, double precision
                  #   short:         varchar, float8, timestamptz
                  #   long_no_space: integer, bigint, varchar (no multi-word forms)

literals:
  case: upper     # upper | lower | capitalize | preserve  (TRUE, FALSE, NULL)

operators:
  case: upper     # upper | lower | capitalize | preserve  (AND, OR, NOT, IN, IS, LIKE, …)

schemas:
  case: lower     # upper | lower | capitalize | preserve
tables:
  case: lower     # upper | lower | capitalize | preserve
functions:
  case: lower     # upper | lower | capitalize | preserve  (now(), count(), my_func(), …)
conditional_functions:
  case: upper     # upper | lower | capitalize | preserve  (COALESCE, NULLIF, GREATEST, LEAST)
system_functions:
  case: upper     # upper | lower | capitalize | preserve  (CURRENT_DATE, SESSION_USER, …)
builtin_functions:
  case: ""        # "" (same as functions) | upper | lower | capitalize | preserve
                  # PostgreSQL built-ins (count, sum, lower, date_trunc, …); other functions follow `functions`
  # exceptions: [jsonb_set]
aliases:
  case: lower     # upper | lower | capitalize | preserve
  as: add         # add | preserve | remove
columns:
  case: lower     # upper | lower | capitalize | preserve

plpgsql_variables:
  case: upper     # upper | lower | capitalize | preserve
                  # Controls PL/pgSQL runtime values: NEW, OLD, EXCLUDED (ON CONFLICT),
                  # FOUND, TG_OP, TG_TABLE_NAME, TG_TABLE_SCHEMA, TG_NAME, TG_WHEN,
                  # TG_LEVEL, TG_NARGS, TG_ARGV, TG_RELID, TG_RELNAME, TG_EVENT, TG_TAG,
                  # SQLSTATE, SQLERRM, ROW_COUNT, PG_CONTEXT, PG_EXCEPTION_DETAIL,
                  # PG_EXCEPTION_HINT, PG_EXCEPTION_CONTEXT, RETURNED_SQLSTATE,
                  # MESSAGE_TEXT, PG_DATATYPE_NAME, PG_ROUTINE_OID.
                  # When omitted, NEW/OLD follow keywords.case; TG_*/FOUND are left as-is.

plpgsql_keywords:
  case: upper     # upper | lower | capitalize | preserve
                  # Controls PL/pgSQL-only statement keywords that the PostgreSQL scanner
                  # does not classify as reserved or unreserved keywords and therefore
                  # receive no transformation from the keywords/reserved_keywords rules:
                  # RAISE, PERFORM, ELSIF, ELSEIF, FOREACH, REVERSE, SLICE, EXIT, LOOP,
                  # WHILE, OPEN, ASSERT, EXCEPTION (as RAISE severity / handler keyword),
                  # DEBUG, INFO, NOTICE, WARNING, QUERY (after RETURN), GET [STACKED] DIAGNOSTICS,
                  # CONSTANT and ALIAS in declarations.
                  # When omitted these keywords are written exactly as they appear in source.
```

Every casing section accepts an optional `exceptions` list. Words that match an
exception (comparison is case-insensitive) are left exactly as written in the
source — the `case` rule is not applied to them.

```yaml
# Example: NAME is a PostgreSQL built-in type that doubles as a keyword.
# Keep it uppercase even though data_types.case is lower.
data_types:
  case: lower
  exceptions:
    - NAME

# Example: preserve the exact capitalisation of two non-standard keywords.
keywords:
  case: upper
  exceptions:
    - someThing
    - AnotherWord
```

`exceptions` is available on every casing section: `reserved_keywords`,
`keywords`, `data_types`, `literals`, `operators`, `schemas`, `tables`,
`functions`, `conditional_functions`, `system_functions`, `aliases`, `columns`,
`plpgsql_variables`, and `plpgsql_keywords`.

### Punctuation and spacing

```yaml
trailing_whitespace: strip   # strip | preserve

semicolons: preserve         # preserve | add | remove

inequality_op: c             # preserve | ansi | c
plpgsql_assignment: preserve # preserve | colon_equals | equals   (PL/pgSQL x := 1 / x = 1 and DECLARE defaults;
                             #   named arguments f(a := 1), comparisons, UPDATE … SET and cursor queries are not touched)
                             #   ansi: always use <>
                             #   c:    always use !=

plpgsql_into: preserve       # preserve | after_list   (PL/pgSQL SELECT INTO target before the select list;
                             #   after_list: SELECT INTO x * FROM t → SELECT * INTO x FROM t, also INTO STRICT a, b)

join_form: preserve          # preserve | short | long
                             #   short: JOIN, LEFT JOIN, FULL JOIN
                             #   long:  INNER JOIN, LEFT OUTER JOIN, FULL OUTER JOIN

operator_spacing: normalize  # preserve | normalize | compact
                             #   normalize: exactly one space around = != <> < > <= >= ||
                             #   compact:   no spaces around = != <> < > <= >= ||

arithmetic_spacing: preserve # preserve | normalize | compact   (default: preserve — leaves spacing untouched)
                             #   normalize: exactly one space around binary + - * / % ^   (a + b, x * 2)
                             #   compact:   no spaces around binary + - * / % ^           (a+b, x*2)
                             #   Only operators that are provably binary are changed; unary signs (x = -1),
                             #   wildcards (SELECT *, count(*), t.*) and %TYPE are never touched.

syntax_errors: fail          # fail | skip | ignore
                             #   fail:   refuse SQL that does not parse — nothing is written, every bad statement is
                             #           reported as file:line:col and the exit status is 1 (default)
                             #   skip:   format the statements that parse, leave the bad ones exactly as written and
                             #           warn about them (psql meta-commands such as \set are always left as written)
                             #   ignore: token-level formatting without any syntax check (output is only guaranteed
                             #           safe for valid SQL). Override per run with --syntax-errors.

output_check: fail           # fail | skip | off
                             #   fail:   after formatting, the parse tree of the result (made by PostgreSQL's own
                             #           parser) is compared with that of the input; if they differ the formatter
                             #           would have changed what the SQL means, so nothing is written and the
                             #           statement and the difference are reported (a bug of pg_procrustes: please
                             #           report it). Function bodies are compared as well (PL/pgSQL through the
                             #           PL/pgSQL parser). Spellings an option rewrites on purpose are accepted only
                             #           while that option is on: order_asc, data_types.form, not_in,
                             #           schema_qualification (default)
                             #   skip:   the same comparison per statement: a statement whose result would have another
                             #           tree is left exactly as written and reported as a warning (file:line:col),
                             #           the others are formatted. Fits an editor or a batch run better than fail.
                             #   off:    no comparison. Override per run with --output-check.

comma_spacing: normalize     # preserve | normalize | compact
                             #   normalize: one space after comma, none before
                             #   compact:   no spaces around commas

cast_spacing: preserve       # preserve | remove
                             #   remove: no blanks around the cast operator (x :: int → x::int)

blank_lines: preserve        # preserve | max_3 | max_2 | max_1

blank_lines_between_statements: preserve   # preserve | 0 .. 10
                             #   N: exactly N blank lines between statements (after the ';', and after a
                             #      comment on the same line); comments directly above a statement stay with
                             #      it. psql meta-commands and the text after the last statement are not touched.
statement_break: preserve                 # preserve | always
                             #   always: statements that share a line (select 1; select 2;) start on a line of
                             #           their own; a comment on the line of a ';' stays with its statement,
                             #           blank lines are not touched (blank_lines_between_statements also
                             #           separates them and takes precedence)

line_endings: preserve       # preserve | lf | crlf
                             #   preserve: keep the input's style (CRLF if most line breaks are CRLF, CR if most
                             #             are a lone CR); line breaks inside string literals
                             #             stay exactly as written
                             #   lf / crlf: convert — also inside multi-line string literals

comments:
  space_after_marker: preserve   # preserve | add     (--note → -- note; "-----", "--+", "--!" are left alone)
  align_trailing: preserve       # preserve | align | none   (align: trailing -- comments of consecutive lines start in one column;
                                 #                     a single trailing comment is left alone; none: exactly one space before each)

paren_spacing: remove        # preserve | add | remove
call_paren_spacing: preserve # preserve | add | remove  (space between a function name and "(":
                             #                           count (*) vs count(*); only function calls, not IN (…) or VALUES (…))
keyword_paren_spacing: preserve # preserve | add | remove  (space between a keyword or operator word and its "(":
                             #                           IF (a), AND (b), IN (1, 2), VALUES (1, 2), EXISTS (SELECT …); add also puts
                             #                           a space between ")" and the keyword after it: IF (a) THEN, (a) AND (b))

quoted_identifiers: remove_safe  # preserve | remove_safe

schema_qualification: preserve   # preserve | remove_public

cast_style: preserve         # preserve | operator
                             #   operator: always use x::type (CAST(x AS type) → x::type)

order_asc: preserve          # preserve | add | remove
                             #   add:    make ASC explicit in ORDER BY
                             #   remove: strip redundant ASC

not_in: preserve             # preserve | not_in | not_equals_all
                             #   not_in:        always use NOT IN (...)
                             #   not_equals_all: always use <> ALL (...)
```

### Layout

The `layout` section controls line breaks and indentation. `layout.mode` says whether they are touched at all:

- `preserve` (default without a template): line breaks and indents stay as written; only the rules outside `layout` apply (casing, spacing, operators, …). The other `layout` options have no effect.
- `format` (used by the templates): the layout is computed from the SQL and the options alone. The line breaks and indents of the input play no part, so a statement comes out the same however it was typed. Comments stay with the code they stand at, blank lines between statements stay. A PL/pgSQL body that is not understood (`#variable_conflict` lines, incomplete code) keeps its layout.

It is all or nothing: there is no way to have, say, only `CASE` or only the indentation formatted. A config that sets `layout` options without a `mode` is an error, not silently ignored. To use a template for its casing and spacing alone, put `layout: {mode: preserve}` below `template:`.

With `format` these options do not take `preserve`, because the white space is written anew: `trailing_whitespace`, `statement_break`, `inline_spacing`, `paren_spacing`, `comma_spacing`, `cast_spacing` and `comments.align_trailing`. Left out, they are `strip`, `always`, `normalize`, `remove`, `normalize`, `remove` and `none`. `preserve` still works where there is something to keep: casing, spelling, the spacing of operators and in front of `(`, `blank_lines`, and in PL/pgSQL `declare_when_empty`, `end_semicolon` and the `blank_line_before` / `blank_line_after` options.

Blank lines right inside a PL/pgSQL block (after `BEGIN`, `THEN`, `LOOP`, before `ELSE`, `END`, …) are removed unless these options say `preserve` or `add`; blank lines between statements stay, up to `blank_lines`. The arguments of `json_build_object` / `jsonb_build_object` that do not fit on a line are written as one key and value per line.

```yaml
layout:
  mode: format               # preserve | format   (the values below are the defaults with format)
  line_length: 128           # target line length for auto-break decisions

  indent:
    size: 2                  # spaces per indent level (ignored when type: tab)
    type: spaces             # spaces | tab

  clauses:
    break: auto              # never | always | auto
    align: same              # same | indent | right
                             #   right = "river": keywords right-aligned on a common edge, content hangs after them
                             #   (use with content.first_item: inline; JOIN lines hang under the FROM content):
                             #     SELECT a.id,
                             #            a.name
                             #       FROM accounts AS a
                             #      WHERE a.id > 1
                             #   Only clauses that are broken join the river; each query of a UNION has its own width.
                             #   With indent.type: tab the indents are written with blanks
                             #   (tabs cannot hold the river's columns).
    # per-clause overrides (inherit from clauses.break / clauses.align when omitted):
    # from, join, where, group_by, having, window, order_by, limit, offset,
    # values, on_conflict, set, using, returning, with,
    # merge (MERGE INTO), merge_on (MERGE ON), when (MERGE WHEN … THEN)
    # Example:
    # join: { break: always }
    # limit: { break: never }

  content:
    break: auto              # never | always | auto
    align: indent            # same | indent
    first_item: break        # break | inline
                             #   break:  first item on new indented line (default)
                             #   inline: first item stays on keyword line, rest indented below
    align_aliases: none         # align | none   (SELECT list: align pads so every AS lines up, none leaves one space)
    align_set: none             # align | none   (SET list: align pads so every = lines up, none leaves one space)
                                #   both act on lists the layout puts one item per line (first_item: break);
                                #   items that take several lines are left alone
    comma_position: end         # end | start   (applies when a list is broken over lines)
                                #   end:   a,        start:   a
                                #          b,                , b
                                #          c                 , c      (items stay aligned)
    logical_operator_position: start      # start | end   (AND / OR in broken conditions)
                                #   start: a = 1             end:   a = 1 AND
                                #          AND b = 2                b = 2 OR
                                #          OR  c = 3                c = 3
    join_on_position: auto        # auto | inline | newline   (ON of a JOIN)
                                #   auto:    newline when the JOIN is too long for its line, else inline
                                #   inline:  JOIN t ON a = b       newline: JOIN t
                                #            AND c = d                          ON a = b
                                #                                               AND c = d
                                #   JOIN itself is indented under FROM with clauses.join.align: indent.
    # per-section overrides (each inherits content.break / content.align / content.first_item when omitted;
    # join_on has no first_item: the first condition always follows ON):
    #   select_list    — SELECT column list (comma-split)
    #   where_conds    — WHERE conditions (AND/OR split)
    #   having_conds   — HAVING conditions (AND/OR split)
    #   join_on        — JOIN ON conditions (AND/OR split)
    #   group_list     — GROUP BY items (comma-split)
    #   order_list     — ORDER BY items (comma-split)
    #   window_list    — WINDOW definitions (comma-split)
    #   set_list       — UPDATE SET assignments (comma-split)
    #   insert_columns — INSERT INTO table (col1, col2, …) column list
    #   values_list    — VALUES row tuples (each tuple is one item)
    #   returning_list — RETURNING items (comma-split)
    #   with_list      — WITH CTE definitions (comma-split)
    #   merge_on       — MERGE ON conditions (AND/OR split)
    #   when_actions   — MERGE WHEN … THEN: action on its own line below THEN
    #                    (default: auto; does not inherit content.break)
    # Example:
    # where_conds:    { break: always }
    # having_conds:   { break: always, first_item: inline }
    # select_list:    { break: always, first_item: inline }
    # insert_columns: { break: always, first_item: inline }
    # returning_list: { break: always, first_item: inline }
    # with_list:      { break: always }

  union:
    blank_line: none         # none | before | after | both

  subquery:
    break: auto              # never | always | auto   — (select …), (with …), (values …), CTE bodies
                             #   always: "(" stays on its line, the body is laid out one level deeper with the
                             #           same rules, ")" gets its own line
                             #   never:  join the subquery onto one line;  auto: open only those on a line
                             #           longer than line_length.

  ddl:
    create_table:
      break: auto              # never | always | auto
                               #   always: one column / constraint per line, ")" on its own line
                               #           CREATE TABLE t (
                               #              id bigint NOT NULL,
                               #              note text
                               #           ) WITH (fillfactor = 70);
                               #   never:  collapse to one line (not with a -- comment inside)
                               #   auto:   break when the statement is longer than line_length
      align: none              # none | types | all   (only when the list is broken)
                               #   none:  one space between name, type and constraints
                               #   types: pad names so the types line up
                               #   all:   pad names and types so the constraints line up too
                               #          Table constraints (CONSTRAINT …, PRIMARY KEY (…), …) are not aligned.
    alter_table:
      break: auto              # never | always | auto
                               #   always: one action per line below ALTER TABLE name
                               #   auto:   break when there is more than one action or the statement
                               #           is longer than line_length
                               #   (comma_position and indent size apply to both)
      constraints: auto        # always | auto   (ADD [CONSTRAINT name] PRIMARY KEY | FOREIGN KEY | UNIQUE | CHECK)
                               #   always: the parts of the constraint each on a line below the action
                               #           ALTER TABLE t
                               #              ADD CONSTRAINT fk
                               #                 FOREIGN KEY (a)
                               #                 REFERENCES u (a)
                               #                 ON DELETE CASCADE;
                               #   auto:   only when the statement is longer than line_length
    create_function:
      params: auto             # never | always | auto   (CREATE FUNCTION / PROCEDURE parameter list)
                               #   always: one parameter per line, ")" on its own line
                               #           CREATE FUNCTION f(
                               #              a integer,
                               #              b text
                               #           )
                               #   auto:   break when the header is longer than line_length
      options: auto            # never | always | auto   (RETURNS, LANGUAGE, STABLE, SECURITY DEFINER,
                               #   SET …, AS body each on its own line; never: all on one line)
    create_index:
      break: auto              # never | always | auto
                               #   always: ON, USING, INCLUDE, WITH (…), TABLESPACE and WHERE each on an indented line
                               #           CREATE INDEX idx
                               #              ON t
                               #              USING btree (a, b)
                               #              WHERE a > 1;
                               #   never:  collapse to one line;  auto: break when longer than line_length
    create_view:
      columns: auto            # never | always | auto   (CREATE [MATERIALIZED] VIEW v (a, b, …) AS …)
                               #   always: one column name per line, ")" on its own line
                               #           CREATE VIEW v (
                               #              a,
                               #              b
                               #           ) AS
                               #   never:  one line;  auto: break when the header is longer than line_length
    create_trigger:
      break: auto              # never | always | auto   (CREATE [CONSTRAINT | EVENT] TRIGGER)
                               #   always: timing/events, ON, FROM, REFERENCING, FOR EACH, WHEN, [NOT] DEFERRABLE
                               #           and EXECUTE each on an indented line
                               #           CREATE TRIGGER trg
                               #              AFTER INSERT OR UPDATE
                               #              ON t
                               #              FOR EACH ROW
                               #              EXECUTE FUNCTION f();
    create_policy:
      break: auto              # never | always | auto   (ON, AS, FOR, TO, USING, WITH CHECK each on a line)
    grant:
      break: auto              # never | always | auto   (GRANT and REVOKE: ON, TO / FROM, WITH …, GRANTED BY,
                               #   CASCADE each on a line; the privilege and object lists stay as written)
    create_type:
      break: auto              # never | always | auto   (CREATE TYPE … AS ENUM (…) / AS (…): one entry per line)
    create_sequence:
      break: auto              # never | always | auto   (CREATE / ALTER SEQUENCE: AS, INCREMENT, MINVALUE,
                               #   MAXVALUE, START, RESTART, CACHE, CYCLE, OWNED BY each on a line)
    create_partition:
      break: auto              # never | always | auto   (CREATE TABLE … PARTITION OF: PARTITION OF, FOR VALUES,
                               #   PARTITION BY, WITH, TABLESPACE each on a line)
    drop:
      break: auto              # never | always | auto   (DROP TABLE / VIEW / INDEX / … with several objects:
                               #   one per line, CASCADE / RESTRICT on a line of its own; needs more than one object)
    create_domain:
      break: auto              # never | always | auto   (DEFAULT, COLLATE, NOT NULL, CONSTRAINT / CHECK each on a line)
    create_extension:
      break: auto              # never | always | auto   (WITH SCHEMA, VERSION, CASCADE each on a line)

  case:
    break: auto              # never | always | auto
                             #   never:   collapse CASE…END to single line
                             #   always:  expand WHEN/ELSE/END onto separate lines
                             #   auto:    expand when flat CASE length > line_length
    indent: indent           # none | indent
                             #   indent: WHEN/ELSE indented one level relative to CASE
                             #   none:   WHEN/ELSE at same level as CASE
```

#### Clause breaking

`clauses.break: auto` breaks all clauses when the full flat statement length exceeds `line_length`. Breaking is all-or-none — either every clause breaks or none do. They also break when an option always breaks the items of one of them (`content.select_list.break: always`).

```sql
-- auto, line_length: 80
SELECT u.id, u.name
FROM users u
INNER JOIN orders o ON o.user_id = u.id
WHERE u.active = TRUE
ORDER BY u.name
```

#### Content breaking

`content.break: auto` breaks the items inside a clause when that clause's content length exceeds `line_length`. SELECT list splits at commas; WHERE/HAVING/JOIN conditions split at AND/OR (keyword placed at start of continuation line).

`content.first_item` controls where the first item lands when breaking occurs. `inline` keeps it on the clause keyword line; `break` (default) puts every item on its own line.

```sql
-- select_list: { break: always }       -- select_list: { break: always, first_item: inline }
SELECT                                  SELECT u.id,
   u.id,                                   u.name,
   u.name,                                 u.email
   u.email

-- where_conds: { break: always }       -- where_conds: { break: always, first_item: inline }
WHERE                                   WHERE u.active = TRUE
   u.active = TRUE                         AND u.account_type = 'premium'
   AND u.account_type = 'premium'

-- having_conds: { break: always, first_item: inline }
HAVING count(*) > 5
   AND avg(salary) > 50000

-- returning_list: { break: always, first_item: inline }
RETURNING id,
   name,
   created_at

-- with_list: { break: always }
WITH
   cte1 AS (SELECT id FROM t),
   cte2 AS (SELECT name FROM t2)

-- insert_columns: { break: always, first_item: inline }
INSERT INTO users (id,
   name,
   email)
```

#### CASE expressions

`case.break: always` expands SQL `CASE…END` expressions in SELECT, WHERE, and other clauses:

```sql
-- before
SELECT CASE WHEN status = 'active' THEN 1 WHEN status = 'pending' THEN 0 ELSE -1 END FROM t

-- after (break: always, indent: indent)
SELECT CASE
  WHEN status = 'active' THEN 1
  WHEN status = 'pending' THEN 0
  ELSE -1
END
FROM t
```

`case.break: auto` expands CASE only when the flat `CASE…END` length exceeds `line_length`.

### PL/pgSQL formatting

Dollar-quoted function and procedure bodies are formatted recursively using the same keyword-casing and spacing rules as regular SQL. The `layout.dollar_quote.plpgsql` section additionally controls the block structure.

```yaml
layout:
  mode: format
  dollar_quote:
    newline_after_open: auto        # auto | add | remove  (auto: unless the body is one short SQL statement)
    newline_before_close: auto      # auto | add | remove

    plpgsql:
      keyword_indent: none          # none | indent  (DECLARE/BEGIN/END indent)
      declare_when_empty: preserve  # preserve | remove   (a DECLARE without declarations)
      end_semicolon: preserve       # preserve | add | remove   (semicolon after final END)

      declare:
        indent: indent              # none | indent  (DECLARE body lines)
        blank_line_before: remove
        blank_line_after: remove

      begin_body:
        indent: indent              # indent: nested BEGIN … END blocks included
        blank_line_before: remove
        blank_line_after: remove

      control_flow:
        if:
          body_indent: indent       # none | indent
          blank_line_before: remove_inside
          blank_line_after: remove

        loop:
          body_indent: indent
          blank_line_before: remove_inside
          blank_line_after: remove

        case:
          simple:                        # CASE expr WHEN value THEN …
            when_indent: indent          # none | indent
            then_break: auto             # never | always | auto
            then_indent: none            # none | indent
            body_break: always           # never | always | auto
            body_indent: indent          # none | indent
            blank_line_before: remove
            blank_line_after: remove
          searched:                      # CASE WHEN condition THEN …
            when_indent: indent
            then_break: auto
            then_indent: none
            body_break: always
            body_indent: indent
            blank_line_before: remove
            blank_line_after: remove
```

#### IF blocks

| Setting | Effect |
|---|---|
| `body_indent: indent` | Body normalised to IF depth + 1 |
| `blank_line_before: add` | Blank line before each IF / ELSIF / ELSE / END IF keyword |
| `blank_line_before: remove_inside` | No blank line before ELSIF / ELSE / END IF, one before IF itself stays (default; also for LOOP) |
| `blank_line_after: add` | Blank line after THEN / ELSE (before body) |

```sql
-- body_indent: indent
BEGIN
   IF x = 1 THEN
      y := 'a';
   ELSIF x = 2 THEN
      y := 'b';
   ELSE
      y := 'c';
   END IF;
END
```

#### LOOP blocks

Same settings as IF. Covers plain `LOOP`, `FOR i IN … LOOP`, `FOR rec IN SELECT … LOOP`, and `WHILE cond LOOP`. A loop header that is too long is broken: the query of `FOR … IN query` goes below it.

```sql
-- loop.body_indent: indent, loop.blank_line_after: add
BEGIN
   FOR i IN 1..10 LOOP

      total := total + i;
   END LOOP;
END
```

#### CASE statements

Two independent configs — `simple` (value-based) and `searched` (condition-based):

| Setting | Values | Effect |
|---|---|---|
| `when_indent` | `none` | WHEN/ELSE at same depth as CASE |
| | `indent` | WHEN/ELSE one level deeper than CASE |
| `then_break` | `never` | WHEN val THEN stays on one line |
| | `always` | THEN on its own line |
| | `auto` | Breaks if `WHEN val THEN body` exceeds `line_length` |
| `then_indent` | `none` | THEN at same depth as WHEN |
| | `indent` | THEN one level deeper than WHEN |
| `body_break` | `never` | Body on same line as THEN |
| | `always` | Body on new line after THEN |
| | `auto` | Same line for single stmt, new line for multiple stmts |
| `body_indent` | `indent` | Body normalised to target depth |

**Compact style** (`then_break: never`, `body_break: never`, `when_indent: indent`):

```sql
BEGIN
   CASE status
      WHEN 'active' THEN result := 1;
      WHEN 'pending' THEN result := 0;
      ELSE result := -1;
   END CASE;
END
```

**Expanded style** (`when_indent: none`, `then_break: always`, `then_indent: indent`, `body_break: always`, `body_indent: indent`):

```sql
BEGIN
   CASE
   WHEN status = 'active'
      THEN
         result := 1;
   WHEN status = 'pending'
      THEN
         result := 0;
   ELSE
      result := -1;
   END CASE;
END
```

**Auto style** (`then_break: auto`, `body_break: auto`) collapses short branches and expands long ones, using `line_length` as the threshold.

The `control_flow` settings apply equally to the EXCEPTION section body — IF, LOOP, and CASE blocks inside exception handlers are formatted with the same rules.

## Upgrading from 0.7

0.8 is **not fully backward compatible**: the engine that breaks lines and indents was replaced. Up to 0.7.1 every `layout` option worked on its own on the line breaks of the input. Now the layout is either kept as written (`layout.mode: preserve`) or computed as a whole (`layout.mode: format`).

| Your config | What to do |
|---|---|
| has no `layout` section and no template | Nothing. Line breaks and indents stay as written. A few words are cased or get their `AS` where 0.7 missed them. |
| starts from a shipped template (`template: postgresql`, …) | If you downloaded the templates with `--install-templates`, run it again: the ones of 0.7 are refused. Then reformat your files once. |
| has a `layout` section to format with | Add `mode: format`, delete options with the value `preserve` and the removed ones (below), reformat your files once. |
| has a `layout` section, but everything in it is `preserve` | Delete the section. |

Before, with 0.7:

```yaml
layout:
  line_length: 100
  indent:
    size: 2
    normalize: change      # removed
  clauses:
    break: auto
  case:
    break: preserve        # no preserve any more
```

After, with 0.8:

```yaml
layout:
  mode: format             # new, required
  line_length: 100
  indent:
    size: 2
  clauses:
    break: auto
```

A config that needs a change is refused with an error that names the option and says what to do; nothing is ignored silently and no file is touched. `pg_procrustes --print-config` shows the result, `pg_procrustes --diff` what it does to your files. Commit the one-time reformatting separately (and list it in `.git-blame-ignore-revs`).

- **Formatting only a part of the layout** (only `CASE`, only PL/pgSQL blocks, only the indentation) is not possible any more. For casing and spacing alone use `layout: {mode: preserve}`, also below a `template:`.
- **`preserve`** is no value of a layout option any more, except for `declare_when_empty`, `end_semicolon` and the `blank_line_before` / `blank_line_after` options of PL/pgSQL. With `mode: format` some options outside `layout` do not take it either (see [Layout](#layout)).
- **Removed**: `indent.normalize` and `indent.remainder` (the indentation is always written anew), `content.wrap_expressions` (what is too long is always broken), `clauses.exception` and `content.join_on.first_item` (no effect), `declare_when_empty: add`.
- **Stricter checks**: a value an option does not know and a second YAML document in a config are errors now, and so are file arguments that match no `.sql` file (before, the program read stdin).

To stay on the old layout, pin the version: `go install github.com/heptau/pg_procrustes/cmd/pg_procrustes@v0.7.1`.

## Troubleshooting

**Config file not found**

pg_procrustes walks up from the *directory of each SQL file* (for stdin: from the directory of `--stdin-filepath`, else from the current working directory) and, if that finds nothing, from the current working directory. Check which file is used with `pg_procrustes --print-config path/to/file.sql`, or use `-c path/to/.pg_procrustes.yaml` to point at the config explicitly.

**Dollar-quoted block is not formatted**

Only blocks tagged as `$$ … $$ LANGUAGE plpgsql` (or `LANGUAGE plpgsql` anywhere on the same `CREATE FUNCTION/PROCEDURE` statement) are treated as PL/pgSQL and reformatted recursively. Other dollar-quoted strings (`$$plain text$$`, `$tag$…$tag$`) are passed through unchanged.

**Quoted identifiers are not removed**

`quoted_identifiers: remove_safe` only removes double quotes when the identifier is all-lowercase, contains no spaces or special characters, and is not a PostgreSQL keyword other than the plain-identifier kind (reserved words and the column-name / function-name classes such as `"substring"`, `"left"`, `"float"` keep their quotes). Identifiers that fail any of these checks keep their quotes.

**Formatter returns an error on valid SQL**

pg_procrustes uses the native PostgreSQL parser (`libpg_query`). SQL that the parser rejects — including some procedural extensions or very new syntax — cannot be formatted. Please open an issue with a minimal reproducer.

**`output changed the parse tree` / the file is not written**

The output check (see *The output check*) found that formatting would have changed what a statement means. This is a formatter bug. Run with `--output-check skip` to format everything else and leave that statement as written, or `--output-check off` to turn the check off for one run, and report the statement.

**Output is not idempotent**

The formatter guarantees idempotence: running it twice on the same file should produce no further changes. If a second run changes the output, that is a bug — please open an issue.

**Performance on large files**

Parsing is done once per `Format()` call via the PostgreSQL C parser, so throughput scales linearly with file size. Files with many complex PL/pgSQL bodies are slower because each dollar-quoted block is parsed and formatted as a separate pass.

## Status

Actively developed, and still before 1.0: options and their defaults may change between minor versions (the [changelog](CHANGELOG.md) says how). The output check is there so that a formatter bug cannot change what your SQL means; please [report](https://github.com/heptau/pg_procrustes/issues) what it refuses, and any output that changes on a second run.

## License

MIT
