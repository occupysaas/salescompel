package dryrun

import (
	"archive/zip"
	"bytes"
	"slices"
	"testing"

	"salescompel/internal/mdapi"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const pkgXML = `<?xml version="1.0" encoding="UTF-8"?><Package xmlns="http://soap.sforce.com/2006/04/metadata"><version>65.0</version></Package>`

func split(t *testing.T, files map[string]string) (map[string]bool, []mdapi.Component) {
	t.Helper()
	rest, code, err := SplitCode(zipOf(t, files))
	if err != nil {
		t.Fatal(err)
	}
	a, err := mdapi.ReadZip(rest, mdapi.DefaultLimits)
	if err != nil {
		t.Fatalf("rest does not read: %v", err)
	}
	left := map[string]bool{}
	for name := range a.Files {
		left[name] = true
	}
	if _, msgs := mdapi.Split(a); len(msgs) > 0 {
		t.Fatalf("rest does not split: %+v", msgs)
	}
	return left, code
}

func find(t *testing.T, code []mdapi.Component, kind, name string) mdapi.Component {
	t.Helper()
	for _, c := range code {
		if c.Type == kind && c.FullName == name {
			return c
		}
	}
	t.Fatalf("no %s %s in %+v", kind, name, code)
	return mdapi.Component{}
}

func TestSplitCodePairs(t *testing.T) {
	left, code := split(t, map[string]string{
		"package.xml":                            pkgXML,
		"classes/Hello.cls":                      "public class Hello {}",
		"classes/Hello.cls-meta.xml":             "<ApexClass><apiVersion>65.0</apiVersion><status>Active</status></ApexClass>",
		"triggers/Trig.trigger":                  "trigger Trig on Account (before insert) {}",
		"triggers/Trig.trigger-meta.xml":         "<ApexTrigger><apiVersion>65.0</apiVersion><status>Active</status></ApexTrigger>",
		"staticresources/Logo.resource":          "\x89PNG not xml",
		"staticresources/Logo.resource-meta.xml": "<StaticResource><contentType>image/png</contentType></StaticResource>",
		"documents/Docs/Guide.pdf":               "%PDF",
		"documents/Docs/Guide.pdf-meta.xml":      "<Document><name>Guide</name></Document>",
		"email/Docs/Welcome.email":               "hello",
		"email/Docs/Welcome.email-meta.xml":      "<EmailTemplate><name>Welcome</name></EmailTemplate>",
		"objects/Account.object":                 "<CustomObject><label>Account</label></CustomObject>",
	})
	if !slices.Equal(sortedKeys(left), []string{"objects/Account.object", "package.xml"}) {
		t.Fatalf("rest = %v", sortedKeys(left))
	}
	cls := find(t, code, "ApexClass", "Hello")
	if cls.FileName != "classes/Hello.cls" || cls.Node == nil || cls.Node.Value("status") != "Active" {
		t.Fatalf("class = %+v", cls)
	}
	trg := find(t, code, "ApexTrigger", "Trig")
	if trg.Node.Value("status") != "Active" {
		t.Fatalf("trigger = %+v", trg)
	}
	find(t, code, "StaticResource", "Logo")
	doc := find(t, code, "Document", "Docs/Guide")
	if doc.FileName != "documents/Docs/Guide.pdf" {
		t.Fatalf("document = %+v", doc)
	}
	find(t, code, "EmailTemplate", "Docs/Welcome")
	if len(code) != 5 {
		t.Fatalf("code = %+v", code)
	}
}

func TestSplitCodeBundles(t *testing.T) {
	left, code := split(t, map[string]string{
		"package.xml":                 pkgXML,
		"lwc/hello/hello.js":          "export default class Hello {}",
		"lwc/hello/hello.html":        "<template></template>",
		"lwc/hello/hello.js-meta.xml": "<LightningComponentBundle><apiVersion>65.0</apiVersion></LightningComponentBundle>",
		"aura/Card/Card.cmp":          "<aura:component/>",
		"aura/Card/Card.cmp-meta.xml": "<AuraDefinitionBundle><apiVersion>65.0</apiVersion></AuraDefinitionBundle>",
		"aura/NoMeta/NoMeta.cmp":      "<aura:component/>",
	})
	if !slices.Equal(sortedKeys(left), []string{"package.xml"}) {
		t.Fatalf("rest = %v", sortedKeys(left))
	}
	l := find(t, code, "LightningComponentBundle", "hello")
	if l.FileName != "lwc/hello" || l.Node == nil {
		t.Fatalf("lwc = %+v", l)
	}
	find(t, code, "AuraDefinitionBundle", "Card")
	n := find(t, code, "AuraDefinitionBundle", "NoMeta")
	if n.Node != nil {
		t.Fatalf("bundle without meta has a node: %+v", n)
	}
}

func TestSplitCodeKeepsTopFolder(t *testing.T) {
	rest, code, err := SplitCode(zipOf(t, map[string]string{
		"unpackaged/package.xml":                pkgXML,
		"unpackaged/classes/Hello.cls":          "public class Hello {}",
		"unpackaged/classes/Hello.cls-meta.xml": "<ApexClass/>",
		"unpackaged/objects/Account.object":     "<CustomObject/>",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 1 || code[0].FileName != "classes/Hello.cls" {
		t.Fatalf("code = %+v", code)
	}
	z, err := zip.NewReader(bytes.NewReader(rest), int64(len(rest)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"unpackaged/objects/Account.object", "unpackaged/package.xml"}) {
		t.Fatalf("rest names = %v", names)
	}
	if _, err := mdapi.ReadZip(rest, mdapi.DefaultLimits); err != nil {
		t.Fatal(err)
	}
}

func TestSplitCodeRejectsBadZip(t *testing.T) {
	if _, _, err := SplitCode([]byte("not a zip")); err == nil {
		t.Fatal("expected an error")
	}
	if _, _, err := SplitCode(zipOf(t, map[string]string{"classes/A.cls": "x"})); err == nil {
		t.Fatal("expected missing package.xml")
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestSplitCodeRebuildsManifest(t *testing.T) {
	rest, code, err := SplitCode(zipOf(t, map[string]string{
		"package.xml":                `<?xml version="1.0" encoding="UTF-8"?><Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>*</members><name>ValidationRule</name></types><version>62.0</version></Package>`,
		"objects/Account.object":     "<CustomObject/>",
		"workflows/Account.workflow": "<Workflow/>",
		"destructiveChanges.xml":     pkgXML,
		"misc/readme.bin":            "\x00\x01 not xml",
	}))
	if err != nil {
		t.Fatal(err)
	}
	a, err := mdapi.ReadZip(rest, mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ty := range a.Manifest.Types {
		names = append(names, ty.Name)
		if !slices.Equal(ty.Members, []string{"*"}) {
			t.Fatalf("members = %v", ty.Members)
		}
	}
	if !slices.Equal(names, []string{"CustomObject", "Workflow"}) || a.Manifest.Version != "62.0" {
		t.Fatalf("manifest = %+v", a.Manifest)
	}
	if string(a.Files["destructiveChanges.xml"]) != pkgXML {
		t.Fatalf("destructive file changed: %v", a.Files["destructiveChanges.xml"])
	}
	if len(code) != 1 || code[0].Type != "" || code[0].FileName != "misc/readme.bin" || code[0].FullName != "misc/readme.bin" {
		t.Fatalf("code = %+v", code)
	}
	_, msgs := mdapi.Split(a)
	if len(msgs) != 0 {
		t.Fatalf("messages: %+v", msgs)
	}
}
