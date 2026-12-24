package uiapi

import (
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// declaredKinds reads every Kind constant declared in fieldtype's source,
// so that a kind added there later is checked here without a list to keep.
func declaredKinds(t *testing.T) []fieldtype.Kind {
	t.Helper()
	src, err := os.ReadFile("../fieldtype/kind.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []fieldtype.Kind
	for _, m := range regexp.MustCompile(`(?m)^\s+[A-Z]\w*\s+Kind = "(\w+)"`).FindAllStringSubmatch(string(src), -1) {
		out = append(out, fieldtype.Kind(m[1]))
	}
	if len(out) < 20 {
		t.Fatalf("read %d Kind constants from kind.go, want at least 20", len(out))
	}
	return out
}

func TestDataType(t *testing.T) {
	t.Parallel()

	t.Run("every describe type the server sends has a name", func(t *testing.T) {
		t.Parallel()
		active := 0
		for _, k := range declaredKinds(t) {
			if !k.Active() {
				continue
			}
			active++
			if DataType(k.DescribeType()) == "" {
				t.Errorf("kind %s: describe type %q has no dataType", k, k.DescribeType())
			}
		}
		if active < 20 {
			t.Errorf("%d active kinds, want the 20 the server runs or more", active)
		}
		for _, o := range metadata.StandardObjects() {
			for _, f := range o.Fields {
				// A few seeded fields leave Type to completion, as the
				// catalog does when it loads them.
				typ := f.Type
				if typ == "" {
					typ = metadata.Complete(f).Type
				}
				if DataType(typ) == "" {
					t.Errorf("%s.%s: describe type %q has no dataType", o.Name, f.Name, typ)
				}
			}
		}
		for _, object := range []string{"Attachment", "ContentVersion"} {
			f, ok := metadata.BlobField(object)
			if !ok || DataType(f.Type) == "" {
				t.Errorf("%s blob field: describe type %q has no dataType", object, f.Type)
			}
		}
	})

	t.Run("unknown type", func(t *testing.T) {
		t.Parallel()
		for _, typ := range []string{"", "anyType", "Picklist", "STRING"} {
			if got := DataType(typ); got != "" {
				t.Errorf("DataType(%q) = %q, want empty", typ, got)
			}
		}
	})

	t.Run("the record's table equals the code's", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile("../../docs/compat/plan-99-ui-api-records.md")
		if err != nil {
			t.Fatal(err)
		}
		got := recordTable(t, string(raw))
		if !maps.Equal(got, dataTypes) {
			for k, v := range dataTypes {
				if got[k] != v {
					t.Errorf("record: %q → %q, code: %q", k, got[k], v)
				}
			}
			for k, v := range got {
				if _, ok := dataTypes[k]; !ok {
					t.Errorf("record has %q → %q, code has no entry", k, v)
				}
			}
		}
	})
}

// recordTable parses the dataType table of the record: the rows after its
// header line up to the next blank line, without the separator row.
func recordTable(t *testing.T, doc string) map[string]string {
	t.Helper()
	const header = "| Describe type | `dataType` |"
	_, after, ok := strings.Cut(doc, "\n"+header+"\n")
	if !ok {
		t.Fatal("dataType table header not found in the record")
	}
	out := map[string]string{}
	for _, line := range strings.Split(after, "\n") {
		if strings.TrimSpace(line) == "" {
			break
		}
		if strings.HasPrefix(line, "|---") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 2 {
			t.Fatalf("table row %q has %d cells", line, len(cells))
		}
		key := strings.Trim(strings.TrimSpace(cells[0]), "`")
		value := strings.Trim(strings.TrimSpace(cells[1]), "`")
		if _, dup := out[key]; dup {
			t.Fatalf("table lists %q twice", key)
		}
		out[key] = value
	}
	return out
}
