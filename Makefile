BIN    := pg_procrustes
CMD    := ./cmd/pg_procrustes
OUTDIR := build

# Version baked into local builds comes from the VERSION file. `make release`
# / `make prepare-release` ask for the NEW version interactively (or take
# VERSION=X.Y.Z from the command line / environment).
APP_VERSION := $(shell cat VERSION)

LDFLAGS := -ldflags "-s -w -X main.version=$(APP_VERSION)"

.DEFAULT_GOAL := help

.PHONY: builder-templates builder-examples help build test test-update sweep sweep-full sweep-failures corpus-select bench lint fmt install install-hooks clean \
        build-darwin-arm64 build-darwin-amd64 \
        build-linux-amd64 build-linux-arm64 \
        build-windows-amd64 build-windows-arm64 \
        build-all release-local prepare-release release llms

help: ## Show this help
	@echo "pg_procrustes — PostgreSQL SQL formatter"
	@echo ""
	@echo "Usage: make <target>"
	@echo ""
	@awk 'BEGIN {FS = ":.*##"} /^[a-zA-Z_-]+:.*##/ { printf "  %-24s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

# ── local build ───────────────────────────────────────────────────────────────

build: builder-templates ## Build binary for the current platform → build/pg_procrustes
	@mkdir -p $(OUTDIR)
	go build $(LDFLAGS) -o $(OUTDIR)/$(BIN) $(CMD)

# The binary finds installed templates in ../share/pg_procrustes/templates (and templates/ next
# to it), so `template: name` works wherever PREFIX points.
PREFIX ?= $(shell go env GOPATH)

