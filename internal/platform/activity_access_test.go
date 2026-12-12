package platform

import (
	"context"
	"fmt"
	"testing"
)

type activityAccessFixture struct {
	writeFixture
	owner, peer, parent string
}

func newActivityAccessFixture(t *testing.T) activityAccessFixture {
	t.Helper()
	f := newWriteFixture(t)
	a := sharingUser(t, f, "activity-owner", "Standard User")
	b := sharingUser(t, f, "activity-peer", "Standard User")
	setOWD(t, f, "Account", "None")
	parent := mustCreate(t, f, a, "Account", map[string]any{"Name": "Private account"})
	return activityAccessFixture{f, a, b, parent}
}

func (f activityAccessFixture) visible(t *testing.T, user, object, id string, want bool) {
	t.Helper()
	got := queryAs(t, f.writeFixture, user, "SELECT Id FROM "+object+" WHERE Id = '"+id+"'").TotalSize
	if (got == 1) != want || got > 1 {
		t.Errorf("%s %s visible to %s: got %d rows, want visible=%t", object, id, user, got, want)
	}
}

func (f activityAccessFixture) share(t *testing.T, level string) string {
	t.Helper()
	return mustCreate(t, f.writeFixture, f.owner, "AccountShare", map[string]any{"AccountId": f.parent, "UserOrGroupId": f.peer, "AccountAccessLevel": level, "OpportunityAccessLevel": "None"})
}

func TestTaskReadFollowsWhat(t *testing.T) {
	f := newActivityAccessFixture(t)
	id := mustCreate(t, f.writeFixture, f.owner, "Task", map[string]any{"Subject": "Call", "WhatId": f.parent})
	f.visible(t, f.peer, "Task", id, false)
	f.share(t, "Read")
	f.visible(t, f.peer, "Task", id, true)
}

func TestTaskReadFollowsWho(t *testing.T) {
	f := newActivityAccessFixture(t)
	lead := mustCreate(t, f.writeFixture, f.peer, "Lead", map[string]any{"LastName": "Reader", "Company": "Acme"})
	id := mustCreate(t, f.writeFixture, f.owner, "Task", map[string]any{"Subject": "Call", "WhoId": lead})
	f.visible(t, f.peer, "Task", id, true)
	if err := updateAs(t, f.writeFixture, f.peer, "Task", id, map[string]any{"Subject": "Called"}); err != nil {
		t.Fatal(err)
	}
}

func TestTaskEditNeedsWhatEdit(t *testing.T) {
	f := newActivityAccessFixture(t)
	contact := mustCreate(t, f.writeFixture, f.peer, "Contact", map[string]any{"LastName": "Reader"})
	id := mustCreate(t, f.writeFixture, f.user, "Task", map[string]any{"OwnerId": f.owner, "Subject": "Call", "WhatId": f.parent, "WhoId": contact})
	f.visible(t, f.peer, "Task", id, true)
	update := func() error {
		return updateAs(t, f.writeFixture, f.peer, "Task", id, map[string]any{"Subject": "Called"})
	}
	wantCode(t, "task update", update(), "INSUFFICIENT_ACCESS_OR_READONLY")
	wantCode(t, "task delete", deleteAs(t, f.writeFixture, f.peer, "Task", id), "INSUFFICIENT_ACCESS_OR_READONLY")
	f.share(t, "Edit")
	if err := update(); err != nil {
		t.Fatal(err)
	}
	if err := deleteAs(t, f.writeFixture, f.peer, "Task", id); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateEventOwnerOnly(t *testing.T) {
	f := newActivityAccessFixture(t)
	f.share(t, "Edit")
	for _, private := range []bool{false, true} {
		id := mustCreate(t, f.writeFixture, f.owner, "Event", map[string]any{"Subject": "Visit", "StartDateTime": "2026-12-11T09:00:00Z", "EndDateTime": "2026-12-11T10:00:00Z", "WhatId": f.parent, "IsPrivate": private})
		f.visible(t, f.owner, "Event", id, true)
		f.visible(t, f.user, "Event", id, true)
		f.visible(t, f.peer, "Event", id, !private)
	}
}

func TestPrivateNoteOwnerOnly(t *testing.T) {
	f := newActivityAccessFixture(t)
	f.share(t, "Edit")
	for _, private := range []bool{false, true} {
		id := mustCreate(t, f.writeFixture, f.owner, "Note", map[string]any{"Title": "Visit", "ParentId": f.parent, "IsPrivate": private})
		f.visible(t, f.owner, "Note", id, true)
		f.visible(t, f.user, "Note", id, true)
		f.visible(t, f.peer, "Note", id, !private)
	}
}

func TestOrphanTaskOwnerOnly(t *testing.T) {
	f := newActivityAccessFixture(t)
	id := mustCreate(t, f.writeFixture, f.owner, "Task", map[string]any{"Subject": "Call"})
	f.visible(t, f.owner, "Task", id, true)
	f.visible(t, f.peer, "Task", id, false)
}

func TestNoteOwnerDeleteAndUndeleteWithParentEdit(t *testing.T) {
	f := newActivityAccessFixture(t)
	f.share(t, "Edit")
	wantCode(t, "account delete", deleteAs(t, f.writeFixture, f.peer, "Account", f.parent), "INSUFFICIENT_ACCESS_OR_READONLY")
	for object, fields := range map[string]map[string]any{
		"Note":       {"Title": "Shared account note", "ParentId": f.parent},
		"Attachment": {"Name": "sample.txt", "Body": "YQ==", "ParentId": f.parent},
	} {
		id := mustCreate(t, f.writeFixture, f.peer, object, fields)
		if err := deleteAs(t, f.writeFixture, f.peer, object, id); err != nil {
			t.Fatalf("delete %s: %v", object, err)
		}
		f.visible(t, f.peer, object, id, false)
		err := as(t, f.writeFixture, f.peer, func(s *Store, p Principal) error {
			results, err := s.recordTx(p).Undelete(context.Background(), []string{id})
			if err == nil && !results[0].Success {
				return fmt.Errorf("undelete %s: %v", object, results[0].Err)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		f.visible(t, f.peer, object, id, true)
	}
}
