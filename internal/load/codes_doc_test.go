package load

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var kebab = regexp.MustCompile(`^[a-z]+(-[a-z]+)+$`)

// codeConsts returns the kebab-case values of string constants named
// code* (codes) and reason* (reasons) in the package's non-test files.
func codeConsts(t *testing.T) (codes, reasons map[string]bool) {
	t.Helper()
	codes, reasons = map[string]bool{}, map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, sp := range gd.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, _ := strconv.Unquote(lit.Value)
					if !kebab.MatchString(v) {
						continue
					}
					switch {
					case strings.HasPrefix(n.Name, "code"):
						codes[v] = true
					case strings.HasPrefix(n.Name, "reason"):
						reasons[v] = true
					}
				}
			}
		}
	}
	return codes, reasons
}

// TestEveryLoadCodeHasDocHeading keeps docs/migration/dry-run-codes.md in
// step with the codes and reasons the load report can show. Codes need a
// heading; reasons need a mention. cycle-unbreakable is a command error
// (ErrCycleUnbreakable), not a report item, and has its own heading.
func TestEveryLoadCodeHasDocHeading(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "migration", "dry-run-codes.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	codes, reasons := codeConsts(t)
	for code := range codeMessages {
		if code == strings.ToLower(code) {
			codes[code] = true
		}
	}
	codes["cycle-unbreakable"] = true
	for _, r := range []string{"prefix-mixed", "object-has-records", "prefix-taken", "prefix-invalid", "object-not-custom"} {
		reasons[r] = true
	}
	if len(codes) < 14 {
		t.Fatalf("found only %d codes; the scan is broken", len(codes))
	}
	for code := range codes {
		if !regexp.MustCompile(`(?m)^## ` + regexp.QuoteMeta(code) + `\s*$`).MatchString(doc) {
			t.Errorf("%s has no heading in dry-run-codes.md", code)
		}
	}
	for r := range reasons {
		if !strings.Contains(doc, "`"+r+"`") {
			t.Errorf("reason %s is not mentioned in dry-run-codes.md", r)
		}
	}
}
