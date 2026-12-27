package metadeploy

import (
	"archive/zip"
	"bytes"
	"maps"
	"slices"

	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
)

// ExternalServiceChangeZip builds the deploy package for one Setup change to
// the External Service registration name: save (when not nil) is its
// ExternalServiceRegistration file, written whole; with remove set, a
// destructiveChanges.xml manifest deletes it. The External Services Setup
// page sends its writes through the metadata worker this way, because the
// runtime login can't write the catalog revision (D105-16).
func ExternalServiceChangeZip(save *mdapi.Node, name string, remove bool) ([]byte, error) {
	files := map[string][]byte{}
	manifest := mdapi.Package{Version: "65.0"}
	if save != nil {
		manifest.Types = []mdapi.PackageType{{Name: extsvc.MetadataType, Members: []string{name}}}
		files["externalServiceRegistrations/"+name+".externalServiceRegistration"] = save.Marshal()
	}
	files["package.xml"] = manifest.Marshal()
	if remove {
		gone := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: extsvc.MetadataType, Members: []string{name}}}}
		files["destructiveChanges.xml"] = gone.Marshal()
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, file := range slices.Sorted(maps.Keys(files)) {
		f, err := w.Create(file)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(files[file]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
