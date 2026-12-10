package reconcile

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestEveryCodeDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../docs/migration/reconcile.md")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("Task 10 creates docs/migration/reconcile.md")
	}
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "codes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	headings := map[string]bool{}
	for _, line := range strings.Split(string(doc), "\n") {
		headings[line] = true
	}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for _, value := range spec.Values {
			lit, ok := value.(*ast.BasicLit)
			if ok && lit.Kind == token.STRING {
				code, err := strconv.Unquote(lit.Value)
				if err != nil || !headings["### "+code] {
					t.Errorf("missing heading for %s", code)
				}
			}
		}
		return true
	})
}
