package records

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

// Write-path sharing (Plan 34, shr-11). A hidden record answers exactly as
// an unknown ID; a readable record without the needed level is
// INSUFFICIENT_ACCESS_OR_READONLY (D34-01..03).

// recordAccess reports whether the caller can read the record and whether
// they have level on it. A missing record reads as not readable. The sharing
// condition is NULL, not false, for a record without an owner (owner_id is
// nullable), so NULL counts as no access here as it does in a WHERE clause.
func recordAccess(ctx context.Context, db database, p Principal, o Object, id string, level soql.Level) (read, ok bool, err error) {
	args := []any{p.Tenant, id}
	add := func(v any) int { args = append(args, v); return len(args) }
	clause := func(l soql.Level) string {
		if c := soql.SharingClause(&p, "r", o, l, add); c != "" {
			return "COALESCE(" + c + ",FALSE)"
		}
		return "TRUE"
	}
	readSQL, levelSQL := clause(soql.LevelRead), clause(level)
	err = db.QueryRow(ctx, "SELECT "+readSQL+","+levelSQL+" FROM "+o.TableSQL()+" r WHERE r.tenant_id=$1 AND r.id=$2", args...).Scan(&read, &ok)
	if err == pgx.ErrNoRows {
		return false, false, nil
	}
	return read, ok, dbError(err)
}

// requireAccess returns the error for a write the caller can't make.
func requireAccess(ctx context.Context, db database, p Principal, o Object, id string, level soql.Level) error {
	read, ok, err := recordAccess(ctx, db, p, o, id, level)
	switch {
	case err != nil:
		return err
	case !read:
		return dbError(pgx.ErrNoRows)
	case !ok:
		return errInsufficientAccess
	}
	return nil
}

// ownerChange returns the new owner when data changes the record's owner.
func ownerChange(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any) (newOwner, oldOwner string, changed bool, err error) {
	for k, v := range data {
		if !strings.EqualFold(k, "OwnerId") {
			continue
		}
		s, _ := v.(string)
		var current *string
		if err = db.QueryRow(ctx, "SELECT owner_id FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&current); err != nil {
			return "", "", false, dbError(err)
		}
		if current != nil {
			oldOwner = *current
		}
		normalized, nerr := normalizeID(p, "User", s)
		if nerr != nil {
			return "", "", false, nil // Validate reports the bad value
		}
		return normalized, oldOwner, normalized != oldOwner, nil
	}
	return "", "", false, nil
}

// followsParent reports whether o has no owner field yet takes its write
// access from a parent record (or, for an EmailMessage, its Task or creator),
// where delete needs Edit.
func followsParent(o Object) bool {
	return policy.CampaignChild(o.Name) || o.Name == "Quote" || o.Name == "QuoteLineItem" || o.Name == "ContentDocumentLink" || metadata.IsEmailObject(o.Name)
}

// checkUpdate guards an update: Edit access, and owner-level access for a
// transfer (owner, above the owner, Modify All; D34-09).
func checkUpdate(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any) (transfer func() error, err error) {
	if followsParent(o) {
		nid, e := normalizeID(p, o.Name, id)
		if e != nil {
			return nil, dbError(pgx.ErrNoRows)
		}
		return nil, requireAccess(ctx, db, p, o, nid, soql.LevelEdit)
	}
	if !hasOwner(o) {
		return nil, nil
	}
	nid, err := normalizeID(p, o.Name, id)
	if err != nil {
		return nil, dbError(pgx.ErrNoRows)
	}
	if err = requireAccess(ctx, db, p, o, nid, soql.LevelEdit); err != nil {
		return nil, err
	}
	newOwner, oldOwner, changed, err := ownerChange(ctx, db, p, o, nid, data)
	if err != nil || !changed {
		return nil, err
	}
	if err = requireAccess(ctx, db, p, o, nid, soql.LevelDelete); err != nil {
		return nil, err
	}
	if err = followerTransfer(ctx, db, p, o, oldOwner); err != nil {
		return nil, err
	}
	return func() error { return afterTransfer(ctx, db, p, o, nid, oldOwner, newOwner) }, nil
}

// followerTransfer holds a record that follows its parent to the transfer
// rule of owned records (D34-09). For these, delete access means Edit on the
// parent, which must not let a caller take the record from its owner.
func followerTransfer(ctx context.Context, db database, p Principal, o Object, owner string) error {
	switch o.Name {
	case "Task", "Event", "Note", "Attachment":
	default:
		return nil
	}
	// A record without an owner is nobody's, also for a caller without a user.
	if (owner != "" && owner == p.User) || p.Perms.Bypass(o.Name, true) {
		return nil
	}
	var above bool
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_sharing.user_principals WHERE tenant_id=$1 AND user_id=$2 AND principal_id=$3)", p.Tenant, p.User, owner).Scan(&above); err != nil {
		return dbError(err)
	}
	if !above {
		return errInsufficientAccess
	}
	return nil
}

