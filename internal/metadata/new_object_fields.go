package metadata

import "salescompel/internal/fieldtype"

// initialFields are the fields every new custom object starts with.
func initialFields(name Field) []Field {
	return []Field{Complete(Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}), name, OwnerField()}
}

// NewObjectFields gives the fields CreateObjectTx will create for in, so a
// caller can validate against an object before it exists (a Metadata API
// deploy that creates an object and its layout together).
func NewObjectFields(in ObjectInput) ([]Field, error) {
	name, _, err := prepareObjectName(in)
	if err != nil {
		return nil, err
	}
	return initialFields(name), nil
}
