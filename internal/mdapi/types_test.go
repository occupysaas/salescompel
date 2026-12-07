package mdapi

import (
	"encoding/xml"
	"testing"
)

func TestDescribeShape(t *testing.T) {
	var r DescribeMetadataResult
	e := xml.Unmarshal([]byte("<result><metadataObjects><xmlName>Layout</xmlName><childXmlNames>Compat_P35_Child</childXmlNames></metadataObjects><partialSaveAllowed>true</partialSaveAllowed></result>"), &r)
	if e != nil || !r.PartialSaveAllowed || len(r.MetadataObjects) != 1 || r.MetadataObjects[0].XMLNameValue != "Layout" {
		t.Fatal(r, e)
	}
}

func TestRetrieveRequestManifest(t *testing.T) {
	var r RetrieveRequest
	if err := xml.Unmarshal([]byte("<request><unpackaged><types><members>*</members><name>Layout</name></types><version>65.0</version></unpackaged></request>"), &r); err != nil || r.Unpackaged.Version != "65.0" || len(r.Unpackaged.Types) != 1 || len(r.Unpackaged.Types[0].Members) != 1 {
		t.Fatal(r, err)
	}
}

func TestRetrieveNilZip(t *testing.T) {
	b, e := xml.Marshal(RetrieveResult{Status: "InProgress"})
	if e != nil {
		t.Fatal(e)
	}
	n := tree(t, string(b))
	z := n.Child("zipFile")
	if z == nil || len(z.Attr) != 1 || z.Attr[0].Name != (xml.Name{Space: "http://www.w3.org/2001/XMLSchema-instance", Local: "nil"}) || z.Attr[0].Value != "true" || n.Child("errorMessage") != nil {
		t.Fatal(string(b))
	}
}
