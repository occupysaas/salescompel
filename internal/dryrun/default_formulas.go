package dryrun

import "salescompel/internal/metadeploy"

// storedDefault reports a field the deploy check applies whose default-value
// formula it keeps stored, not applied: the engine refused the formula for a
// feature a later plan adds (Plan 64). Records loaded or created later would
// not get the default, so the field is a blocker, as a formula field that is
// not calculated is (D61-12). The item carries the check's reason. A
// default the engine accepts adds nothing; one with a formula error already
// failed the component (metadata-invalid).
func (v *MetadataView) storedDefault(c metadeploy.Checked) bool {
	text := metadeploy.DefaultStored(c)
	if text == "" {
		return false
	}
	cp := c.Component
	v.add(Item{Area: "metadata", Type: cp.Type, Name: cp.FullName, Path: cp.FileName, Classification: StoredNotEnforced, Severity: Blocker, Code: "formula-not-live", Message: text})
	return true
}
