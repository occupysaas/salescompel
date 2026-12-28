package extsvc

import (
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"salescompel/internal/openapi"
)

// regName is the registration of most test documents, and prefix the start
// of the names of its Apex-defined types.
const (
	regName = "Reg"
	prefix  = "ExternalService__" + regName + "_"
)

// The data types the tests compare with: integer is a Number of scale 0,
// number a Number of any scale.
var (
	tString   = DataType{Kind: KindString}
	tDate     = DataType{Kind: KindDate}
	tDateTime = DataType{Kind: KindDateTime}
	tInteger  = DataType{Kind: KindNumber, Scale: 0}
	tNumber   = DataType{Kind: KindNumber, Scale: ScaleAny}
	tBoolean  = DataType{Kind: KindBoolean}
)

// tObject is the Apex-defined type name.
func tObject(name string) DataType { return DataType{Kind: KindObject, Object: name} }

// tList is a list of elem; a list of lists is marked NestedArray.
func tList(elem DataType) DataType {
	return DataType{List: true, Elem: &elem, NestedArray: elem.List}
}

// ptr returns a pointer to a copy of d.
func ptr(d DataType) *DataType { return &d }

// rat is the number n/d as a default.
func rat(n, d int64) *big.Rat { return big.NewRat(n, d) }

// reg is the registration regName with no active operation.
func reg() Registration { return Registration{Name: regName} }

// head is the start of a 3.0 test document.
const head = "openapi: 3.0.3\ninfo: {title: t, version: \"1\"}\n"

// okText is a responses map with one 200 response of a text/plain string.
const okText = `{"200": {description: ok, content: {text/plain: {schema: {type: string}}}}}`

// convertResult converts src with the service binding and fails the test on
// an error.
func convertResult(t *testing.T, src string, binding map[string]string) *openapi.Result {
	t.Helper()
	res, err := openapi.Convert([]byte(src), openapi.Options{ServiceBinding: binding})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	return res
}

// buildBlocked converts src and builds its model as r, with the source
// version Convert read unless r names one, failing the test on a conversion
// blocker or an error of Build, and returns Build's blockers.
func buildBlocked(t *testing.T, r Registration, src string) (*Model, []openapi.Blocker) {
	t.Helper()
	res := convertResult(t, src, r.ServiceBinding)
	if len(res.Blockers) > 0 {
		t.Fatalf("Convert: blockers %+v", res.Blockers)
	}
	if r.SourceVersion == "" {
		r.SourceVersion = res.SourceVersion
	}
	m, blockers, err := Build(r, res.Document)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if m == nil {
		t.Fatal("Build: no model and no error")
	}
	for _, b := range blockers {
		if !b.Document {
			t.Errorf("Build: blocker %+v is not marked as a place of the document", b)
		}
	}
	return m, blockers
}

// buildDoc is buildBlocked for a document that Build must not block.
func buildDoc(t *testing.T, r Registration, src string) *Model {
	t.Helper()
	m, blockers := buildBlocked(t, r, src)
	if len(blockers) > 0 {
		t.Fatalf("Build: blockers %+v", blockers)
	}
	return m
}

// readFixture reads a file of compat/fixtures/openapi.
func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "compat", "fixtures", "openapi", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	return string(b)
}

// op returns the operation of m with the flow name name.
func op(t *testing.T, m *Model, name string) Operation {
	t.Helper()
	for _, o := range m.Operations {
		if o.Name == name {
			return o
		}
	}
	t.Fatalf("no operation %q in %q", name, opNames(m))
	return Operation{}
}

// opNames returns the names of the operations of m in their order.
func opNames(m *Model) []string {
	var out []string
	for _, o := range m.Operations {
		out = append(out, o.Name)
	}
	return out
}

// input returns the input of o with the wire name name, placed in in.
func input(t *testing.T, o Operation, name, in string) Param {
	t.Helper()
	for _, p := range o.Inputs {
		if p.Name == name && p.In == in {
			return p
		}
	}
	t.Fatalf("%s: no input %q in %s", o.Name, name, in)
	return Param{}
}

// output returns the output of o named name.
func output(t *testing.T, o Operation, name string) Output {
	t.Helper()
	for _, out := range o.Outputs {
		if out.Name == name {
			return out
		}
	}
	t.Fatalf("%s: no output %q", o.Name, name)
	return Output{}
}

