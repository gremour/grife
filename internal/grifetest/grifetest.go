// Package grifetest provides shared testing helpers for loading grife sources
// from disk, mirroring how grifec assembles a game from file and directory
// arguments. It exists so several packages' loadGame-style helpers don't each
// reimplement the directory expansion used by the compiler.
package grifetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gremour/grife/parser"
)

// AddFiles feeds every grife source named by srcs into p. A plain file path is
// added as-is; a directory path contributes every `.grife` file directly inside
// it (non-recursive), in the directory's sorted order — mirroring grifec's
// collectSources. Each file is registered under its base name, as grifec does.
func AddFiles(t *testing.T, p *parser.Parser, srcs ...string) {
	t.Helper()
	for _, src := range srcs {
		files, err := expand(src)
		if err != nil {
			t.Fatalf("expand %s: %v", src, err)
		}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatalf("read %s: %v", f, err)
			}
			if err := p.AddFile(filepath.Base(f), data); err != nil {
				t.Fatalf("parse %s: %v", f, err)
			}
		}
	}
}

// expand resolves a single source path into the list of `.grife` files to load:
// the path itself if it is a file, or the `.grife` files directly inside it if
// it is a directory.
func expand(src string) ([]string, error) {
	info, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{src}, nil
	}
	entries, err := os.ReadDir(src) // entries are sorted by filename
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".grife") {
			files = append(files, filepath.Join(src, e.Name()))
		}
	}
	return files, nil
}
