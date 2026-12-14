package records

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// parentReadPerms is the Standard User profile (policytest.StandardUser)
// without any grant on the object withheld: no object Read, no field access.
func parentReadPerms(objects []metadata.Object, withheld string) policy.Permissions {
	s := policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}, Objects: map[string]policy.ObjectAccess{}, Fields: map[string]policy.FieldAccess{}}
	for _, o := range objects {
		if metadata.IsSetupObject(o.Name) || o.Name == withheld {
			continue
		}
		s.Objects[o.Name] = policy.ObjectAccess{Read: true, Create: true, Edit: true, Delete: true}
		for _, f := range o.Fields {
			if metadata.Permissionable(f) {
				s.Fields[o.Name+"."+f.Name] = policy.FieldAccess{Read: true, Edit: f.Createable || f.Updateable}
			}
		}
	}
	return policy.Union(s)
}

// parentReadFixture: an Opportunity every user reads through public sharing,
// and one user seen three ways: with Opportunity object Read (granted),
// without it (noRead), and with Read but the Opportunity hidden by its
// org-wide default (hidden).
type parentReadFixture struct {
	b *binDB

	account, opp, missing, task, note, ownAccount string

	granted, noRead, hiddenBySharing Principal
}

func newParentReadFixture(t *testing.T) *parentReadFixture {
	t.Helper()
	b := newFileDB(t)
	f := &parentReadFixture{b: b}
	f.account = b.create("Account", map[string]any{"Name": "Parent Account"})
	f.opp = b.create("Opportunity", map[string]any{"Name": "Shared", "StageName": "Qualify", "CloseDate": "2030-12-31", "AccountId": f.account})
	f.missing = testUserID("006000000000PR9")
	f.granted = b.standardUser(testUserID("005000000000PR1"), map[string]string{"Opportunity": metadata.AccessRead})
	f.noRead = f.granted
	f.noRead.Perms = parentReadPerms(b.p.Catalog.Objects, "Opportunity")
	if f.noRead.Perms.Object("Opportunity").Read || !f.noRead.Perms.Object("Task").Create {
		t.Fatal("fixture permissions")
	}
	f.hiddenBySharing = f.granted
	f.hiddenBySharing.Sharing = policy.NewSharing(map[string]string{"Opportunity": metadata.AccessNone})
	f.ownAccount = b.mustCreateAs(f.granted, "Account", map[string]any{"Name": "Own"})
	f.task = b.mustCreateAs(f.granted, "Task", map[string]any{"Subject": "Mine"})
	f.note = b.mustCreateAs(f.granted, "Note", map[string]any{"Title": "Mine", "ParentId": f.ownAccount})
	return f
}

// write runs fn as one request would, committing only when it succeeds.
func (f *parentReadFixture) write(ctx context.Context, fn func(db database) error) error {
	tx, err := f.b.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.b.p.Tenant); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// parentReadWrites are the writes that name a polymorphic parent.
func (f *parentReadFixture) parentReadWrites() map[string]func(ctx context.Context, db database, p Principal, parent string) error {
	created := func(object string, data map[string]any, field string) func(context.Context, database, Principal, string) error {
		return func(ctx context.Context, db database, p Principal, parent string) error {
			row := with(map[string]any{}, field, parent)
			for k, v := range data {
				row[k] = v
			}
			_, err := create(ctx, db, p, object, row)
			return err
		}
	}
	updated := func(object, id, field string) func(context.Context, database, Principal, string) error {
		return func(ctx context.Context, db database, p Principal, parent string) error {
			return update(ctx, db, p, object, id, map[string]any{field: parent})
		}
	}
	return map[string]func(context.Context, database, Principal, string) error{
		"Task create":       created("Task", map[string]any{"Subject": "Call"}, "WhatId"),
		"Event create":      created("Event", map[string]any{"Subject": "Visit", "StartDateTime": "2026-12-11T09:00:00Z", "EndDateTime": "2026-12-11T10:00:00Z"}, "WhatId"),
		"Note create":       created("Note", map[string]any{"Title": "Plan"}, "ParentId"),
		"Attachment create": created("Attachment", map[string]any{"Name": "a.txt", "Body": b64("a")}, "ParentId"),
		"Task update":       updated("Task", f.task, "WhatId"),
		"Note update":       updated("Note", f.note, "ParentId"),
	}
}

