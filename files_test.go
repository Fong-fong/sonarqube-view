package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileAtomicReplaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.md")
	os.WriteFile(path, []byte("old"), 0o644)

	if err := writeFileAtomic(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Fatalf("got %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

// A failed write must not leave a half-written temp file next to the target.
func TestWriteFileAtomicFailureCleansUp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "report") // a directory: renaming a file onto it fails
	os.Mkdir(target, 0o755)

	if err := writeFileAtomic(target, []byte("new")); err == nil {
		t.Fatal("want an error when the target is a directory")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

// If the new report cannot replace the old one, the old one must be intact.
// Windows refuses to rename over a file another process holds open, which is
// the realistic way this fails (an editor or viewer has the report open).
func TestWriteFileAtomicFailureKeepsOld(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Unix lets a rename replace an open file")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.md")
	os.WriteFile(path, []byte("old"), 0o644)
	held, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	if err := writeFileAtomic(path, []byte("new")); err == nil {
		t.Fatal("want an error while the file is held open")
	}
	if b, _ := os.ReadFile(path); string(b) != "old" {
		t.Fatalf("old file damaged: %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}

// Writing through a symlink updates the file it points to and keeps the link.
func TestWriteFileAtomicThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real.md"), filepath.Join(dir, "link.md")
	os.WriteFile(real, []byte("old"), 0o644)
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	if err := writeFileAtomic(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced by a regular file")
	}
	if b, _ := os.ReadFile(real); string(b) != "new" {
		t.Errorf("target not updated: %q", b)
	}
}

func TestWriteFileAtomicKeepsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permission bits")
	}
	path := filepath.Join(t.TempDir(), "out.md")
	os.WriteFile(path, []byte("old"), 0o600)
	if err := writeFileAtomic(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}
