package main

import (
	"bytes"
	"flag"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/greatliontech/jira-go/cmd/jiragen/build"
	"github.com/greatliontech/jira-go/cmd/jiragen/emit"
	"github.com/greatliontech/jira-go/cmd/jiragen/loader"
	"github.com/greatliontech/jira-go/cmd/jiragen/lower"
)

var update = flag.Bool("update", false, "rewrite the golden API snapshot")

const goldenPath = "golden/jira-api.txt"

// TestAPIGolden generates the full jira package from the vendored spec and
// snapshots its exported API surface (type names, exported func/method
// signatures, exported consts). An unintended change to the public surface
// fails the test; run with -update after an intentional change.
func TestAPIGolden(t *testing.T) {
	doc, err := loader.Load("../../specs/jira-platform.json")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := build.FromOpenAPI(doc, build.Config{Package: "jira", ErrPrefix: "jira"})
	if err != nil {
		t.Fatal(err)
	}
	lower.RunAll(spec)
	dir := t.TempDir()
	if err := emit.Spec(spec, dir); err != nil {
		t.Fatal(err)
	}
	got := extractAPI(t, dir)

	if *update {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("generated API surface differs from %s. Run: go test ./cmd/jiragen -run TestAPIGolden -update", goldenPath)
		// Show the first differing line for a quick diagnosis.
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(gl) && i < len(wl); i++ {
			if gl[i] != wl[i] {
				t.Errorf("first diff at line %d:\n  got:  %s\n  want: %s", i+1, gl[i], wl[i])
				break
			}
		}
	}
}

func extractAPI(t *testing.T, dir string) string {
	t.Helper()
	fset := token.NewFileSet()
	files, _ := filepath.Glob(filepath.Join(dir, "gen_*.go"))
	var lines []string
	for _, f := range files {
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		for _, d := range af.Decls {
			switch decl := d.(type) {
			case *ast.FuncDecl:
				if !decl.Name.IsExported() {
					continue
				}
				lines = append(lines, funcSig(fset, decl))
			case *ast.GenDecl:
				for _, s := range decl.Specs {
					switch sp := s.(type) {
					case *ast.TypeSpec:
						if sp.Name.IsExported() {
							lines = append(lines, "type "+sp.Name.Name)
						}
					case *ast.ValueSpec:
						for _, n := range sp.Names {
							if n.IsExported() {
								lines = append(lines, decl.Tok.String()+" "+n.Name)
							}
						}
					}
				}
			}
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

// funcSig renders an exported func/method signature without its body.
func funcSig(fset *token.FileSet, fd *ast.FuncDecl) string {
	var b bytes.Buffer
	_ = printer.Fprint(&b, fset, fd.Type) // "func(params) returns"
	sig := b.String()
	recv := ""
	if fd.Recv != nil && len(fd.Recv.List) > 0 {
		var rb bytes.Buffer
		_ = printer.Fprint(&rb, fset, fd.Recv.List[0].Type)
		recv = "(" + rb.String() + ") "
	}
	return "func " + recv + fd.Name.Name + strings.TrimPrefix(sig, "func")
}
