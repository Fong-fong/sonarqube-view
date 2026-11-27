package main

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The functional core must stay free of I/O: HTTP, files and env belong to the
// shell (internal/sonar, main, the TUI's commands).
func TestCoreIsPure(t *testing.T) {
	forbidden := map[string]bool{"os": true, "os/exec": true, "io/fs": true, "net": true, "net/http": true}
	for _, dir := range []string{"internal/core", "internal/report"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		checked := 0
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			ast, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			checked++
			for _, imp := range ast.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if forbidden[p] {
					t.Errorf("%s imports %q; move that I/O to the shell", f, p)
				}
			}
		}
		if checked == 0 {
			t.Errorf("%s has no Go files to check", dir)
		}
	}
}
