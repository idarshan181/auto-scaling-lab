// Package upstream renders and writes nginx's upstream.conf.
package upstream

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AppPort is the port every app container listens on.
const AppPort = 5000

func Render(names []string) string {
	var b strings.Builder
	b.WriteString("upstream backend {\n")
	for _, n := range names {
		fmt.Fprintf(&b, "    server %s:%d;\n", n, AppPort)
	}
	b.WriteString("}\n")
	return b.String()
}

// Write replaces path via temp file and rename, so nginx never reads a half-written file.
func Write(path string, names []string) error { return WriteBytes(path, []byte(Render(names))) }

// WriteBytes is Write for already-rendered content (used to restore a previous file).
func WriteBytes(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".upstream-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after a successful rename
	_, werr := f.Write(b)
	// CreateTemp makes 0600; nginx runs as another user.
	if cerr := f.Chmod(0o644); werr == nil {
		werr = cerr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	return os.Rename(f.Name(), path)
}
