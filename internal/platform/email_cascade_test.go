package platform

import (
	"context"
	"fmt"
	"testing"
)

// Plan 52, D52-15: deletes around a logged email.

type loggedEmail struct {
	task, message, relation string
}

// logEmail stores an email to person, logged as a Task on person and what,
// with one ToAddress relation naming person.
func logEmail(t *testing.T, f writeFixture, person, what string) loggedEmail {
	t.Helper()
	d := map[string]any{"Subject": "Email: Hello", "Status": "Completed"}
	if person != "" {
		d["WhoId"] = person
	}
	if what != "" {
		d["WhatId"] = what
	}
	var e loggedEmail
	e.task = mustCreate(t, f, f.user, "Task", d)
	m := map[string]any{"Subject": "Hello", "Status": "3", "ActivityId": e.task}
	if what != "" {
		m["RelatedToId"] = what
	}
	e.message = createEmail(t, f, m)
	r := map[string]any{"EmailMessageId": e.message, "RelationType": "ToAddress", "RelationAddress": "to@example.com"}
	if person != "" {
		r["RelationId"] = person
	}
	e.relation = mustCreate(t, f, f.user, "EmailMessageRelation", r)
	return e
}

func undeleteAs(t *testing.T, f writeFixture, id string) {
	t.Helper()
	if err := as(t, f, f.user, func(s *Store, p Principal) error {
		r, e := s.recordTx(p).Undelete(context.Background(), []string{id})
		if e == nil && !r[0].Success {
			return fmt.Errorf("restore: %v", r[0].Err)
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
}

func requireLive(t *testing.T, f writeFixture, table, id string) {
	t.Helper()
	if f.setupCount("SELECT count(*) FROM public."+table+" WHERE tenant_id=$1 AND id=$2", id) != 1 {
		t.Errorf("%s %s is not live", table, id)
	}
}

// requireEmailBinned is requireBinned for an EmailMessage, whose table name
// isn't its lower-cased plural.
func requireEmailBinned(t *testing.T, f writeFixture, id, root string) {
	t.Helper()
	if f.setupCount("SELECT count(*) FROM public.email_messages WHERE tenant_id=$1 AND id=$2", id) != 0 {
		t.Error("EmailMessage still live")
	}
	if f.setupCount("SELECT count(*) FROM sc_bin.email_messages WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", id, root) != 1 {
		t.Error("EmailMessage absent from parent bin")
	}
}

func TestDeleteTaskClearsActivityId(t *testing.T) {
	f := newWriteFixture(t)
	e := logEmail(t, f, taskContact(t, f, f.account), "")
	if err := deleteAs(t, f, f.user, "Task", e.task); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, map[string]string{"Task": e.task}, e.task)
	requireLive(t, f, "email_messages", e.message)
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", e.message), map[string]any{"ActivityId": nil})
}

func TestDeleteEmailMessageBinsTask(t *testing.T) {
	f := newWriteFixture(t)
	e := logEmail(t, f, taskContact(t, f, f.account), "")
	if err := deleteAs(t, f, f.user, "EmailMessage", e.message); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, map[string]string{"Task": e.task}, e.message)
	requireEmailBinned(t, f, e.message, e.message)
	if f.setupCount("SELECT count(*) FROM sc_bin.email_message_relations WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", e.relation, e.message) != 1 {
		t.Error("relation absent from the email's bin")
	}
}

func TestUndeleteEmailRestoresTask(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	e := logEmail(t, f, c, "")
	if err := deleteAs(t, f, f.user, "EmailMessage", e.message); err != nil {
		t.Fatal(err)
	}
	undeleteAs(t, f, e.message)
	assertConversionFields(t, conversionRow(t, f, "Task", e.task), map[string]any{"WhoId": c, "AccountId": f.account})
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", e.message), map[string]any{"ActivityId": e.task})
	assertConversionFields(t, conversionRow(t, f, "EmailMessageRelation", e.relation), map[string]any{"RelationId": c})
}

func TestDeleteContactKeepsEmailTask(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	e := logEmail(t, f, c, "")
	plain := mustCreate(t, f, f.user, "Task", map[string]any{"Subject": "Call", "WhoId": c})
	if err := deleteAs(t, f, f.user, "Contact", c); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, map[string]string{"Task": plain}, c)
	requireLive(t, f, "tasks", e.task)
	assertConversionFields(t, conversionRow(t, f, "Task", e.task), map[string]any{"WhoId": nil, "AccountId": nil})
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", e.message), map[string]any{"ActivityId": e.task})
	assertConversionFields(t, conversionRow(t, f, "EmailMessageRelation", e.relation), map[string]any{"RelationId": nil, "RelationObjectType": "Contact"})
	// Undelete puts both links back, and the Task's account with them.
	undeleteAs(t, f, c)
	assertConversionFields(t, conversionRow(t, f, "Task", e.task), map[string]any{"WhoId": c, "AccountId": f.account})
	assertConversionFields(t, conversionRow(t, f, "Task", plain), map[string]any{"WhoId": c})
	assertConversionFields(t, conversionRow(t, f, "EmailMessageRelation", e.relation), map[string]any{"RelationId": c})
}

