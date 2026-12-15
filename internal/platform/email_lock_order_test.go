package platform

import (
	"context"
	"errors"
	"testing"
)

// Plan 52 lock order: a Task before the EmailMessages naming it, as every
// delete whose set holds a Task takes them (cascadeSet, then restoreLinks
// and the ActivityId foreign key). An EmailMessage delete takes its
// RelatedTo record first, so it serializes with a RelatedTo delete whose
// cascade reaches the email before the Task. The Contact and Lead deletes
// take the person's Events, then Tasks, and never the emails.

const lockTask = "SELECT id FROM public.tasks WHERE tenant_id=$1 AND id=$2 FOR UPDATE"

func deleteOp(object, id string) activityOperation {
	return func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, object, id) }
}

// goneOK accepts the delete of a row that the first delete already binned.
func goneOK(op activityOperation) activityOperation {
	return func(ctx context.Context, s *Store, p Principal) error {
		var api *APIError
		if err := op(ctx, s, p); err != nil && !(errors.As(err, &api) && api.Code == "ENTITY_IS_DELETED") {
			return err
		}
		return nil
	}
}

// emailOnTask stores an unrelated email logged as a Task on who and what.
func emailOnTask(t *testing.T, f writeFixture, who, what string) loggedEmail {
	t.Helper()
	e := logEmail(t, f, who, "")
	if what != "" {
		conversionSQL(t, f, "UPDATE public.tasks SET what_id=$3 WHERE tenant_id=$1 AND id=$2", e.task, what)
	}
	return e
}

func TestTaskDeleteConcurrentEmailDelete(t *testing.T) {
	f := newWriteFixture(t)
	e := emailOnTask(t, f, taskContact(t, f, f.account), "")
	runActivityContenders(t, f, lockTask, e.task, deleteOp("Task", e.task), deleteOp("EmailMessage", e.message))
	requireBinned(t, f, map[string]string{"Task": e.task}, e.task)
	requireEmailBinned(t, f, e.message, e.message)
}

func TestTaskDeleteConcurrentContactDelete(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	e := emailOnTask(t, f, c, "")
	runActivityContenders(t, f, lockTask, e.task, deleteOp("Task", e.task), deleteOp("Contact", c))
	requireBinned(t, f, map[string]string{"Task": e.task}, e.task)
	requireBinned(t, f, map[string]string{"Contact": c}, c)
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", e.message), map[string]any{"ActivityId": nil})
}

// The email Task's What is the Account; the email names no RelatedTo.
func TestAccountDeleteConcurrentEmailDelete(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	e := emailOnTask(t, f, "", a)
	runActivityContenders(t, f, lockTask, e.task, deleteOp("Account", a), deleteOp("EmailMessage", e.message))
	requireBinned(t, f, map[string]string{"Task": e.task}, a)
	requireEmailBinned(t, f, e.message, e.message)
}

// The email is related to the Account too: the Account's cascade reaches
// the email before its Task, so the email delete waits on the Account.
func TestRelatedAccountDeleteConcurrentEmailDelete(t *testing.T) {
	f := newWriteFixture(t)
	a := taskAccount(t, f)
	e := logEmail(t, f, "", a)
	runActivityContenders(t, f, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE", a,
		deleteOp("Account", a), goneOK(deleteOp("EmailMessage", e.message)))
	requireBinned(t, f, map[string]string{"Task": e.task}, a)
	requireEmailBinned(t, f, e.message, a)
}

// The recipient's email is related to another Account, which its Task and
// an Event name too. The Contact delete takes that Account FOR KEY SHARE
// before the Contact (lockContactAccounts follows the email's RelatedToId),
// so it waits on the Account delete before any shared row.
func TestOtherAccountDeleteConcurrentContactDelete(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	a := taskAccount(t, f)
	e := logEmail(t, f, c, a)
	ids := lifecycleActivities(t, f, c, a)
	runActivityContenders(t, f, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE", a,
		deleteOp("Account", a), deleteOp("Contact", c))
	requireBinned(t, f, map[string]string{"Task": e.task}, a)
	requireBinned(t, f, ids, a)
	requireEmailBinned(t, f, e.message, a)
	requireBinned(t, f, map[string]string{"Contact": c}, c)
}

// The same with a Campaign, which no Contact delete lock reaches. The
// Campaign's cascade takes the email, the Event and the Task in API-name
// order; the Contact delete takes the Event before the Task and never the
// email, so it waits on the Event (held here with the cascade's earlier
// locks) without holding anything the cascade needs.
func TestRelatedCampaignDeleteConcurrentContactDelete(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	campaign := mustCreate(t, f, f.user, "Campaign", map[string]any{"Name": "Launch"})
	e := logEmail(t, f, c, campaign)
	ids := lifecycleActivities(t, f, c, campaign)
	runActivityContenders(t, f, `WITH k AS MATERIALIZED (SELECT id FROM public.campaigns WHERE tenant_id=$1 AND id=$2 FOR UPDATE),
 m AS MATERIALIZED (SELECT id FROM public.email_messages WHERE tenant_id=$1 AND related_to_id=$2 FOR UPDATE),
 v AS MATERIALIZED (SELECT id FROM public.events WHERE tenant_id=$1 AND what_id=$2 FOR UPDATE)
 SELECT (SELECT count(*) FROM k)+(SELECT count(*) FROM m)+(SELECT count(*) FROM v)`, campaign,
		deleteOp("Campaign", campaign), deleteOp("Contact", c))
	requireBinned(t, f, map[string]string{"Task": e.task}, campaign)
	requireBinned(t, f, ids, campaign)
	requireEmailBinned(t, f, e.message, campaign)
	requireBinned(t, f, map[string]string{"Contact": c}, c)
}

// A Contact delete and an EmailMessage delete of its logged email, either
// first: both take the Task before the email.
func TestContactDeleteEmailLockOrder(t *testing.T) {
	for _, contactFirst := range []bool{false, true} {
		f := newWriteFixture(t)
		c := taskContact(t, f, f.account)
		e := logEmail(t, f, c, "")
		first, second := deleteOp("EmailMessage", e.message), deleteOp("Contact", c)
		if contactFirst {
			first, second = second, first
		}
		runActivityContenders(t, f, lockTask, e.task, first, second)
		requireBinned(t, f, map[string]string{"Task": e.task}, e.message)
		requireEmailBinned(t, f, e.message, e.message)
		requireBinned(t, f, map[string]string{"Contact": c}, c)
	}
}
