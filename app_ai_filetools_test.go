package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadLocalFileText(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app.log")
	if err := os.WriteFile(p, []byte("hello\nworld"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := (&App{}).ReadLocalFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "hello\nworld" || got.Truncated || got.Size != 11 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if got.Path != p {
		t.Fatalf("path = %q, want %q", got.Path, p)
	}
}

func TestReadLocalFileEmptyFileIsOk(t *testing.T) {
	p := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := (&App{}).ReadLocalFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "" || got.Size != 0 {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestReadLocalFileTruncatesOversizedFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.log")
	data := strings.Repeat("a", agentFileReadCap+100)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := (&App{}).ReadLocalFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated {
		t.Fatal("expected truncated = true")
	}
	if got.Size != int64(len(data)) {
		t.Fatalf("size = %d, want %d", got.Size, len(data))
	}
	if len(got.Content) != agentFileReadCap {
		t.Fatalf("content length = %d, want %d", len(got.Content), agentFileReadCap)
	}
}

func TestReadLocalFileRejectsBinary(t *testing.T) {
	p := filepath.Join(t.TempDir(), "blob.bin")
	if err := os.WriteFile(p, []byte("text\x00with nul"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (&App{}).ReadLocalFile(p); err == nil || !strings.Contains(err.Error(), "binary") {
		t.Fatalf("want binary error, got %v", err)
	}
}

func TestReadLocalFileRejectsRelativePath(t *testing.T) {
	if _, err := (&App{}).ReadLocalFile("foo.txt"); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("want relative-path error, got %v", err)
	}
}

func TestReadLocalFileRejectsDirectory(t *testing.T) {
	if _, err := (&App{}).ReadLocalFile(t.TempDir()); err == nil || !strings.Contains(err.Error(), "list_dir") {
		t.Fatalf("want directory error, got %v", err)
	}
}

func TestResolveAgentPathExpandsTilde(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	got, err := resolveAgentPath("~")
	if err != nil || got != home {
		t.Fatalf("~ = %q, %v; want %q", got, err, home)
	}
	want := filepath.Join(home, "sub", "file.txt")
	if got, err = resolveAgentPath("~/sub/file.txt"); err != nil || got != want {
		t.Fatalf("~/sub/file.txt = %q, %v; want %q", got, err, want)
	}
}

func TestListLocalDirDirsFirst(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "zz_dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]int{"b.txt": 2048, "a.log": 12, "A.TXT": 1}
	for name, size := range files {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := (&App{}).ListLocalDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != dir || got.Truncated {
		t.Fatalf("unexpected listing meta: %+v", got)
	}
	var names []string
	for _, e := range got.Entries {
		names = append(names, e.Name)
	}
	want := []string{"zz_dir", "a.log", "A.TXT", "b.txt"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("entries = %v, want %v", names, want)
	}
	byName := map[string]AgentDirEntry{}
	for _, e := range got.Entries {
		byName[e.Name] = e
	}
	if !byName["zz_dir"].IsDir || byName["zz_dir"].Size != 0 {
		t.Fatalf("dir entry wrong: %+v", byName["zz_dir"])
	}
	if byName["b.txt"].IsDir || byName["b.txt"].Size != 2048 {
		t.Fatalf("file entry wrong: %+v", byName["b.txt"])
	}
}

func TestListLocalDirRejectsRelativePath(t *testing.T) {
	if _, err := (&App{}).ListLocalDir("some/dir"); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("want relative-path error, got %v", err)
	}
}
