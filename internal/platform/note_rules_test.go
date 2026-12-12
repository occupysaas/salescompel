package platform

import (
	"context"
	"errors"
	"slices"
	"testing"

	"salescompel/internal/metadata"
)

func TestNoteNeedsTitle(t *testing.T) {
	f := newWriteFixture(t)
	_, err := createAs(t, f, f.user, "Note", map[string]any{"ParentId": f.account})
	var api *APIError
	if !errors.As(err, &api) || api.Code != "REQUIRED_FIELD_MISSING" || api.Message != "Required fields are missing: [Title]" {
		t.Fatalf("missing Title: %v", err)
	}
}

func TestNoteParentAnyRecord(t *testing.T) {
	f := newWriteFixture(t)
	obj, err := metadata.CreateObject(t.Context(), f.s.pool, f.tenant, metadata.ObjectInput{Name: "Widget__c", Label: "Widget", PluralLabel: "Widgets"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.s.pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+obj.TableSQL()+" CASCADE") })
	for _, parent := range []string{f.account, mustCreate(t, f, f.user, "Opportunity", opportunityData()), mustCreate(t, f, f.user, obj.Name, map[string]any{"Name": "Widget"})} {
		id := mustCreate(t, f, f.user, "Note", map[string]any{"Title": "Parent test", "ParentId": parent[:15]})
		if got := f.one("SELECT ParentId FROM Note WHERE Id='"+id+"'", "ParentId"); got != parent {
			t.Errorf("ParentId = %s, want %s", got, parent)
		}
	}
}

func TestNoteParentSetupRefused(t *testing.T) {
	f := newWriteFixture(t)
	_, err := createAs(t, f, f.user, "Note", map[string]any{"Title": "Setup", "ParentId": f.user})
	assertNoteParentError(t, err, f.user)
	id := mustCreate(t, f, f.user, "Note", map[string]any{"Title": "Valid", "ParentId": f.account})
	assertNoteParentError(t, updateAs(t, f, f.user, "Note", id, map[string]any{"ParentId": f.user[:15]}), f.user[:15])
	err = as(t, f, f.user, func(s *Store, p Principal) error {
		p.Load = true
		_, err := s.recordTx(p).Create(t.Context(), "Note", map[string]any{"Title": "Load", "ParentId": f.user})
		return err
	})
	assertNoteParentError(t, err, f.user)
}

func assertNoteParentError(t *testing.T, err error, parent string) {
	t.Helper()
	var api *APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "FIELD_INTEGRITY_EXCEPTION" || api.Message != "Parent ID: id value of incorrect type: "+parent || !slices.Equal(api.Fields, []string{"ParentId"}) {
		t.Fatalf("User parent: %+v", err)
	}
}

func TestNoteOwnerDefaults(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Note", map[string]any{"Title": "Default owner", "ParentId": f.account})
	if got := f.one("SELECT OwnerId FROM Note WHERE Id='"+id+"'", "OwnerId"); got != f.user {
		t.Fatalf("owner = %s, want %s", got, f.user)
	}
}

func TestNoteMissingParent(t *testing.T) {
	f := newWriteFixture(t)
	_, err := createAs(t, f, f.user, "Note", map[string]any{"Title": "Missing", "ParentId": "001000000000000"})
	wantCode(t, "missing parent", err, "INVALID_CROSS_REFERENCE_KEY")
	if err := deleteAs(t, f, f.user, "Account", f.account); err != nil {
		t.Fatal(err)
	}
	_, err = createAs(t, f, f.user, "Note", map[string]any{"Title": "Deleted", "ParentId": f.account})
	wantCode(t, "deleted parent", err, "ENTITY_IS_DELETED")
}
