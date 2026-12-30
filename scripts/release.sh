#!/usr/bin/env bash
set -euo pipefail
# =============================================================================
# release.sh — Test, build the macOS archives, tag and push, and upload the
#              archives to a draft release. GitHub Actions (release.yml) builds
#              Linux and Windows, publishes the draft and updates the Homebrew
#              tap. macOS is built here because GitHub often has no macOS runner
#              (0.7.1 came out without it).
#
# Called by: make release  (version already bumped by prepare_release.sh)
#            release.sh --check               (can this machine release? changes nothing)
#            make release-local          (builds the current platform only, no git)
# =============================================================================

MODE="${1:-}"

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$DIR/.."

VERSION="${VERSION:-$(cat VERSION | tr -d '\r\n')}"

# ── Guard: the macOS archives need a Mac, the upload needs gh ─────────────────
if [[ "$MODE" != "--local" ]]; then
  if [[ "$(uname -s)" != "Darwin" ]]; then
    echo "Error: a release has to be made on macOS (it builds the macOS archives)." >&2
    exit 1
  fi
  if [[ ! "$(gh repo view --json viewerPermission -q .viewerPermission 2>/dev/null)" =~ ^(ADMIN|MAINTAIN|WRITE)$ ]]; then
    echo "Error: gh is missing or cannot write to this repository (see gh auth status)." >&2
    exit 1
  fi
  [[ "$MODE" == "--check" ]] && exit 0
fi

echo "pg_procrustes release — v${VERSION} (${MODE:-full})"
echo ""

# ── Tests ─────────────────────────────────────────────────────────────────────
if [[ -z "${SKIP_TESTS:-}" ]]; then
  echo "==> Running linter..."
  make --no-print-directory lint
  echo "==> Running tests..."
  go test ./... -count=1
  echo ""
fi

# ── Local mode ────────────────────────────────────────────────────────────────
if [[ "$MODE" == "--local" ]]; then
  echo "==> Building current platform artifact..."
  scripts/build_release.sh
  echo ""

  HOST_OS="$(go env GOOS)"
  HOST_ARCH="$(go env GOARCH)"
  if [[ "$HOST_OS" == "windows" ]]; then
    ARCHIVE="dist/pg_procrustes-${VERSION}-${HOST_OS}-${HOST_ARCH}.zip"
  else
    ARCHIVE="dist/pg_procrustes-${VERSION}-${HOST_OS}-${HOST_ARCH}.tar.gz"
  fi

  echo "==> Verifying..."
  [[ -f "$ARCHIVE" ]] || { echo "Error: archive not found: $ARCHIVE"; exit 1; }
  echo "    OK  $ARCHIVE"
  echo ""
  echo "Local build ready. Inspect dist/ before running:"
  echo "  make release"
  exit 0
fi

# ── Full release mode ─────────────────────────────────────────────────────────

# Guard: uncommitted changes (prepare-release should have committed)
if ! git diff --quiet || ! git diff --cached --quiet; then
  echo "Error: uncommitted changes present. Run 'make prepare-release'" >&2
  echo "first, or commit/stash manually." >&2
  exit 1
fi

# Guard: tag must not already exist on remote
if git ls-remote --tags origin "refs/tags/v${VERSION}" | grep -q .; then
  echo "Error: tag v${VERSION} already exists on remote. Bump VERSION and try again." >&2
  exit 1
fi

# Tag
echo "==> Building the macOS archives..."
# with the current stable Go, like CI: its standard library ends up in the binaries
GOTOOLCHAIN="$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -n 1)"
export GOTOOLCHAIN
rm -rf dist
GOOS=darwin GOARCH=arm64 scripts/build_release.sh
GOOS=darwin GOARCH=amd64 scripts/build_release.sh

echo "==> Tagging v${VERSION}..."
if git tag -l "v${VERSION}" | grep -q .; then
  echo "    Local tag v${VERSION} already exists — reusing."
else
  git tag -a "v${VERSION}" -m "pg_procrustes v${VERSION}"
fi

echo "==> Pushing tag v${VERSION}..."
git push origin "v${VERSION}"
echo ""

# CI needs minutes for its tests before it looks for the release, so this comes first.
echo "==> Creating the draft release with the macOS archives..."
gh release create "v${VERSION}" --draft --verify-tag --title "pg_procrustes v${VERSION}" --notes "" \
  dist/pg_procrustes-"${VERSION}"-darwin-*.tar.gz
echo ""

echo "======================================================================"
echo "  Tag pushed: v${VERSION}"
echo "  GitHub Actions release workflow is now running."
echo "  Monitor: https://github.com/heptau/pg_procrustes/actions"
echo ""
echo "  When complete:"
echo "    GitHub release: https://github.com/heptau/pg_procrustes/releases/tag/v${VERSION}"
echo "    Homebrew:       brew upgrade heptau/tap/pg-procrustes"
echo "======================================================================"
