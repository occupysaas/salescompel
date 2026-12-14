package formula

import "salescompel/internal/metadata"

func isWriteFunction(name string) bool {
	return name == "ISNEW" || name == "PRIORVALUE" || name == "ISCHANGED"
}

func (f *frame) writeCall(x *Call, t *typedNode, depth int, pick bool) {
	count := 1
	if x.Name == "ISNEW" {
		count = 0
	}
	if len(x.Args) != count {
		f.fail(x.Pos(), CodeWrongArgCount, "%s", countError(x.Name, count, len(x.Args)))
		return
	}
	t.typ = TBool
	if count == 0 {
		return
	}
	ref, ok := x.Args[0].(*Ref)
	if !ok || len(ref.Parts) != 1 {
		f.fail(x.Args[0].Pos(), CodeWrongArgType, "Incorrect parameter type for function '%s()'. Expected a direct field reference", x.Name)
		return
	}
	child := f.visit(ref, depth+1, x.Name == "ISCHANGED" || pick)
	if child == nil {
		return
	}
	if child.definition != nil || child.ref.Field.Column == "" {
		f.fail(ref.Pos(), CodeWrongArgType, "Incorrect parameter type for function '%s()'. Expected a stored field reference", x.Name)
		return
	}
	t.children = []*typedNode{child}
	if x.Name == "PRIORVALUE" {
		t.typ = child.typ
	}
	field := child.ref.Field
	for _, prior := range f.out.Prior {
		if prior.Name == field.Name {
			return
		}
	}
	f.out.Prior = append(f.out.Prior, field)
}

type writeResolver interface {
	PriorColumn([]metadata.Field, metadata.Field) (string, error)
	IsNewColumn() string
}

func (r sizeResolver) PriorColumn(path []metadata.Field, f metadata.Field) (string, error) {
	return r.Column(path, f)
}
func (sizeResolver) IsNewColumn() string { return `"r".` + writeNewColumn }
