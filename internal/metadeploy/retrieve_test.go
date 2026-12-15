package metadeploy

import (
	"encoding/base64"
	"salescompel/internal/mdapi"
	"strings"
	"testing"
)

func (f fixture) retrieve(types ...mdapi.PackageType) (*mdapi.Archive, mdapi.RetrieveResult) {
	f.t.Helper()
	id, err := StartRetrieve(f.ctx, f.Pool, f.tenant, "fixture", mdapi.RetrieveRequest{Unpackaged: mdapi.Package{Version: "66.0", Types: types}})
	if err != nil || !strings.HasPrefix(id, "09S") {
		f.t.Fatal(id, err)
	}
	r, err := RetrieveStatus(f.ctx, f.Pool, f.tenant, id, true)
	if err != nil || r.Status != "Pending" {
		f.t.Fatal(r, err)
	}
	if ran, err := f.RunOnceDeploy(f.ctx); !ran || err != nil {
		f.t.Fatal(ran, err)
	}
	r, err = RetrieveStatus(f.ctx, f.Pool, f.tenant, id, true)
	if err != nil || !r.Success {
		f.t.Fatal(r, err)
	}
	b, err := base64.StdEncoding.DecodeString(r.ZipFile)
	if err != nil {
		f.t.Fatal(err)
	}
	a, err := mdapi.ReadZip(b, mdapi.DefaultLimits)
	if err != nil {
		f.t.Fatal(err)
	}
	return a, r
}
func member(kind, name string) mdapi.PackageType {
	return mdapi.PackageType{Name: kind, Members: []string{name}}
}
func TestRetrieveMessages(t *testing.T) {
	f := setup(t)
	a, r := f.retrieve(member("Translations", "*"), member("Imaginary", "*"), member("Profile", "Missing"))
	if a.Manifest.Version != "66.0" || len(r.Messages) != 2 || r.Messages[0].Problem != "Entity type 'Imaginary' is not available in this organization" || r.Messages[1].Problem != "Entity of type 'Profile' named 'Missing' cannot be found" {
		t.Fatal(r.Messages, a.Manifest)
	}
	if len(r.FileProperties) != 1 || r.FileProperties[0].Type != "Package" || r.FileProperties[0].FileName != "unpackaged/package.xml" {
		t.Fatal(r.FileProperties)
	}
}
func TestDescribeAndList(t *testing.T) {
	f := setup(t)
	d, err := DescribeMetadata(f.ctx, f.Pool, f.tenant)
	if err != nil || len(d.MetadataObjects) < 6 {
		t.Fatal(d, err)
	}
	p, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "CustomObject"}, {Type: "Translations"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range p {
		if v.FullName == "Account" && v.ID == "" && strings.HasPrefix(v.CreatedDate, "1970-01-01") {
			return
		}
	}
	t.Fatal("missing standard Account")
}
