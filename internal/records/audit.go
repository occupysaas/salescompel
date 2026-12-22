package records

import (
	"context"
	"sort"
	"strings"

	"salescompel/internal/metadata"
)

// The audit fields are set by the server (D30-05). The three timestamps use
// PostgreSQL now(), which is the transaction time: every write of one
// request, and every row it touches, carries the same instant (D30-08 keeps
// whole seconds only in the output).

// refuseAuditFields rejects data that names an audit field or IsDeleted
// (D30-06): one error, every offered name in the order given, nothing is
// written. Names are listed in sorted order because the request body is
// decoded into a map before it reaches this package. A load may supply
// modifier fields and, on insert, creator fields (loadAuditField).
func refuseAuditFields(p Principal, data map[string]any, create bool) error {
	var names []string
	for k := range data {
		if metadata.IsAuditField(k) && !(p.Load && loadAuditField(k, create)) {
			names = append(names, canonicalAuditName(k))
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	e := fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: "+strings.Join(names, ", ")+
		". Please check the security settings of this field and verify that it is read/write for your profile or permission set.", names[0])
	e.(*APIError).Fields = names
	return e
}

func canonicalAuditName(name string) string {
	for _, f := range metadata.AuditFields() {
		if strings.EqualFold(f.Name, name) {
			return f.Name
		}
	}
	return name
}

// auditUser is the user a write is attributed to: the running user, else the
// tenant's default owner (as for OwnerId).
func auditUser(ctx context.Context, db database, p Principal) (string, error) {
	return defaultOwner(ctx, db, p)
}

// userValue is NULL when the tenant has no user to attribute a write to.
func userValue(user string) any {
	if user == "" {
		return nil
	}
	return user
}

// stampCreate adds the creator columns to extra; the timestamp columns take
// their now() defaults. A user column that data supplies (load mode only;
// Validate refuses it otherwise) keeps the supplied value.
func stampCreate(user string, extra, data map[string]any) {
	if _, ok := data["CreatedById"]; !ok {
		extra["created_by_id"] = userValue(user)
	}
	if _, ok := data["LastModifiedById"]; !ok {
		extra["last_modified_by_id"] = userValue(user)
	}
}

// stampUpdate adds the last-modified user to extra and returns the SET
// clauses for the two timestamps, which move to the transaction time. A
// load-mode update writes supplied last-modified fields through the ordinary
// columns and leaves omitted ones alone, so only SystemModstamp is stamped.
func stampUpdate(p Principal, user string, extra map[string]any) []string {
	if p.Load {
		return []string{"system_modstamp=now()"}
	}
	extra["last_modified_by_id"] = userValue(user)
	return []string{"last_modified_date=now()", "system_modstamp=now()"}
}

// touchRows moves SystemModstamp of the rows to the transaction time. Server
// side writes (rollups, totals, syncs) use it; they never change
// LastModifiedDate or LastModifiedById (D30-11).
func touchRows(ctx context.Context, db database, p Principal, object string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	o, err := p.Catalog.Object(object)
	if err != nil || !metadata.Recyclable(o) {
		return err
	}
	_, err = db.Exec(ctx, "UPDATE "+o.TableSQL()+" SET system_modstamp=now() WHERE tenant_id=$1 AND id=ANY($2)", p.Tenant, ids)
	return dbError(err)
}