// typ returns the type name of m.
func typ(t *testing.T, m *Model, name string) *Type {
	t.Helper()
	ty := m.Types[name]
	if ty == nil {
		t.Fatalf("no type %q in %q", name, typeNames(m))
	}
	if ty.Name != name {
		t.Errorf("type %q has the name %q", name, ty.Name)
	}
	return ty
}

// typeNames returns the type names of m, sorted.
func typeNames(m *Model) []string {
	out := make([]string, 0, len(m.Types))
	for name := range m.Types {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// field returns the field of ty with the wire name name.
func field(t *testing.T, ty *Type, name string) Field {
	t.Helper()
	for _, f := range ty.Fields {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("%s: no field %q", ty.Name, name)
	return Field{}
}

// sameType checks a data type.
func sameType(t *testing.T, label string, got, want DataType) {
	t.Helper()
	if g, w := renderType(got), renderType(want); g != w {
		t.Errorf("%s: type %s, want %s", label, g, w)
	}
}

// sameDefault checks a default value.
func sameDefault(t *testing.T, label string, got, want any) {
	t.Helper()
	if g, w := renderDefault(got), renderDefault(want); g != w {
		t.Errorf("%s: default %s, want %s", label, g, w)
	}
}

// renderType writes every part of d that is set.
func renderType(d DataType) string {
	var b strings.Builder
	b.WriteString("{" + string(d.Kind))
	if d.Scale != 0 {
		fmt.Fprintf(&b, " scale=%d", d.Scale)
	}
	if d.Object != "" {
		b.WriteString(" object=" + d.Object)
	}
	if d.List {
		b.WriteString(" list")
	}
	if d.NestedArray {
		b.WriteString(" nested")
	}
	if d.Elem != nil {
		b.WriteString(" of " + renderType(*d.Elem))
	}
	b.WriteString("}")
	return b.String()
}

// renderDefault writes a default with its Go type, a number as a fraction.
func renderDefault(v any) string {
	switch x := v.(type) {
	case nil:
		return "none"
	case string:
		return fmt.Sprintf("string %q", x)
	case bool:
		return fmt.Sprintf("bool %t", x)
	case *big.Rat:
		if x == nil {
			return "nil *big.Rat"
		}
		return "number " + x.RatString()
	default:
		return fmt.Sprintf("unexpected %T %v", v, v)
	}
}

// render writes a model, without its warnings, so two models compare as text:
// operations and their parts in their order, types sorted by name.
func render(m *Model) string {
	var b strings.Builder
	fmt.Fprintf(&b, "server %q properties %d\n", m.Server, m.Properties)
	for _, o := range m.Operations {
		fmt.Fprintf(&b, "operation %s %s %s active=%t\n", o.Name, o.Method, o.Path, o.Active)
		for _, p := range o.Inputs {
			fmt.Fprintf(&b, "  input %q flow %q in %s %s required=%t default %s\n",
				p.Name, p.FlowName, p.In, renderType(p.Type), p.Required, renderDefault(p.Default))
		}
		for _, out := range o.Outputs {
			fmt.Fprintf(&b, "  output %q %s\n", out.Name, renderType(out.Type))
		}
		fmt.Fprintf(&b, "  media %q -> %q, source %q -> %q\n",
			o.RequestMedia, o.ResponseMedia, o.RequestMediaSource, o.ResponseMediaSource)
	}
	for _, name := range typeNames(m) {
		ty := m.Types[name]
		mp := "none"
		if ty.Map != nil {
			mp = renderType(*ty.Map)
		}
		fmt.Fprintf(&b, "type %s name %s nested=%t map %s\n", name, ty.Name, ty.NestedArray, mp)
		for _, f := range ty.Fields {
			fmt.Fprintf(&b, "  field %q flow %q %s required=%t default %s\n",
				f.Name, f.FlowName, renderType(f.Type), f.Required, renderDefault(f.Default))
		}
	}
	return b.String()
}

// warnings returns, sorted, the pointers of the warnings of m with code,
// and fails the test for one not marked as a place of the document.
func warnings(t *testing.T, m *Model, code string) []string {
	t.Helper()
	var out []string
	for _, w := range m.Warnings {
		if w.Code != code {
			continue
		}
		if !w.Document || w.Text == "" {
			t.Errorf("warning %+v: want Document and a text", w)
		}
		out = append(out, w.Pointer)
	}
	sort.Strings(out)
	return out
}
