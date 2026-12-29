package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runMainEnv makes the test binary be the program, so the tests below run main() with real
// flags, streams and exit status.
const runMainEnv = "PG_PROCRUSTES_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type cliResult struct {
	stdout, stderr string
	code           int
}

func runCLI(t *testing.T, dir, stdin string, args ...string) cliResult {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), runMainEnv+"=1")
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	return cliResult{out.String(), errOut.String(), code}
}

// cliDir is a directory with a config that upper-cases the keywords.
func cliDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	all := map[string]string{".pg_procrustes.yaml": "reserved_keywords:\n  case: upper\n"}
	for name, text := range files {
		all[name] = text
	}
	for name, text := range all {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCLI(t *testing.T) {
	const in, out = "select 1;\n", "SELECT 1;\n"
	cases := []struct {
		name   string
		files  map[string]string
		stdin  string
		args   []string
		code   int
		stdout string   // exact, unless "*"
		stderr []string // substrings
	}{
		{name: "stdin", stdin: in, stdout: out},
		{name: "dash is stdin", stdin: in, args: []string{"-"}, stdout: out},
		{name: "file to stdout", files: map[string]string{"a.sql": in}, args: []string{"a.sql"}, stdout: out},
		{name: "check clean", files: map[string]string{"a.sql": out}, args: []string{"--check", "a.sql"}},
		{name: "check dirty", files: map[string]string{"a.sql": in}, args: []string{"--check", "a.sql"}, code: 1, stderr: []string{"a.sql: would be reformatted"}},
		{name: "check stdin", stdin: in, args: []string{"--check"}, code: 1, stderr: []string{"stdin would be reformatted"}},
		{name: "diff", files: map[string]string{"a.sql": in}, args: []string{"--diff", "a.sql"}, stdout: "--- a.sql\n+++ a.sql\n@@ -1,1 +1,1 @@\n-select 1;\n+SELECT 1;\n"},
		{name: "diff stdin", stdin: out, args: []string{"--diff"}},
		{name: "lines", stdin: "select 1;\nselect 2;\n", args: []string{"--lines", "2"}, stdout: "select 1;\nSELECT 2;\n"},
		{name: "lines range", stdin: "select 1;\nselect 2;\n", args: []string{"--lines", "1:2"}, stdout: "SELECT 1;\nSELECT 2;\n"},
		{name: "bad lines", stdin: in, args: []string{"--lines", "0"}, code: 1, stderr: []string{"--lines"}},
		{name: "reversed lines", stdin: in, args: []string{"--lines", "3:2"}, code: 1, stderr: []string{"END >= START"}},
		{name: "syntax error", stdin: "select from from;\n", code: 1, stderr: []string{"stdin:1:13: error:", "^"}},
		{name: "syntax error skipped", stdin: "select from from;\nselect 1;\n", args: []string{"--syntax-errors", "skip"}, stdout: "select from from;\nSELECT 1;\n", stderr: []string{"warning"}},
		{name: "bad syntax-errors value", stdin: in, args: []string{"--syntax-errors", "no"}, code: 1, stderr: []string{"--syntax-errors"}},
		{name: "bad output-check value", stdin: in, args: []string{"--output-check", "no"}, code: 1, stderr: []string{"--output-check"}},
		{name: "missing config", stdin: in, args: []string{"-c", "nope.yaml"}, code: 1, stderr: []string{"nope.yaml"}},
		{name: "config is a directory", stdin: in, args: []string{"-c", "."}, code: 1, stderr: []string{"is a directory"}},
		{name: "missing file", args: []string{"nope.sql"}, code: 1, stderr: []string{"nope.sql"}},
		{name: "w with check", args: []string{"-w", "--check"}, code: 1, stderr: []string{"mutually exclusive"}},
		{name: "w with diff", args: []string{"-w", "--diff"}, code: 1, stderr: []string{"mutually exclusive"}},
		{name: "w with out-dir", args: []string{"-w", "--out-dir", "o"}, code: 1, stderr: []string{"mutually exclusive"}},
		{name: "check with out-dir", args: []string{"--check", "--out-dir", "o"}, code: 1, stderr: []string{"mutually exclusive"}},
		{name: "backup without w", args: []string{"--backup"}, code: 1, stderr: []string{"--backup requires -w"}},
		{name: "out-dir from stdin", stdin: in, args: []string{"--out-dir", "o"}, code: 1, stderr: []string{"--out-dir needs files"}},
		{name: "print-config", args: []string{"--print-config"}, stdout: "*"},
		{name: "version", args: []string{"--version"}, stdout: "*"},
		{name: "list-templates", args: []string{"--list-templates"}, stdout: "*"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := runCLI(t, cliDir(t, c.files), c.stdin, c.args...)
			if got.code != c.code {
				t.Errorf("exit status %d, want %d (stderr: %s)", got.code, c.code, got.stderr)
			}
			if c.stdout != "*" && got.stdout != c.stdout {
				t.Errorf("stdout %q, want %q", got.stdout, c.stdout)
			}
			for _, s := range c.stderr {
				if !strings.Contains(got.stderr, s) {
					t.Errorf("stderr lacks %q: %s", s, got.stderr)
				}
			}
		})
	}
}

func TestCLIWritesFiles(t *testing.T) {
	dir := cliDir(t, map[string]string{"sql/a.sql": "select 1;\n", "sql/sub/b.sql": "select 2;\n"})
	if r := runCLI(t, dir, "", "--out-dir", "out", "sql"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if got := readText(t, filepath.Join(dir, "out", "sub", "b.sql")); got != "SELECT 2;\n" {
		t.Errorf("out-dir: %q", got)
	}
	if r := runCLI(t, dir, "", "-w", "--backup", "sql"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if got := readText(t, filepath.Join(dir, "sql", "a.sql")); got != "SELECT 1;\n" {
		t.Errorf("-w: %q", got)
	}
	if got := readText(t, filepath.Join(dir, "sql", "a.sql.bak")); got != "select 1;\n" {
		t.Errorf("backup: %q", got)
	}
}