// sameParentRefusal asserts that got is the refusal of a hidden parent and
// that it equals want in status, code, message and fields.
func sameParentRefusal(t *testing.T, name string, got, want error) {
	t.Helper()
	var g, w *APIError
	if !errors.As(got, &g) || !errors.As(want, &w) {
		t.Errorf("%s: got %v, want %v (API errors)", name, got, want)
		return
	}
	if g.Status != 400 || g.Code != "INVALID_CROSS_REFERENCE_KEY" {
		t.Errorf("%s: got %d %s %q, want 400 INVALID_CROSS_REFERENCE_KEY", name, g.Status, g.Code, g.Message)
	}
	if g.Status != w.Status || g.Code != w.Code || g.Message != w.Message || !slices.Equal(g.Fields, w.Fields) {
		t.Errorf("%s: got %+v, want %+v", name, g, w)
	}
}

// A parent the caller can see through sharing, but whose object they can't
// read, is refused as a hidden record is, and as a missing one (F48-32). The
// refusal comes before the parent is locked or the account derived from it:
// the Opportunity is locked by another transaction the whole time, and only a
// write that waits for that lock reaches the deadline.
func TestParentNeedsObjectRead(t *testing.T) {
	f := newParentReadFixture(t)
	b := f.b
	holder, err := b.pool.Begin(b.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())
	if _, err = holder.Exec(b.ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", b.p.Tenant, f.opp); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	for name, run := range f.parentReadWrites() {
		noRead := f.write(ctx, func(db database) error { return run(ctx, db, f.noRead, f.opp) })
		hidden := f.write(ctx, func(db database) error { return run(ctx, db, f.hiddenBySharing, f.opp) })
		missing := f.write(ctx, func(db database) error { return run(ctx, db, f.noRead, f.missing) })
		sameParentRefusal(t, name+", hidden by sharing", noRead, hidden)
		sameParentRefusal(t, name+", missing", noRead, missing)
	}
	if err = holder.Rollback(b.ctx); err != nil {
		t.Fatal(err)
	}
	// Nothing was written: the task has no parent and no account, the note
	// keeps its parent.
	tasks, notes := b.object("Task").TableSQL(), b.object("Note").TableSQL()
	if n := b.count("SELECT count(*) FROM "+tasks+" WHERE tenant_id=$1 AND what_id IS NULL AND account_id IS NULL AND id=$2", f.task); n != 1 {
		t.Error("task changed by a refused update")
	}
	if n := b.count("SELECT count(*) FROM "+notes+" WHERE tenant_id=$1 AND parent_id=$2 AND id=$3", f.ownAccount, f.note); n != 1 {
		t.Error("note changed by a refused update")
	}
	if n := b.count("SELECT count(*) FROM "+tasks+" WHERE tenant_id=$1 AND what_id=$2", f.opp); n != 0 {
		t.Errorf("%d tasks under the opportunity", n)
	}
}

// Control: with object Read the same writes succeed, and an activity takes
// the opportunity's account.
func TestParentWithObjectRead(t *testing.T) {
	f := newParentReadFixture(t)
	for name, run := range f.parentReadWrites() {
		if err := f.write(f.b.ctx, func(db database) error { return run(f.b.ctx, db, f.granted, f.opp) }); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := f.b.count("SELECT count(*) FROM "+f.b.object("Task").TableSQL()+" WHERE tenant_id=$1 AND what_id=$2 AND account_id=$3", f.opp, f.account); n != 2 {
		t.Errorf("%d tasks under the opportunity with its account, want 2", n)
	}
	if n := f.b.count("SELECT count(*) FROM "+f.b.object("Event").TableSQL()+" WHERE tenant_id=$1 AND what_id=$2 AND account_id=$3", f.opp, f.account); n != 1 {
		t.Errorf("%d events under the opportunity with its account, want 1", n)
	}
}
