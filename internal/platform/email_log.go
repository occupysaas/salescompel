package platform

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"salescompel/internal/fieldtype"
	"salescompel/internal/mail"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// logEmail checks the log targets (D52-13) and writes, in Plan 40's lock
// order, the Task (D52-10) when either target is set, then the
// EmailMessage (D52-09, D52-11), then its relations (D52-12). The Task goes
// through the normal write path, so its access, Who/What and account rules
// apply. Sent files mark the EmailMessage HasAttachment and link the ones
// the sender owns to it (D79-13). It returns the EmailMessage's ID.
func (s *Store) logEmail(ctx context.Context, p Principal, in emailInput, m mail.Message, files []emailFile, now time.Time) (string, error) {
	tx := s.recordTx(p)
	recipient, _ := objectOf(p, in.RecipientID)
	if recipient == "Lead" && in.RelatedID != "" {
		return "", &actionError{"UNKNOWN_EXCEPTION", "WhatId is not available with saveAsActivity for sending emails to Leads."}
	}
	related := ""
	if in.RelatedID != "" {
		var err error
		if related, err = readableObject(ctx, tx, p, in.RelatedID); err != nil {
			return "", err
		}
		if related == "" {
			return "", &actionError{"INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id"}
		}
		what, err := p.Catalog.Field("Task", "WhatId")
		if err != nil {
			return "", err
		}
		if _, ok := p.Catalog.ReferenceTarget(what, in.RelatedID); !ok {
			return "", &actionError{"UNKNOWN_EXCEPTION", "SaveAsActivity is not allowed with whatId that is not supported as a task whatId."}
		}
	}
	email := map[string]any{
		"Subject": m.Subject, "TextBody": m.Text, "HtmlBody": nil, "Status": "3", "Incoming": false,
		"FromName": m.FromName, "FromAddress": m.FromAddress, "ValidatedFromAddress": m.FromAddress,
		"ToAddress": joinAddresses(m.To), "CcAddress": joinAddresses(m.Cc), "BccAddress": joinAddresses(m.Bcc),
		"MessageDate": fieldtype.FormatDateTime(now), "MessageIdentifier": m.MessageID, "ThreadIdentifier": m.MessageID,
	}
	email["TextBody"] = fitField(p, "EmailMessage", "TextBody", m.Text)
	if m.HTML != "" {
		email["HtmlBody"] = fitField(p, "EmailMessage", "HtmlBody", m.HTML)
	}
	if in.RecipientID != "" || in.RelatedID != "" {
		task, err := tx.Create(ctx, "Task", emailTask(p, in, m, files, now))
		if err != nil {
			return "", err
		}
		email["ActivityId"] = task
	}
	// G52-10: a What target that RelatedToId doesn't list leaves it null.
	if related != "" && slices.Contains(metadata.EmailRelatedTargets, related) {
		email["RelatedToId"] = in.RelatedID
	}
	messageCtx := ctx
	if len(files) > 0 {
		messageCtx = records.WithSentAttachments(ctx)
	}
	id, err := tx.Create(messageCtx, "EmailMessage", email)
	if err != nil {
		return "", err
	}
	if err := emailRelations(ctx, tx, p, id, in, m); err != nil {
		return "", err
	}
	if err := linkEmailFiles(ctx, tx, id, files); err != nil {
		return "", err
	}
	return id, nil
}

// emailTask is the logged Task's fields (D52-10). The send date is in the
// sender's time zone; Completed sets CompletedDateTime. The Attachment line
// names the sent files' titles (D79-13).
func emailTask(p Principal, in emailInput, m mail.Message, files []emailFile, now time.Time) map[string]any {
	zone := p.Location
	if zone == nil {
		zone = time.UTC
	}
	attached := "--none--"
	if len(files) > 0 {
		titles := make([]string, len(files))
		for i, f := range files {
			titles[i] = f.Title
		}
		attached = strings.Join(titles, ", ")
	}
	task := map[string]any{
		"Subject": "Email: " + m.Subject, "Status": "Completed", "TaskSubtype": "Email", "Priority": "Normal",
		"ActivityDate": now.In(zone).Format(time.DateOnly),
		"Description": fitField(p, "Task", "Description", "To: "+strings.Join(m.To, "; ")+"\nCC: "+strings.Join(m.Cc, "; ")+"\nBCC: "+strings.Join(m.Bcc, "; ")+
			"\nAttachment: "+attached+"\n\nSubject: "+m.Subject+"\nBody:\n"+m.Text),
	}
	if in.RecipientID != "" {
		task["WhoId"] = in.RecipientID
	}
	if in.RelatedID != "" {
		task["WhatId"] = in.RelatedID
	}
	return task
}

// emailRelations writes the From row and one row per address. The To rows
// whose address is the recipient record's email name that record.
func emailRelations(ctx context.Context, tx *records.Tx, p Principal, message string, in emailInput, m mail.Message) error {
	person := ""
	if object, _ := objectOf(p, in.RecipientID); slices.Contains(metadata.EmailRelationTargets, object) {
		row, err := tx.Read(ctx, object, in.RecipientID, "Email")
		var api *APIError
		if err != nil && !errors.As(err, &api) {
			return err
		}
		person, _ = row["Email"].(string)
	}
	create := func(kind, address, relation string) error {
		data := map[string]any{"EmailMessageId": message, "RelationType": kind, "RelationAddress": address}
		if relation != "" {
			data["RelationId"] = relation
		}
		_, err := tx.Create(ctx, "EmailMessageRelation", data)
		return err
	}
	if err := create("FromAddress", m.FromAddress, ""); err != nil {
		return err
	}
	for _, list := range []struct {
		kind      string
		addresses []string
	}{{"ToAddress", m.To}, {"CcAddress", m.Cc}, {"BccAddress", m.Bcc}} {
		for _, a := range list.addresses {
			relation := ""
			if list.kind == "ToAddress" && person != "" && strings.EqualFold(a, person) {
				relation = in.RecipientID
			}
			if err := create(list.kind, a, relation); err != nil {
				return err
			}
		}
	}
	return nil
}

// joinAddresses is an address field's value: "; "-joined, null when empty.
func joinAddresses(list []string) any {
	if len(list) == 0 {
		return nil
	}
	return strings.Join(list, "; ")
}

// objectOf names the catalog object of id's prefix, "" when none.
func objectOf(p Principal, id string) (string, bool) {
	if len(id) < 3 {
		return "", false
	}
	o, ok := p.Catalog.ObjectByPrefix(id[:3])
	return o.Name, ok
}

// readableObject names id's object when the caller can read the record, and
// returns "" for a malformed, missing, other-tenant or hidden one: they all
// answer alike, so the check tells nothing about records the caller can't
// see.
func readableObject(ctx context.Context, tx *records.Tx, p Principal, id string) (string, error) {
	object, ok := objectOf(p, id)
	if _, err := recordid.Normalize("", id); err != nil || !ok {
		return "", nil
	}
	if _, err := tx.Read(ctx, object, id, "Id"); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status < 500 {
			return "", nil
		}
		return "", err
	}
	return object, nil
}

// fitField cuts v to the length of object.field in characters, so the logged
// copy of a long email (a template holds up to 384,000) still saves; the sent
// message is whole (review of #167).
func fitField(p Principal, object, field, v string) string {
	f, err := p.Catalog.Field(object, field)
	if err != nil || f.Length <= 0 || utf8.RuneCountInString(v) <= f.Length {
		return v
	}
	return string([]rune(v)[:f.Length])
}
