package upstream

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRender(t *testing.T) {
	want := "upstream backend {\n    server app-1:5000;\n    server app-2:5000;\n}\n"
	if got := Render([]string{"app-1", "app-2"}); got != want {
		t.Fatalf("%q", got)
	}
}

func TestWriteReplacesFileAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upstream.conf")
	for _, names := range [][]string{{"app-1"}, {"app-1", "app-2"}} {
		if err := Write(path, names); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	if string(b) != Render([]string{"app-1", "app-2"}) {
		t.Fatalf("%q", b)
	}
	if e, _ := os.ReadDir(dir); len(e) != 1 {
		t.Fatalf("temp file left behind: %v", e)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", fi.Mode())
	}
}
