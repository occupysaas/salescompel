package gate

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// bypasses lists what in one Go file could send mail around the gate: every
// selector named Send, called or not, and an import of net/smtp. dir is the
// file's folder below the repository root.
func bypasses(fset *token.FileSet, file *ast.File, dir string) []string {
	var out []string
	if dir != "internal/mail/gate" {
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Send" {
				out = append(out, fmt.Sprintf("%s: selector Send", fset.Position(sel.Sel.Pos())))
			}
			return true
		})
	}
	if dir != "internal/mail" {
		for _, i := range file.Imports {
			if i.Path.Value == `"net/smtp"` {
				out = append(out, fmt.Sprintf("%s: import of net/smtp", fset.Position(i.Pos())))
			}
		}
	}
	return out
}

func TestOnlyGateSends(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	files := 0
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			files++
			for _, b := range bypasses(fset, file, filepath.ToSlash(filepath.Dir(rel))) {
				t.Errorf("%s: send through internal/mail/gate instead", b)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 100 {
		t.Fatalf("read only %d files", files)
	}
}

// The check sees calls, method values and method expressions, and leaves
// declarations alone.
func TestOnlyGateSendsSeesBypasses(t *testing.T) {
	for _, tc := range []struct {
		name, body, dir string
		want            int
	}{
		{"call", "func f() { x.Send(ctx, m) }", "internal/platform", 1},
		{"method value", "func f() { f := x.Send; f(ctx, m) }", "internal/platform", 1},
		{"method expression", "var f = mail.Sender.Send", "internal/mail/outbox", 1},
		{"in the mail package", "func f() { x.Send(ctx, m) }", "internal/mail", 1},
		{"declaration", "func (T) Send() {}\ntype I interface{ Send() }", "internal/platform", 0},
		{"in the gate", "func f() { x.Send(ctx, m) }", "internal/mail/gate", 0},
		{"smtp", `import "net/smtp"`, "internal/platform", 1},
		{"smtp in the gate", `import s "net/smtp"`, "internal/mail/gate", 1},
		{"smtp in the mail package", `import "net/smtp"`, "internal/mail", 0},
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "x.go", "package p\n"+tc.body, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if got := bypasses(fset, file, tc.dir); len(got) != tc.want || slices.Contains(got, "") {
			t.Errorf("%s: %q, want %d", tc.name, got, tc.want)
		}
	}
}
