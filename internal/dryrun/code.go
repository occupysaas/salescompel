package dryrun

import (
	"archive/zip"
	"bytes"
	"maps"
	"path"
	"slices"
	"strings"

	"salescompel/internal/mdapi"
)

// codeDirs maps the folders that hold source-code pairs to the metadata type
// used when the -meta.xml file cannot be read.
var codeDirs = map[string]string{
	"classes": "ApexClass", "triggers": "ApexTrigger", "pages": "ApexPage", "components": "ApexComponent",
	"staticresources": "StaticResource", "documents": "Document", "email": "EmailTemplate", "contentassets": "ContentAsset",
}

var bundleDirs = map[string]string{"lwc": "LightningComponentBundle", "aura": "AuraDefinitionBundle"}

// SplitCode takes the source-code components out of a metadata ZIP, because
// mdapi.Split parses every file as XML. rest is a ZIP without them that
// mdapi.ReadZip and mdapi.Split accept; code holds one component per content
// and -meta.xml pair, and one per lwc or aura bundle folder; an email template
// the deploy would refuse carries the deploy's message (codeChecked). A remaining file
// that is not XML becomes a component with an empty Type. package.xml in rest
// is generated: one types entry per root element name, members *. The ZIP is read
// with mdapi.DefaultLimits.
func SplitCode(data []byte) (rest []byte, code []mdapi.Component, err error) {
	a, err := mdapi.ReadZip(data, mdapi.DefaultLimits)
	if err != nil {
		return nil, nil, err
	}
	prefix, err := packagePrefix(data)
	if err != nil {
		return nil, nil, err
	}
	removed := map[string]bool{}
	names := make([]string, 0, len(a.Files))
	for name := range a.Files {
		names = append(names, name)
	}
	slices.Sort(names)
	bundles := map[string][]string{}
	var bundleOrder []string
	for _, name := range names {
		dir, rel, ok := strings.Cut(name, "/")
		if !ok {
			continue
		}
		if kind := bundleDirs[dir]; kind != "" {
			bundle, _, nested := strings.Cut(rel, "/")
			if !nested {
				continue
			}
			key := dir + "/" + bundle
			if bundles[key] == nil {
				bundleOrder = append(bundleOrder, key)
			}
			bundles[key] = append(bundles[key], name)
			removed[name] = true
			continue
		}
	}
	pairs, used := mdapi.ContentPairs(names, a.Files, codeDirs)
	maps.Copy(removed, used)
	folders, taken := emailFolders(names, a.Files, used), map[string]string{}
	for _, p := range pairs {
		c := component(codeDirs[p.Dir], p.FullName, p.Content, a.Files[p.Meta])
		if p.Dir == "email" {
			// The deploy checks a template against its bundle (Plan 79).
			c = refuseEmailTemplate(c, p, a.Files, folders, taken)
		}
		code = append(code, c)
	}
	for _, key := range bundleOrder {
		dir, bundle, _ := strings.Cut(key, "/")
		var meta []byte
		for _, f := range bundles[key] {
			if strings.HasSuffix(f, "-meta.xml") {
				meta = a.Files[f]
				break
			}
		}
		code = append(code, component(bundleDirs[dir], bundle, key, meta))
	}
	// The ZIP is an inventory: the manifest is rebuilt from what the files
	// are, so a narrow package.xml cannot hide a file from the check.
	roots := map[string]bool{}
	files := map[string][]byte{}
	for _, name := range names {
		if removed[name] {
			continue
		}
		if isManifest(name) {
			files[name] = a.Files[name]
			continue
		}
		if !strings.Contains(name, "/") {
			// Split skips folderless files, so report them here.
			code = append(code, mdapi.Component{FullName: name, FileName: name})
			continue
		}
		dir, _, _ := strings.Cut(name, "/")
		dirType, known := mdapi.DirectoryType(dir)
		if known {
			roots[dirType] = true
		}
		n, err := mdapi.ParseTree(name, a.Files[name])
		switch {
		case err == nil:
			roots[n.Name] = true
		case xmlLike(name, a.Files[name]):
			// Keep it for Plan 35 to report. Split only reaches its parse
			// error for an unknown folder when the manifest names a type, so
			// infer one from the suffix.
			ext := strings.TrimPrefix(path.Ext(name), ".")
			if ext == "" && !known {
				// No suffix and no known folder: it cannot be typed.
				code = append(code, mdapi.Component{FullName: name, FileName: name})
				continue
			}
			if ext != "" && !known {
				roots[strings.ToUpper(ext[:1])+ext[1:]] = true
			}
		default:
			code = append(code, mdapi.Component{FullName: name, FileName: name})
			continue
		}
		files[name] = a.Files[name]
	}
	p := mdapi.Package{Version: a.Manifest.Version}
	if p.Version == "" {
		p.Version = "65.0"
	}
	for _, kind := range slices.Sorted(maps.Keys(roots)) {
		p.Types = append(p.Types, mdapi.PackageType{Name: kind, Members: []string{"*"}})
	}
	files["package.xml"] = p.Marshal()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := w.Create(prefix + name)
		if err != nil {
			return nil, nil, err
		}
		if _, err := f.Write(files[name]); err != nil {
			return nil, nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, nil, err
	}
	return out.Bytes(), code, nil
}

// component builds a code component. A meta file that is missing or does not
// parse leaves Node nil and the type from the folder.
func component(fallback, full, file string, meta []byte) mdapi.Component {
	c := mdapi.Component{Type: fallback, FullName: full, FileName: file}
	if meta != nil {
		if n, err := mdapi.ParseTree(file, meta); err == nil {
			c.Node = n
			c.Type = n.Name
		}
	}
	return c
}

// packagePrefix returns the folder in front of package.xml, with its slash.
func packagePrefix(data []byte) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	for _, f := range z.File {
		if path.Base(f.Name) == "package.xml" {
			return strings.TrimSuffix(f.Name, "package.xml"), nil
		}
	}
	return "", nil
}

func isManifest(name string) bool {
	return name == "package.xml" || strings.HasPrefix(name, "destructiveChanges") && strings.HasSuffix(name, ".xml")
}

// xmlLike reports whether a file that failed to parse was meant to be XML.
func xmlLike(name string, data []byte) bool {
	if strings.HasSuffix(name, ".xml") {
		return true
	}
	dir, _, _ := strings.Cut(name, "/")
	if _, ok := mdapi.DirectoryType(dir); ok {
		return true
	}
	b := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	b = bytes.TrimLeft(b, " \t\r\n")
	return len(b) > 0 && b[0] == '<'
}
