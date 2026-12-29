package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestWriteFileAtomicKeepsModeAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.sql")
	if err := os.WriteFile(p, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p, []byte("new"), 0o640); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "new" {
		t.Fatalf("got %q", got)
	}
	// (Windows knows no permission bits beyond read-only)
	if st, _ := os.Stat(p); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", st.Mode())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("temporary file left behind: %v", entries)
	}
}

func TestWriteFileAtomicFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.sql")
	link := filepath.Join(dir, "link.sql")
	_ = os.WriteFile(target, []byte("old"), 0o644)
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks")
	}
	if err := writeFileAtomic(link, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	if got, _ := os.ReadFile(target); string(got) != "new" {
		t.Errorf("target = %q", got)
	}
}

func TestMatchSegmentsManyStarsIsFast(t *testing.T) {
	pat := strings.Split(strings.Repeat("**/", 30)+"x.sql", "/")
	name := strings.Split(strings.Repeat("d/", 40)+"y.sql", "/")
	done := make(chan bool, 1)
	go func() { done <- matchSegments(pat, name) }()
	select {
	case ok := <-done:
		if ok {
			t.Error("must not match")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("exponential backtracking on repeated **")
	}
}

func TestWriteBackupKeepsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	bak := filepath.Join(dir, "a.sql.bak")
	for _, text := range []string{"first", "second", "third"} {
		if err := writeBackup(bak, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{bak: "first", bak + ".1": "second", bak + ".2": "third"} {
		if got, _ := os.ReadFile(name); string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestWriteBackupDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	bak := filepath.Join(dir, "a.sql.bak")
	_ = os.WriteFile(victim, []byte("keep"), 0o644)
	if err := os.Symlink(victim, bak); err != nil {
		t.Skip("no symlinks")
	}
	if err := writeBackup(bak, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "keep" {
		t.Errorf("the file behind the symlink was overwritten: %q", got)
	}
	if got, _ := os.ReadFile(bak + ".1"); string(got) != "new" {
		t.Errorf("backup = %q", got)
	}
}