// afterTransfer deletes the record's manual shares and, for an Account,
// moves the old owner's Contacts under it to the new owner and deletes
// their manual shares (D34-10, D34-11).
func afterTransfer(ctx context.Context, db database, p Principal, o Object, id, oldOwner, newOwner string) error {
	if _, err := db.Exec(ctx, "DELETE FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=$2", p.Tenant, id); err != nil {
		return dbError(err)
	}
	if !strings.EqualFold(o.Name, "Account") || oldOwner == "" {
		return nil
	}
	contact, err := p.Catalog.Object("Contact")
	if err != nil {
		return nil
	}
	var moved []string
	err = db.QueryRow(ctx, `WITH moved AS (UPDATE `+contact.TableSQL()+` SET owner_id=$3,system_modstamp=now() WHERE tenant_id=$1 AND account_id=$2 AND owner_id=$4 RETURNING id),
 removed_shares AS (DELETE FROM sc_sharing.shares s USING moved WHERE s.tenant_id=$1 AND s.record_id=moved.id)
 SELECT array_agg(id) FROM moved`, p.Tenant, id, newOwner, oldOwner).Scan(&moved)
	if err != nil || len(moved) == 0 {
		return dbError(err)
	}
	// Use a fresh snapshot after the contact locks: a member insert may have
	// committed while the transfer waited for its contact.
	_, err = db.Exec(ctx, `WITH locked AS MATERIALIZED (
 SELECT id FROM public.campaign_members WHERE tenant_id=$1 AND contact_id=ANY($2) ORDER BY id FOR NO KEY UPDATE)
 UPDATE public.campaign_members m SET lead_or_contact_owner_id=$3,system_modstamp=now() FROM locked
 WHERE m.tenant_id=$1 AND m.id=locked.id`, p.Tenant, moved, newOwner)
	return dbError(err)
}

// checkDelete requires owner-level access (shr-11).
func checkDelete(ctx context.Context, db database, p Principal, o Object, id string) (string, error) {
	nid, err := normalizeID(p, o.Name, id)
	if err == nil && followsParent(o) {
		return nid, requireAccess(ctx, db, p, o, nid, soql.LevelEdit)
	}
	if err != nil || !hasOwner(o) {
		return nid, nil // removeRecord reports a malformed ID
	}
	return nid, requireAccess(ctx, db, p, o, nid, soql.LevelDelete)
}

// checkLookups refuses a lookup to a record the caller can't read, as an
// unknown ID (shr-11), so a lookup can't reveal whether a hidden ID exists.
func checkLookups(ctx context.Context, db database, p Principal, object string, data map[string]any) error {
	if systemWrite(ctx) {
		return nil // links a version's hook makes (files_hooks.go)
	}
	for k, v := range data {
		if object == "CampaignMember" && k == "LeadId" {
			if contact, _ := data["ContactId"].(string); contact != "" {
				continue
			}
		}
		s, ok := v.(string)
		if !ok || s == "" || strings.EqualFold(k, "OwnerId") {
			continue
		}
		f, err := field(p, object, k)
		if err != nil || f.Type != "reference" || len(f.ReferenceTo) == 0 {
			continue
		}
		target, found := p.Catalog.ReferenceTarget(f, s)
		if len(f.ReferenceTo) > 1 {
			// A polymorphic lookup (Plan 45): its ID's prefix names the
			// object; the row must exist and be readable.
			if err = checkPolymorphic(ctx, db, p, target, found, s); err != nil {
				return err
			}
			if !found || metadata.IsSetupObject(target.Name) {
				continue
			}
			// The parent of an activity, note, attachment or file link also
			// needs object Read, as SOQL's parent check does: without it the
			// row is hidden, whatever its sharing (F48-32). The row exists
			// here, so this answers as a hidden one and as a missing one.
			if !p.Perms.Object(target.Name).Read {
				return errUnavailableReference()
			}
		} else if !found || metadata.IsSetupObject(target.Name) {
			continue
		}
		// Owned targets keep their existing rule: record sharing only.
		// Ownerless ones (products, price books, contact roles, line items)
		// also need object Read; recordAccess applies their parent's sharing.
		read := false
		if policy.CampaignChild(object) && !p.Perms.Object(target.Name).Read {
			return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
		}
		level := soql.LevelRead
		if policy.CampaignChild(object) && k == "CampaignId" || strings.EqualFold(object, "Quote") && f.Name == "OpportunityId" || strings.EqualFold(object, "QuoteLineItem") && f.Name == "QuoteId" ||
			strings.EqualFold(object, "ContentVersion") && f.Name == "ContentDocumentId" || // a new version edits its document
			strings.EqualFold(object, "EmailMessageRelation") && f.Name == "EmailMessageId" { // a recipient edits its email
			level = soql.LevelEdit
		}
		if hasOwner(target) || p.Perms.Object(target.Name).Read {
			var granted bool
			if read, granted, err = recordAccess(ctx, db, p, target, s, level); err != nil {
				return err
			}
			if read && !granted {
				return errInsufficientAccess
			}
		}
		if !read {
			if object == "CampaignMember" {
				return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
			}
			// Missing parents keep their existing error; hidden ones match it.
			var exists bool
			if err = db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+target.TableSQL()+" WHERE tenant_id=$1 AND id=$2)", p.Tenant, s).Scan(&exists); err != nil {
				return dbError(err)
			}
			if exists {
				return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
			}
			// Before the insert's foreign key check fails and aborts the
			// transaction (D30-13).
			if deleted, err := inBin(ctx, db, p, target, s); err != nil {
				return dbError(err)
			} else if deleted {
				return entityIsDeleted(400)
			}
		}
	}
	return nil
}

// dropShares removes the manual shares of deleted records. Undelete does not
// bring them back (D30-30).
func dropShares(ctx context.Context, db database, p Principal, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, "DELETE FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=ANY($2)", p.Tenant, ids); err != nil {
		return dbError(err)
	}
	// Territory assignments go the same way (Plan 82, D82-06).
	_, err := db.Exec(ctx, "DELETE FROM sc_setup.object_territory2_associations WHERE tenant_id=$1 AND object_id=ANY($2)", p.Tenant, ids)
	return dbError(err)
}
