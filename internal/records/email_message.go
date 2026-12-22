package records

import (
	"context"
	"slices"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
)

// EmailMessage and EmailMessageRelation writes and deletes (Plan 52, spec
// "EmailMessage writes and cascades", D52-15 and D52-16).
//
// Lock order: a Task before the EmailMessages naming it, as every delete
// whose set holds a Task takes them (cascadeSet, then restoreLinks and the
// ActivityId foreign key). The EmailMessage delete takes its RelatedTo
// record, then its Task, then itself. The Contact or Lead delete takes the
// person's Events, then Tasks, and no email.

// emailDraft is the Draft status (D52-18).
const emailDraft = "5"

// sentAttachmentsKey marks the context of a logged send's EmailMessage
// create that carried files.
type sentAttachmentsKey struct{}

// WithSentAttachments marks ctx so that the one EmailMessage created with it
// stores HasAttachment true (D79-13). Only the emailSimple log sets it.
// HasAttachment stays not createable, so no API create can set it.
func WithSentAttachments(ctx context.Context) context.Context {
	return context.WithValue(ctx, sentAttachmentsKey{}, new(atomic.Bool))
}

// takeSentAttachments uses ctx's mark: true for the first EmailMessage
// create that sees it, false after, so an EmailMessage that automation
// creates inside the marked create (an after-save flow) never inherits it.
func takeSentAttachments(ctx context.Context) bool {
	mark, _ := ctx.Value(sentAttachmentsKey{}).(*atomic.Bool)
	return mark != nil && mark.CompareAndSwap(false, true)
}

// emailMessageBefore defaults Status to Draft and makes the caller the
// storage-only owner on create; on update it refuses a message whose stored
// status isn't Draft. A data load may write any status. A create marked by
// WithSentAttachments sets has_attachment (D79-13); nothing else does.
func emailMessageBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	if op == "create" {
		if data["Status"] == nil {
			data["Status"] = emailDraft
		}
		owner, err := defaultOwner(ctx, db, p)
		if err != nil {
			return err
		}
		extra["owner_id"] = userValue(owner)
		if takeSentAttachments(ctx) {
			extra["has_attachment"] = true
		}
		return nil
	}
	if p.Load {
		return nil
	}
	var status string
	if err := db.QueryRow(ctx, "SELECT status FROM public.email_messages WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id).Scan(&status); err != nil {
		return dbError(err)
	}
	if status != emailDraft {
		return invalid("INSUFFICIENT_ACCESS_OR_READONLY", "Can only be updated in the draft state")
	}
	return nil
}

// emailRelationBefore sets the read-only RelationObjectType from RelationId.
func emailRelationBefore(_ context.Context, _ database, p Principal, op, _ string, data, _ map[string]any) error {
	relation, sent := data["RelationId"]
	if op != "create" && !sent {
		return nil
	}
	data["RelationObjectType"] = nil
	if id, _ := relation.(string); id != "" {
		f, err := p.Catalog.Field("EmailMessageRelation", "RelationId")
		if err != nil {
			return err
		}
		if o, ok := p.Catalog.ReferenceTarget(f, id); ok {
			data["RelationObjectType"] = o.Name
		}
	}
	return nil
}

// emailMessageDelete bins the message's Task with it once the message is
// gone (D52-15). A Task that another email also names stays. It takes its
// RelatedTo record FOR KEY SHARE first: a RelatedTo delete's cascade locks
// that record, then the email, then (same level, API-name order) the Task,
// so the two serialize on the record before either takes the Task. Then the
// Task, then the message. A Task deleted meanwhile leaves ActivityId null; a
// link that changed otherwise answers 409, as Plan 40 does for activities.
func emailMessageDelete(ctx context.Context, db database, p Principal, id string) (func() error, error) {
	var task, related *string
	if err := db.QueryRow(ctx, "SELECT activity_id,related_to_id FROM public.email_messages WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&task, &related); err != nil {
		return nil, dbError(err)
	}
	if err := lockRelatedTo(ctx, db, p, related); err != nil {
		return nil, err
	}
	if task != nil {
		if _, err := db.Exec(ctx, "SELECT id FROM public.tasks WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, *task); err != nil {
			return nil, dbError(err)
		}
	}
	var nowTask, nowRelated *string
	if err := db.QueryRow(ctx, "SELECT activity_id,related_to_id FROM public.email_messages WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&nowTask, &nowRelated); err != nil {
		return nil, dbError(err)
	}
	if nowTask != nil && (task == nil || *nowTask != *task) || !samePtr(related, nowRelated) {
		return nil, &APIError{Status: 409, Code: "UNABLE_TO_LOCK_ROW", Message: "Email references changed concurrently. Retry the delete."}
	}
	if nowTask == nil {
		return nil, nil
	}
	var shared bool
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM public.email_messages WHERE tenant_id=$1 AND activity_id=$2 AND id<>$3)", p.Tenant, *nowTask, id).Scan(&shared); err != nil || shared {
		return nil, dbError(err)
	}
	return func() error { return binAlong(ctx, db, p, id, "Task", []string{*nowTask}) }, nil
}

