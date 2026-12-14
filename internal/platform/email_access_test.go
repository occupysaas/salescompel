package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"testing"

	"salescompel/internal/recordid"
)

// testID is a fresh 18-character ID with prefix.
func testID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	base := prefix + hex.EncodeToString(b)
	return base + recordid.Checksum(base)
}

// insertEmail stores an EmailMessage created by owner, logged as task when
// task isn't empty, with one ToAddress relation. The send path that fills
// owner_id comes later, so the rows go in directly.
func insertEmail(t *testing.T, f activityAccessFixture, owner, task, subject string) (message, relation string) {
	t.Helper()
	var activity any
	if task != "" {
		activity = task
	}
	ctx := context.Background()
	err := f.s.pool.QueryRow(ctx, `INSERT INTO public.email_messages(tenant_id,id,owner_id,activity_id,subject,created_by_id,last_modified_by_id)
		VALUES($1,$5,$2,$3,$4,$2,$2) RETURNING id`, f.tenant, owner, activity, subject, testID("02s")).Scan(&message)
	if err != nil {
		t.Fatal(err)
	}
	err = f.s.pool.QueryRow(ctx, `INSERT INTO public.email_message_relations(tenant_id,id,email_message_id,relation_type,relation_address,created_by_id,last_modified_by_id)
		VALUES($1,$4,$2,'ToAddress','to@example.com',$3,$3) RETURNING id`, f.tenant, message, owner, testID("0CZ")).Scan(&relation)
	if err != nil {
		t.Fatal(err)
	}
	return message, relation
}

func TestEmailMessageFollowsTask(t *testing.T) {
	f := newActivityAccessFixture(t)
	task := mustCreate(t, f.writeFixture, f.owner, "Task", map[string]any{"Subject": "Email: Hello", "WhatId": f.parent})
	id, _ := insertEmail(t, f, f.owner, task, "Hello")
	f.visible(t, f.owner, "EmailMessage", id, true)
	f.visible(t, f.user, "EmailMessage", id, true)
	f.visible(t, f.peer, "EmailMessage", id, false)
	f.share(t, "Read")
	f.visible(t, f.peer, "EmailMessage", id, true)
	update := func() error {
		return updateAs(t, f.writeFixture, f.peer, "EmailMessage", id, map[string]any{"Subject": "Edited"})
	}
	wantCode(t, "email update with task read", update(), "INSUFFICIENT_ACCESS_OR_READONLY")
	wantCode(t, "email delete with task read", deleteAs(t, f.writeFixture, f.peer, "EmailMessage", id), "INSUFFICIENT_ACCESS_OR_READONLY")
	// The task's access decides, not the email's creator.
	if _, e := f.s.pool.Exec(context.Background(), `UPDATE public.email_messages SET owner_id=$3 WHERE tenant_id=$1 AND id=$2`, f.tenant, id, f.peer); e != nil {
		t.Fatal(e)
	}
	wantCode(t, "creator update with task read", update(), "INSUFFICIENT_ACCESS_OR_READONLY")
}

func TestEmailMessageEditFollowsTaskEdit(t *testing.T) {
	f := newActivityAccessFixture(t)
	task := mustCreate(t, f.writeFixture, f.owner, "Task", map[string]any{"Subject": "Email: Hello", "WhatId": f.parent})
	id, _ := insertEmail(t, f, f.owner, task, "Hello")
	f.share(t, "Edit")
	if err := updateAs(t, f.writeFixture, f.peer, "EmailMessage", id, map[string]any{"Subject": "Edited"}); err != nil {
		t.Fatal(err)
	}
}