func TestDeleteLeadKeepsEmailTask(t *testing.T) {
	f := newWriteFixture(t)
	lead := taskLead(t, f)
	e := logEmail(t, f, lead, "")
	plain := mustCreate(t, f, f.user, "Task", map[string]any{"Subject": "Call", "WhoId": lead})
	if err := deleteAs(t, f, f.user, "Lead", lead); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, map[string]string{"Task": plain}, lead)
	assertConversionFields(t, conversionRow(t, f, "Task", e.task), map[string]any{"WhoId": nil})
	assertConversionFields(t, conversionRow(t, f, "EmailMessageRelation", e.relation), map[string]any{"RelationId": nil})
	undeleteAs(t, f, lead)
	assertConversionFields(t, conversionRow(t, f, "Task", e.task), map[string]any{"WhoId": lead})
	assertConversionFields(t, conversionRow(t, f, "EmailMessageRelation", e.relation), map[string]any{"RelationId": lead})
}

func TestDeleteRelatedAccountBinsEmail(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	e := logEmail(t, f, "", a)
	if err := deleteAs(t, f, f.user, "Account", a); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, map[string]string{"Task": e.task}, a)
	requireEmailBinned(t, f, e.message, a)
	if f.setupCount("SELECT count(*) FROM sc_bin.email_message_relations WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", e.relation, a) != 1 {
		t.Error("relation absent from the account's bin")
	}
	undeleteAs(t, f, a)
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", e.message), map[string]any{"ActivityId": e.task, "RelatedToId": a})
}

// A Contact delete locks the EmailMessages of its email Tasks before the
// Tasks, as an EmailMessage delete does. Either may go first.
func TestContactDeleteEmailLockOrder(t *testing.T) {
	deleteContact := func(c string) activityOperation {
		return func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) }
	}
	deleteEmail := func(id string) activityOperation {
		return func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Delete(ctx, "EmailMessage", id)
		}
	}
	t.Run("email first", func(t *testing.T) {
		f := newWriteFixture(t)
		c := taskContact(t, f, f.account)
		e := logEmail(t, f, c, "")
		runActivityContenders(t, f, "SELECT id FROM public.email_messages WHERE tenant_id=$1 AND id=$2 FOR UPDATE", e.message,
			deleteEmail(e.message), deleteContact(c))
		requireBinned(t, f, map[string]string{"Task": e.task}, e.message)
		requireEmailBinned(t, f, e.message, e.message)
		requireBinned(t, f, map[string]string{"Contact": c}, c)
	})
	t.Run("contact first", func(t *testing.T) {
		f := newWriteFixture(t)
		c := taskContact(t, f, f.account)
		e := logEmail(t, f, c, "")
		runActivityContenders(t, f, "SELECT id FROM public.email_messages WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", e.message,
			deleteContact(c), deleteEmail(e.message))
		requireBinned(t, f, map[string]string{"Task": e.task}, e.message)
		requireEmailBinned(t, f, e.message, e.message)
		requireBinned(t, f, map[string]string{"Contact": c}, c)
		if f.setupCount("SELECT count(*) FROM sc_bin.tasks WHERE tenant_id=$1 AND id=$2 AND who_id IS NULL", e.task) != 1 {
			t.Error("email Task kept its WhoId")
		}
	})
}
