package metadeploy

import (
	"archive/zip"
	"bytes"
	"maps"
	"slices"

	"salescompel/internal/mdapi"
	"salescompel/internal/validation"
)

// RuleChangeZip builds the deploy package for one Setup change to validation
// rules: save (when not nil) is written whole, and remove (when not "") is the
// full name of a rule a post-destructive manifest deletes. The Validation
// Rules Setup page sends its writes through the metadata worker this way,
// because the runtime login can't take the owner role.
func RuleChangeZip(save *validation.Rule, remove string) ([]byte, error) {
	files := map[string][]byte{}
	manifest := mdapi.Package{Version: "65.0"}
	if save != nil {
		manifest.Types = []mdapi.PackageType{{Name: "ValidationRule", Members: []string{save.FullName()}}}
		object := &mdapi.Node{Name: "CustomObject", Children: []*mdapi.Node{ruleNode(*save)}}
		files["objects/"+save.Object+".object"] = object.Marshal()
	}
	files["package.xml"] = manifest.Marshal()
	if remove != "" {
		post := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "ValidationRule", Members: []string{remove}}}}
		files["destructiveChangesPost.xml"] = post.Marshal()
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
