package uiapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// pathStrings gives the dotted form of each path.
func pathStrings(paths []Path) []string {
	var out []string
	for _, p := range paths {
		out = append(out, p.String())
	}
	return out
}

// checkOK runs CheckPaths and fails the test on a request-level error.
func checkOK(t *testing.T, objects, req, optional []string, d Describer) (map[string][]Path, map[string]error) {
	t.Helper()
	paths, failed, err := CheckPaths(objects, req, optional, d)
	if err != nil {
		t.Fatalf("CheckPaths(%q, %q, %q) error %v", objects, req, optional, err)
	}
	if paths == nil || failed == nil {
		t.Fatalf("CheckPaths returned nil maps")
	}
	return paths, failed
}

func TestFieldPathChecks(t *testing.T) {
	t.Parallel()
	open := testDescriber(nil, nil)
	contact := []string{"Contact"}
	deepOwner := "Contact.Account.Owner.Email"

	t.Run("visible paths in canonical case", func(t *testing.T) {
		t.Parallel()
		paths, failed := checkOK(t, contact, []string{"contact.name", "CONTACT.account.NAME", "contact.account.owner.email"}, nil, open)
		want := []Path{
			{Object: "Contact", Hops: []string{"Name"}},
			{Object: "Contact", Hops: []string{"Account", "Name"}},
			{Object: "Contact", Hops: []string{"Account", "Owner", "Email"}},
		}
		if len(failed) != 0 || !reflect.DeepEqual(paths["Contact"], want) {
			t.Fatalf("paths %v, failed %v", paths, failed)
		}
	})

	hidden := []struct {
		name          string
		hiddenObjects []string
		hiddenFields  []string
		path          string
	}{
		{"first hop hidden", nil, []string{"Contact.AccountId"}, "Contact.Account.Name"},
		{"first hop unknown", nil, nil, "Contact.Acount.Name"},
		{"middle hop hidden", nil, []string{"Account.OwnerId"}, deepOwner},
		{"middle hop unknown", nil, nil, "Contact.Account.Ownr.Email"},
		{"last field hidden", nil, []string{"User.Email"}, deepOwner},
		{"last field unknown", nil, nil, "Contact.Account.Owner.Emale"},
		{"target object hidden", []string{"Account"}, nil, "Contact.Account.Name"},
		{"root object hidden", []string{"Contact"}, nil, "Contact.Name"},
		{"name-traversable hop leaves the name object", nil, nil, "Task.What.Industry"},
		{"relationship as the last segment", nil, nil, "Contact.Account"},
		{"hop through a plain field", nil, nil, "Contact.Email.Name"},
	}
	for _, c := range hidden {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := testDescriber(c.hiddenObjects, c.hiddenFields)
			objects := []string{rootOf(c.path)}
			paths, failed := checkOK(t, objects, []string{c.path}, nil, d)
			if _, ok := paths[objects[0]]; ok || len(paths) != 0 {
				t.Fatalf("req: paths %v, want none", paths)
			}
			wantAPIError(t, failed[objects[0]], http.StatusBadRequest, codeField, msgField)

			paths, failed = checkOK(t, objects, nil, []string{c.path}, d)
			if len(paths) != 0 || len(failed) != 0 {
				t.Fatalf("optional: paths %v, failed %v; want both empty", paths, failed)
			}
		})
	}

	t.Run("failed optional dropped beside a good one", func(t *testing.T) {
		t.Parallel()
		d := testDescriber(nil, []string{"User.Email"})
		paths, failed := checkOK(t, contact, nil, []string{deepOwner, "Contact.Name"}, d)
		if len(failed) != 0 || !reflect.DeepEqual(pathStrings(paths["Contact"]), []string{"Contact.Name"}) {
			t.Fatalf("paths %v, failed %v", paths, failed)
		}
	})

	t.Run("name-traversable hop", func(t *testing.T) {
		t.Parallel()
		paths, failed := checkOK(t, []string{"Task"}, []string{"task.what.name"}, nil, open)
		if len(failed) != 0 || !reflect.DeepEqual(pathStrings(paths["Task"]), []string{"Task.What.Name"}) {
			t.Fatalf("paths %v, failed %v", paths, failed)
		}
	})

	t.Run("hop limit", func(t *testing.T) {
		t.Parallel()
		five := "Contact.Account.Parent.Parent.Parent.Parent.Name"
		paths, failed := checkOK(t, contact, []string{five}, nil, open)
		if len(failed) != 0 || !reflect.DeepEqual(pathStrings(paths["Contact"]), []string{five}) {
			t.Fatalf("paths %v, failed %v", paths, failed)
		}
		six := "Contact.Account.Parent.Parent.Parent.Parent.Parent.Name"
		for _, lists := range [][2][]string{{{six}, nil}, {nil, {six}}} {
			paths, failed, err := CheckPaths(contact, lists[0], lists[1], open)
			if paths != nil || failed != nil {
				t.Fatalf("six hops: maps %v %v, want nil", paths, failed)
			}
			wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
		}
	})

	t.Run("malformed name is a request error", func(t *testing.T) {
		t.Parallel()
		for _, lists := range [][2][]string{{{"Contact.Name'"}, nil}, {nil, {"Contact"}}} {
			paths, failed, err := CheckPaths(contact, lists[0], lists[1], open)
			if paths != nil || failed != nil {
				t.Fatalf("maps %v %v, want nil", paths, failed)
			}
			wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgIllegal)
		}
	})

	t.Run("object not among the records", func(t *testing.T) {
		t.Parallel()
		paths, failed, err := CheckPaths(contact, []string{"Contact.Name", "Account.Name"}, nil, open)
		if paths != nil || failed != nil {
			t.Fatalf("maps %v %v, want nil", paths, failed)
		}
		wantAPIError(t, err, http.StatusBadRequest, codeField, msgField)

		got, failedOpt := checkOK(t, contact, []string{"Contact.Name"}, []string{"Account.Name"}, open)
		if len(failedOpt) != 0 || len(got) != 1 || !reflect.DeepEqual(pathStrings(got["Contact"]), []string{"Contact.Name"}) {
			t.Fatalf("paths %v, failed %v", got, failedOpt)
		}
	})

	t.Run("two objects", func(t *testing.T) {
		t.Parallel()
		objects := []string{"Contact", "Account", "contact"}
		paths, failed := checkOK(t, objects, []string{"Contact.LastName", "Account.Name"}, []string{"Account.Industry"}, open)
		want := map[string][]string{"Contact": {"Contact.LastName"}, "Account": {"Account.Name", "Account.Industry"}}
		if len(failed) != 0 || len(paths) != 2 {
			t.Fatalf("paths %v, failed %v", paths, failed)
		}
		for key, names := range want {
			if !reflect.DeepEqual(pathStrings(paths[key]), names) {
				t.Fatalf("paths[%s] = %v, want %v", key, pathStrings(paths[key]), names)
			}
		}

		d := testDescriber(nil, []string{"Contact.Department"})
		paths, failed = checkOK(t, objects, []string{"Contact.LastName", "Contact.Department", "Account.Name"}, nil, d)
		if _, ok := paths["Contact"]; ok || len(failed) != 1 {
			t.Fatalf("paths %v, failed %v; want Contact failed only", paths, failed)
		}
		wantAPIError(t, failed["Contact"], http.StatusBadRequest, codeField, msgField)
		if !reflect.DeepEqual(pathStrings(paths["Account"]), []string{"Account.Name"}) {
			t.Fatalf("paths[Account] = %v", pathStrings(paths["Account"]))
		}
	})

	t.Run("duplicates removed", func(t *testing.T) {
		t.Parallel()
		paths, failed := checkOK(t, contact, []string{"Contact.Name", "contact.NAME"}, []string{"CONTACT.name", "Contact.Email"}, open)
		if len(failed) != 0 || !reflect.DeepEqual(pathStrings(paths["Contact"]), []string{"Contact.Name", "Contact.Email"}) {
			t.Fatalf("paths %v, failed %v", paths, failed)
		}
	})

	t.Run("nothing applies", func(t *testing.T) {
		t.Parallel()
		paths, failed := checkOK(t, contact, nil, nil, open)
		if len(paths) != 0 || len(failed) != 0 {
			t.Fatalf("paths %v, failed %v", paths, failed)
		}
	})

	t.Run("hidden equals unknown", func(t *testing.T) {
		t.Parallel()
		d := testDescriber(nil, []string{"Contact.Department"})
		_, hiddenFailed := checkOK(t, contact, []string{"Contact.Department"}, nil, d)
		_, unknownFailed := checkOK(t, contact, []string{"Contact.Nickname__c"}, nil, d)
		wantAPIError(t, hiddenFailed["Contact"], http.StatusBadRequest, codeField, msgField)
		wantAPIError(t, unknownFailed["Contact"], http.StatusBadRequest, codeField, msgField)
		hiddenBody, err := json.Marshal(hiddenFailed["Contact"])
		if err != nil {
			t.Fatal(err)
		}
		unknownBody, err := json.Marshal(unknownFailed["Contact"])
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(hiddenBody, unknownBody) {
			t.Fatalf("hidden body %s, unknown body %s", hiddenBody, unknownBody)
		}
		for _, name := range []string{"Department", "Nickname", "Contact"} {
			if bytes.Contains(hiddenBody, []byte(name)) {
				t.Fatalf("body %s names %q", hiddenBody, name)
			}
		}
	})

	t.Run("several targets: the first one only", func(t *testing.T) {
		t.Parallel()
		// A lookup to Account and User that is not name-traversable leads to
		// Account alone, as the query binder resolves it.
		multi := func(object string) (records.Object, bool) {
			o, ok := open(object)
			if ok && o.Name == "Contact" {
				rel := "Multi__r"
				o.Fields = append(append([]metadata.Field(nil), o.Fields...), metadata.Field{Name: "Multi__c", RelationshipName: &rel, ReferenceTo: []string{"Account", "User"}})
			}
			return o, ok
		}
		paths, failed := checkOK(t, contact, []string{"Contact.Multi__r.Industry"}, []string{"Contact.Multi__r.Username"}, multi)
		if got := pathStrings(paths["Contact"]); !reflect.DeepEqual(got, []string{"Contact.Multi__r.Industry"}) || len(failed) != 0 {
			t.Fatalf("paths %v, failed %v", got, failed)
		}
		_, failed = checkOK(t, contact, []string{"Contact.Multi__r.Username"}, nil, multi)
		wantAPIError(t, failed["Contact"], http.StatusBadRequest, codeField, msgField)
	})

	t.Run("input limits", func(t *testing.T) {
		t.Parallel()
		names := make([]string, MaxFieldEntries+1)
		for i := range names {
			names[i] = "Contact.Name"
		}
		_, _, err := CheckPaths(contact, names[:MaxFieldEntries/2], names[MaxFieldEntries/2:], open)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
		objects := make([]string, MaxRecordIDs+1)
		for i := range objects {
			objects[i] = "Contact"
		}
		_, _, err = CheckPaths(objects, nil, nil, open)
		wantAPIError(t, err, http.StatusBadRequest, codeIllegal, msgTooMany)
		if _, _, err = CheckPaths(objects[:MaxRecordIDs], names[:MaxFieldEntries], nil, open); err != nil {
			t.Fatalf("at the limits: %v", err)
		}
	})
}
