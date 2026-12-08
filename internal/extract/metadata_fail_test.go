package extract

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"salescompel/internal/bundle"
)

func TestDescribeMetadataFaultBecomesEntry(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.describeFault = "INSUFFICIENT_ACCESS"
	w, _ := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	want := bundle.InaccessibleEntry{Area: "metadata", Reason: "retrieve failed: INSUFFICIENT_ACCESS"}
	if res.Components != 0 || len(res.Inaccessible) != 1 || res.Inaccessible[0] != want {
		t.Fatalf("%+v", res)
	}
	if len(s.retrieves) != 0 {
		t.Fatalf("retrieves = %d", len(s.retrieves))
	}
}

func TestDescribeMetadataUnauthorizedAborts(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.describeFault = "INVALID_SESSION_ID"
	w, _ := newMetaWriter(t)
	_, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v", err)
	}
}

func TestRetrieveFailedBecomesEntry(t *testing.T) {
	for name, tc := range map[string]struct{ extra, reason string }{
		"code":    {`<errorStatusCode>INSUFFICIENT_ACCESS</errorStatusCode>`, "retrieve failed: INSUFFICIENT_ACCESS"},
		"no code": {"", "retrieve failed: UNKNOWN"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			s := newSOAPFake(t, f)
			s.statuses = []string{statusXML(true, "Failed", "", tc.extra)}
			w, dir := newMetaWriter(t)
			res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
			if err != nil {
				t.Fatal(err)
			}
			want := bundle.InaccessibleEntry{Area: "metadata", Reason: tc.reason}
			if res.Components != 0 || len(res.Inaccessible) != 1 || res.Inaccessible[0] != want {
				t.Fatalf("%+v", res)
			}
			if _, err := os.Stat(filepath.Join(dir, "metadata/package.xml")); !os.IsNotExist(err) {
				t.Errorf("package.xml written: %v", err)
			}
		})
	}
}

func TestUnknownFolderTypeEntry(t *testing.T) {
	f := newFake(t)
	s := newSOAPFake(t, f)
	s.descExtra = `<metadataObjects><directoryName>things</directoryName><inFolder>true</inFolder><xmlName>NewThing</xmlName></metadataObjects>`
	s.statuses = []string{statusXML(true, "Succeeded", buildZip(t, nil), "")}
	w, _ := newMetaWriter(t)
	res, err := ExtractMetadata(context.Background(), mustClient(t, f, "t"), w, "65.0", 0, generous)
	if err != nil {
		t.Fatal(err)
	}
	want := bundle.InaccessibleEntry{Area: "metadata", Type: "NewThing", Reason: "folder type not supported"}
	if len(res.Inaccessible) != 1 || res.Inaccessible[0] != want {
		t.Fatalf("inaccessible = %+v", res.Inaccessible)
	}
}

func TestRunMetadataFailureKeepsData(t *testing.T) {
	for name, set := range map[string]func(*soapFake){
		"describe fault":  func(s *soapFake) { s.describeFault = "INSUFFICIENT_ACCESS" },
		"retrieve failed": func(s *soapFake) { s.statuses = []string{statusXML(true, "Failed", "", "")} },
	} {
		t.Run(name, func(t *testing.T) {
			o := newOrg(t)
			set(o.soap)
			opts := runOpts(t.TempDir())
			sum, err := Run(context.Background(), o.client(t), opts)
			if err != nil {
				t.Fatal(err)
			}
			if sum.Components != 0 || sum.Inaccessible != 1 || sum.Objects != 5 {
				t.Fatalf("%+v", sum)
			}
			if _, err := os.Stat(filepath.Join(opts.Out, "data", "Account.csv")); err != nil {
				t.Fatal(err)
			}
			in, err := bundle.Open([]string{opts.Out}, bundle.DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			es := in.Manifest.Inaccessible
			if len(es) != 1 || es[0].Area != "metadata" || es[0].Type != "" {
				t.Fatalf("entries %+v", es)
			}
		})
	}
}
