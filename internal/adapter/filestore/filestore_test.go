package filestore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "sub", "state.json")}

	var empty map[string]int
	if err := f.Load(&empty); err != nil || empty != nil {
		t.Fatalf("missing file: %v %v", empty, err)
	}

	if err := f.Save(map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	var got map[string]int
	if err := f.Load(&got); err != nil || got["a"] != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	info, err := os.Stat(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(f.Path))
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}

func TestLoadBroken(t *testing.T) {
	f := File{Path: filepath.Join(t.TempDir(), "state.json")}
	if err := os.WriteFile(f.Path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var v map[string]int
	if err := f.Load(&v); err == nil {
		t.Fatal("expected an error")
	}
}