install: ## Install the binary and templates/ under PREFIX (default $GOPATH): bin/ and share/pg_procrustes/templates/
	@mkdir -p $(PREFIX)/bin $(PREFIX)/share/pg_procrustes/templates
	go build $(LDFLAGS) -o $(PREFIX)/bin/$(BIN) $(CMD)
	cp templates/*.yaml $(PREFIX)/share/pg_procrustes/templates/

# ── tests / quality ───────────────────────────────────────────────────────────

test: ## Run all tests
	go test ./... -count=1

test-update: ## Regenerate golden want.sql files (run after intentional formatter changes)
	go test ./formatter/... -run TestGolden -update

sweep: ## Option sweep, pairwise cover of all options on the small corpus (seconds)
	go test ./internal/sweep/ -count=1 -short

sweep-full: ## Option sweep, also every single option value
	go test ./internal/sweep/ -count=1

sweep-failures: ## Only the shrunk failures saved by earlier sweeps (internal/sweep/testdata/failures)
	go test ./internal/sweep/ -count=1 -run FailuresOnly -v

# Rebuilds the corpus of the sweep from big .sql collections (needs a coverage-instrumented build):
#   make corpus-select DIRS="pg=$$HOME/Code/pg/src/test schema=/path/to/sql"
CORPUS_PKG := github.com/heptau/pg_procrustes
corpus-select: ## Pick the statements of DIRS ("label=dir ...") that reach all the code → internal/sweep/testdata/corpus
	@test -n "$(DIRS)" || { echo 'usage: make corpus-select DIRS="label=dir label=dir"'; exit 2; }
	go build -cover -covermode=atomic -coverpkg=$(CORPUS_PKG)/formatter,$(CORPUS_PKG)/internal/canon,$(CORPUS_PKG)/config,command-line-arguments -o $(OUTDIR)/corpus_select scripts/corpus_select.go
	GOCOVERDIR=$$(mktemp -d) $(OUTDIR)/corpus_select $(DIRS)

bench: ## Run benchmarks
	go test ./formatter/... -run '^$$' -bench=. -benchmem

# Single source of truth for the linter version: CI reads it from here too (.github/workflows/ci.yml).
GOLANGCI_LINT_VERSION := v2.15.0
GOLANGCI_LINT := $(shell go env GOPATH)/bin/golangci-lint

lint: ## Run linter (installs the pinned golangci-lint into $GOPATH/bin if missing or a different version)
	@test "$$($(GOLANGCI_LINT) version --short 2>/dev/null)" = "$(GOLANGCI_LINT_VERSION:v%=%)" || { echo "==> Installing golangci-lint $(GOLANGCI_LINT_VERSION)..."; go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION); }
	$(GOLANGCI_LINT) run ./...

fmt: ## Format Go source files
	gofmt -w .

# ── cross-compilation ─────────────────────────────────────────────────────────

build-darwin-arm64: ## macOS Apple Silicon  → build/pg_procrustes-darwin-arm64
	@mkdir -p $(OUTDIR)
	GOOS=darwin  GOARCH=arm64 go build $(LDFLAGS) -o $(OUTDIR)/$(BIN)-darwin-arm64      $(CMD)

build-darwin-amd64: ## macOS Intel          → build/pg_procrustes-darwin-amd64
	@mkdir -p $(OUTDIR)
	GOOS=darwin  GOARCH=amd64 go build $(LDFLAGS) -o $(OUTDIR)/$(BIN)-darwin-amd64      $(CMD)

build-linux-amd64: ## Linux x86-64          → build/pg_procrustes-linux-amd64
	@mkdir -p $(OUTDIR)
	GOOS=linux   GOARCH=amd64 go build $(LDFLAGS) -o $(OUTDIR)/$(BIN)-linux-amd64       $(CMD)

build-linux-arm64: ## Linux ARM64           → build/pg_procrustes-linux-arm64
	@mkdir -p $(OUTDIR)
	GOOS=linux   GOARCH=arm64 go build $(LDFLAGS) -o $(OUTDIR)/$(BIN)-linux-arm64       $(CMD)

build-windows-amd64: ## Windows x86-64      → build/pg_procrustes-windows-amd64.exe
	@mkdir -p $(OUTDIR)
	GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o $(OUTDIR)/$(BIN)-windows-amd64.exe $(CMD)

build-windows-arm64: ## Windows ARM64       → build/pg_procrustes-windows-arm64.exe
	@mkdir -p $(OUTDIR)
	GOOS=windows GOARCH=arm64 go build $(LDFLAGS) -o $(OUTDIR)/$(BIN)-windows-arm64.exe $(CMD)

build-all: builder-templates build-darwin-arm64 build-darwin-amd64 \
           build-linux-amd64 build-linux-arm64 \
           build-windows-amd64 build-windows-arm64 ## Build raw binaries for all platforms → build/

# ── release ───────────────────────────────────────────────────────────────────

prepare-release: ## Ask for the new VERSION, test, roll CHANGELOG, bump VERSION, commit and push (no tag)
	@VERSION="$(VERSION)" scripts/prepare_release.sh

release-local: ## Test, build current platform archive, verify — no git, no push
	@VERSION="$(APP_VERSION)" scripts/release.sh --local

release: clean ## One step, on a Mac: ask for VERSION, test, bump + CHANGELOG, commit, build macOS, tag, push (CI builds the rest and publishes)
	@scripts/release.sh --check
	@VERSION="$(VERSION)" scripts/prepare_release.sh
	@SKIP_TESTS=1 scripts/release.sh

builder-templates: ## Regenerate docs/config-builder-templates.js from templates/*.yaml (add or remove a file there)
	@go run scripts/gen_builder_templates.go

builder-examples: builder-templates ## Regenerate docs/config-builder-examples.js with the real formatter
	@go run scripts/gen_builder_examples.go

llms: ## Regenerate docs/llms-full.txt from README.md and .pg_procrustes.yaml
	@scripts/gen_llms_full.sh

install-hooks: ## Use .githooks/ (pre-push: gofmt, lint, tests — same as CI) for this clone
	git config core.hooksPath .githooks
	@echo "pre-push hook active (skip once with: git push --no-verify)"

# ── cleanup ───────────────────────────────────────────────────────────────────

clean: ## Remove build and dist directories
	rm -rf $(OUTDIR) dist
