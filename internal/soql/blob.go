package soql

import (
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
)

// resolveFilterPath is resolvePath for every clause but the select list: a
// blob field (Body, VersionData) has no value to compare, sort or group on,
// and Salesforce refuses them too. In the select list it reads as the URL
// that serves it.
func (b *binder) resolveFilterPath(obj metadata.Object, parts []string) ([]PathStep, metadata.Field, error) {
	path, f, err := b.resolvePath(obj, parts)
	if err == nil && f.Type == "base64" {
		err = contract.FieldProblem("INVALID_FIELD", "field '"+f.Name+"' can not be filtered, sorted or grouped in a query call", f.Name)
	}
	return path, f, err
}