func TestUnloggedEmailOwnerOnly(t *testing.T) {
	f := newActivityAccessFixture(t)
	f.share(t, "Edit")
	id, _ := insertEmail(t, f, f.owner, "", "Unlogged")
	f.visible(t, f.owner, "EmailMessage", id, true)
	f.visible(t, f.user, "EmailMessage", id, true)
	f.visible(t, f.peer, "EmailMessage", id, false)
	if err := updateAs(t, f.writeFixture, f.owner, "EmailMessage", id, map[string]any{"Subject": "Edited"}); err != nil {
		t.Fatal(err)
	}
	wantCode(t, "peer update of unlogged email", updateAs(t, f.writeFixture, f.peer, "EmailMessage", id, map[string]any{"Subject": "Peer"}), "NOT_FOUND")
}

func TestEmailRelationFollowsMessage(t *testing.T) {
	f := newActivityAccessFixture(t)
	task := mustCreate(t, f.writeFixture, f.owner, "Task", map[string]any{"Subject": "Email: Hello", "WhatId": f.parent})
	message, relation := insertEmail(t, f, f.owner, task, "Hello")
	_, unlogged := insertEmail(t, f, f.owner, "", "Unlogged")
	subquery := "SELECT Id, (SELECT Id FROM EmailMessageRelations) FROM EmailMessage WHERE Id = '" + message + "'"
	children := func(user string) int {
		t.Helper()
		res := queryAs(t, f.writeFixture, user, subquery)
		if len(res.Records) != 1 {
			return -1
		}
		raw, err := json.Marshal(res.Records[0]["EmailMessageRelations"])
		if err != nil {
			t.Fatal(err)
		}
		var sub struct {
			Records []any `json:"records"`
		}
		_ = json.Unmarshal(raw, &sub) // null: no relations
		return len(sub.Records)
	}
	f.visible(t, f.owner, "EmailMessageRelation", relation, true)
	f.visible(t, f.owner, "EmailMessageRelation", unlogged, true)
	f.visible(t, f.peer, "EmailMessageRelation", relation, false)
	f.visible(t, f.peer, "EmailMessageRelation", unlogged, false)
	if n := children(f.owner); n != 1 {
		t.Errorf("owner subquery: %d relations, want 1", n)
	}
	if n := children(f.peer); n != -1 {
		t.Errorf("peer subquery before share: %d, want no message", n)
	}
	f.share(t, "Read")
	f.visible(t, f.peer, "EmailMessageRelation", relation, true)
	f.visible(t, f.peer, "EmailMessageRelation", unlogged, false)
	if n := children(f.peer); n != 1 {
		t.Errorf("peer subquery after share: %d relations, want 1", n)
	}
	res := queryAs(t, f.writeFixture, f.peer, "SELECT Id, EmailMessage.Subject FROM EmailMessageRelation")
	if res.TotalSize != 1 {
		t.Errorf("peer relations: %d, want 1", res.TotalSize)
	}
	wantCode(t, "relation delete with message read", deleteAs(t, f.writeFixture, f.peer, "EmailMessageRelation", relation), "INSUFFICIENT_ACCESS_OR_READONLY")
}

func TestEmailRelationCreateNeedsMessageEdit(t *testing.T) {
	f := newActivityAccessFixture(t)
	task := mustCreate(t, f.writeFixture, f.owner, "Task", map[string]any{"Subject": "Email: Hello", "WhatId": f.parent})
	message, _ := insertEmail(t, f, f.owner, task, "Hello")
	create := func() error {
		_, err := createAs(t, f.writeFixture, f.peer, "EmailMessageRelation", map[string]any{"EmailMessageId": message, "RelationType": "CcAddress", "RelationAddress": "cc@example.com"})
		return err
	}
	f.share(t, "Read")
	wantCode(t, "relation create with message read", create(), "INSUFFICIENT_ACCESS_OR_READONLY")
	if _, e := f.s.pool.Exec(context.Background(), `UPDATE sc_sharing.shares SET access_level='Edit' WHERE tenant_id=$1 AND record_id=$2 AND user_or_group_id=$3`, f.tenant, f.parent, f.peer); e != nil {
		t.Fatal(e)
	}
	if err := create(); err != nil {
		t.Fatal(err)
	}
}