// lockRelatedTo takes an email's RelatedTo record, if any, FOR KEY SHARE. A
// delete of that record locks it before the email and the email's other
// records, so taking it before those waits for the delete instead of
// deadlocking with it.
func lockRelatedTo(ctx context.Context, db database, p Principal, related *string) error {
	if related == nil {
		return nil
	}
	f, err := p.Catalog.Field("EmailMessage", "RelatedToId")
	if err != nil {
		return err
	}
	o, ok := p.Catalog.ReferenceTarget(f, *related)
	if !ok {
		return nil
	}
	_, err = db.Exec(ctx, "SELECT id FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE", p.Tenant, *related)
	return dbError(err)
}

func samePtr(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// isEmailTask reports which of the Task ids an EmailMessage's ActivityId
// names.
func isEmailTask(ctx context.Context, db database, tenant string, ids []string) (map[string]bool, error) {
	rows, err := db.Query(ctx, "SELECT DISTINCT activity_id FROM public.email_messages WHERE tenant_id=$1 AND activity_id=ANY($2)", tenant, ids)
	if err != nil {
		return nil, dbError(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, dbError(err)
	}
	out := make(map[string]bool, len(found))
	for _, id := range found {
		out[id] = true
	}
	return out, nil
}

// keepEmailTasks runs in the Contact or Lead delete, after the person is
// locked: its email Tasks stay, with WhoId null, instead of the D40-10
// cascade that bins every Task of the person (D52-15). It locks the
// person's Events, then Tasks, by id FOR UPDATE, as the cascade will (Event
// before Task, the order of every cascade that also reaches them). A locked
// Task can't gain an email (the insert takes KEY SHARE on it), so the
// emails are read without a lock: a RelatedTo delete holds them before
// their Task. Undelete sets WhoId back (restore_links) and rederives the
// account (restoredTasks).
func keepEmailTasks(ctx context.Context, db database, p Principal, person string) error {
	if _, err := db.Exec(ctx, "SELECT id FROM public.events WHERE tenant_id=$1 AND who_id=$2 ORDER BY id FOR UPDATE", p.Tenant, person); err != nil {
		return dbError(err)
	}
	rows, err := db.Query(ctx, "SELECT id FROM public.tasks WHERE tenant_id=$1 AND who_id=$2 ORDER BY id FOR UPDATE", p.Tenant, person)
	if err != nil {
		return dbError(err)
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tasks) == 0 {
		return dbError(err)
	}
	email, err := isEmailTask(ctx, db, p.Tenant, tasks)
	if err != nil {
		return err
	}
	tasks = slices.DeleteFunc(tasks, func(id string) bool { return !email[id] })
	if len(tasks) == 0 {
		return nil
	}
	rows, err = db.Query(ctx, `UPDATE public.tasks SET who_id=NULL,who_count=0,
 account_id=CASE WHEN `+whatSuppliesAccount+` THEN account_id END,system_modstamp=now()
 WHERE tenant_id=$1 AND id=ANY($2) AND who_id=$3 RETURNING id`, p.Tenant, tasks, person)
	if err != nil {
		return dbError(err)
	}
	kept, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return dbError(err)
	}
	slices.Sort(kept)
	for _, id := range kept {
		clearedByHook(ctx, Link{Object: "Task", ID: id, Field: "WhoId", Value: person})
	}
	return nil
}

// clearRelationLinks clears EmailMessageRelation.RelationId on the rows that
// restoreLinks found and locked. The lookup is polymorphic with no foreign
// key, so no database action clears it (catalog SetNull).
func clearRelationLinks(ctx context.Context, db database, p Principal, links []Link) error {
	var ids []string
	for _, l := range links {
		if l.Object == "EmailMessageRelation" && l.Field == "RelationId" {
			ids = append(ids, l.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, "UPDATE public.email_message_relations SET relation_id=NULL WHERE tenant_id=$1 AND id=ANY($2)", p.Tenant, ids)
	return dbError(err)
}

// restoredTasks is the Task undelete: restored Tasks rederive their account
// (restoredActivities), and so do email Tasks whose WhoId came back as a
// restore link, from the restored Contact, unless their What supplies it.
func restoredTasks(ctx context.Context, db database, p Principal, s *restoreState) error {
	if len(s.set["Task"]) > 0 {
		if err := restoredActivities("Task")(ctx, db, p, s); err != nil {
			return err
		}
	}
	var linked []string
	for _, l := range s.links {
		if l.Object == "Task" && l.Field == "WhoId" {
			linked = append(linked, l.ID)
		}
	}
	if len(linked) == 0 {
		return nil
	}
	_, err := db.Exec(ctx, `UPDATE public.tasks t SET who_count=1,
 account_id=CASE WHEN `+whatSuppliesAccount+` THEN t.account_id ELSE (SELECT c.account_id FROM public.contacts c WHERE c.tenant_id=$1 AND c.id=t.who_id) END
 WHERE t.tenant_id=$1 AND t.id=ANY($2) AND t.who_id IS NOT NULL`, p.Tenant, linked)
	return dbError(err)
}
