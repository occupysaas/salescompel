package platform

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	soqleng "salescompel/internal/soql"
)

// listEligibility decides, for each normalized ID of object, whether the
// person is pending or skipped and why (D80-17), in the order given:
//  1. the sender can read the record, else not-found: a missing, foreign and
//     hidden record all look alike;
//  2. the sender can read its Email and it is one usable address, else
//     no-address;
//  3. not opted out, else opted-out; no EmailBouncedDate, else bounced, or
//     not-eligible when the sender can't read that field.
//
// Opt-out and bounce are read with system access in the tenant's scope, so a
// bounce hidden from the sender is still honoured but not named. Nothing is
// written, and no address leaves this function.
func listEligibility(ctx context.Context, s *Store, p Principal, object string, ids []string) ([]listRecipient, error) {
	addresses, err := listReadable(ctx, s, p, object, ids)
	if err != nil {
		return nil, err
	}
	return classifyList(ctx, s, p, object, ids, addresses)
}

func classifyList(ctx context.Context, s *Store, p Principal, object string, ids []string, addresses map[string]string) ([]listRecipient, error) {
	marks, err := listMarks(ctx, s, p, object, ids)
	if err != nil {
		return nil, err
	}
	bounceField, err := p.Catalog.Field(object, "EmailBouncedDate")
	if err != nil {
		return nil, err
	}
	bounceReadable := p.Perms.FieldRead(object, bounceField)
	out := make([]listRecipient, 0, len(ids))
	for _, id := range ids {
		address, readable := addresses[id]
		mark, exists := marks[id]
		reason := ""
		switch {
		case !readable || !exists:
			reason = listNotFound
		case mark.converted:
			reason = listNotEligible
		case !bareAddress(address):
			reason = listNoAddress
		case mark.optedOut:
			reason = listOptedOut
		case mark.bounced && bounceReadable:
			reason = listBounced
		case mark.bounced:
			reason = listNotEligible
		}
		r := listRecipient{ID: id, Status: "pending"}
		if reason != "" {
			r.Status, r.Reason = "skipped", &reason
		}
		out = append(out, r)
	}
	return out, nil
}

// listReadable maps each ID the sender can read to its Email as the sender
// reads it: "" when the field is hidden or blank. Every read runs as p
// through SOQL, so sharing and field-level security apply.
func listReadable(ctx context.Context, s *Store, p Principal, object string, ids []string) (map[string]string, error) {
	fields := "Id"
	emailField, err := p.Catalog.Field(object, "Email")
	emailReadable := err == nil && p.Perms.FieldRead(object, emailField)
	if emailReadable {
		fields += ", Email"
	}
	if !p.Perms.Object(object).Read {
		// The sender can't read the object at all: nobody is found.
		return map[string]string{}, nil
	}
	// The IDs are normalized: letters and digits only.
	res, err := s.recordTx(p).Query(ctx, "SELECT "+fields+" FROM "+object+" WHERE Id IN ('"+strings.Join(ids, "','")+"')", soqleng.Options{})
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(res.Records))
	for _, row := range res.Records {
		id, _ := row["Id"].(string)
		address := ""
		if emailReadable {
			address, _ = row["Email"].(string)
		}
		out[id] = address
	}
	return out, nil
}

// listMark is a person's opt-out and bounce, read with system access.
type listMark struct{ optedOut, bounced, converted bool }

// listMarks reads the opt-out and the bounce of each existing ID in the
// tenant's transaction, with row-level security in force and without the
// sender's sharing or field-level security (D80-17).
func listMarks(ctx context.Context, s *Store, p Principal, object string, ids []string) (map[string]listMark, error) {
	o, err := p.Catalog.Object(object)
	if err != nil {
		return nil, err
	}
	optOut, err := p.Catalog.Field(object, "HasOptedOutOfEmail")
	if err != nil {
		return nil, err
	}
	bounce, err := p.Catalog.Field(object, "EmailBouncedDate")
	if err != nil {
		return nil, err
	}
	optOutColumn, bounceColumn := pgx.Identifier{optOut.Column}.Sanitize(), pgx.Identifier{bounce.Column}.Sanitize()
	converted := "false"
	if object == "Lead" {
		converted = "is_converted"
	}
	rows, err := s.tx.Query(ctx, "SELECT id,coalesce("+optOutColumn+",false),"+bounceColumn+" IS NOT NULL,"+converted+" FROM "+o.TableSQL()+
		" WHERE tenant_id=$1 AND id=ANY($2::text[])", p.Tenant, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]listMark, len(ids))
	for rows.Next() {
		var id string
		var m listMark
		if err := rows.Scan(&id, &m.optedOut, &m.bounced, &m.converted); err != nil {
			return nil, err
		}
		out[id] = m
	}
	return out, rows.Err()
}
