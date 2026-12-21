package metadata

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/recordid"
)

var ErrContactSharingNotParent = errors.New("Person accounts require Contact sharing controlled by parent or both Account and Contact private.")

func EnablePersonAccounts(ctx context.Context, p *pgxpool.Pool, tenant string) error {
	return OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error { return EnablePersonAccountsTx(ctx, tx, tenant) })
}

// EnablePersonAccountsTx permanently enables person accounts in an owner transaction.
func EnablePersonAccountsTx(ctx context.Context, tx pgx.Tx, tenant string) error {
	var on bool
	err := tx.QueryRow(ctx, "SELECT person_accounts FROM sc_catalog.settings WHERE tenant_id=$1 FOR UPDATE", tenant).Scan(&on)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("tenant is not provisioned")
	}
	if err != nil || on {
		return err
	}

	// Absent overrides follow policy.Sharing.Access.
	var accountAccess, contactAccess string
	err = tx.QueryRow(ctx, `SELECT coalesce(max(s.internal_access) FILTER (WHERE o.api_name='Account'),'Edit'),
 coalesce(max(s.internal_access) FILTER (WHERE o.api_name='Contact'),'ControlledByParent')
 FROM sc_sharing.object_settings s JOIN sc_catalog.objects o ON o.tenant_id=s.tenant_id AND o.id=s.object_id
 WHERE s.tenant_id=$1`, tenant).Scan(&accountAccess, &contactAccess)
	if err != nil {
		return err
	}
	if contactAccess != AccessControlledByParent && (accountAccess != AccessNone || contactAccess != AccessNone) {
		return ErrContactSharingNotParent
	}

	var admin string
	var hasOtherBusiness, hasBusiness bool
	err = tx.QueryRow(ctx, `SELECT permission_set_id,EXISTS(SELECT FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type='Account' AND developer_name NOT IN ('PersonAccount','Business_Account')),
 EXISTS(SELECT FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type='Account' AND developer_name='Business_Account')
 FROM sc_setup.profiles WHERE tenant_id=$1 AND name='System Administrator'`, tenant).Scan(&admin, &hasOtherBusiness, &hasBusiness)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("System Administrator profile not found")
	}
	if err != nil {
		return err
	}
	if _, err = AddRecordTypeFieldTx(ctx, tx, tenant, "Account"); err != nil {
		return err
	}
	addType := func(name, label string, person bool) error {
		id, err := recordid.New("012")
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,is_person_type,created_by,modified_by)
 VALUES($1,$2,'Account',$3,$4,$5,'system','system') ON CONFLICT(tenant_id,sobject_type,developer_name)
 DO UPDATE SET is_active=true,is_person_type=excluded.is_person_type RETURNING id`, tenant, id, name, label, person).Scan(&id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO sc_setup.record_type_visibilities(tenant_id,parent_id,record_type_id,sobject_type,visible,is_default)
 VALUES($1,$2,$3,'Account',true,$4 AND NOT EXISTS(SELECT FROM sc_setup.record_type_visibilities
 WHERE tenant_id=$1 AND parent_id=$2 AND sobject_type='Account' AND is_default))
 ON CONFLICT(tenant_id,parent_id,record_type_id) DO UPDATE SET visible=true`, tenant, admin, id, !person)
		return err
	}
	if !hasOtherBusiness || hasBusiness {
		if err = addType("Business_Account", "Business Account", false); err != nil {
			return err
		}
	}
	if err = addType(PersonRecordTypeName, "Person Account", true); err != nil {
		return err
	}

	s, err := Load(ctx, tx, tenant)
	if err != nil {
		return err
	}
	contact, err := s.Object("Contact")
	if err != nil {
		return err
	}
	account, err := s.Object("Account")
	if err != nil {
		return err
	}
	for _, f := range contact.Fields {
		if !customColumn.MatchString(f.Column) {
			continue
		}
		var typ string
		err = tx.QueryRow(ctx, `SELECT format_type(atttypid,atttypmod) FROM pg_attribute
 WHERE attrelid=$1::regclass AND attname=$2 AND NOT attisdropped`, contact.TableSQL(), f.Column).Scan(&typ)
		if err != nil {
			return err
		}
		if err = AlterRecordColumn(ctx, tx, account, ColumnOp{Kind: "add", Column: personColumn(f.Column), Type: typ}); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, "UPDATE sc_catalog.settings SET person_accounts=true WHERE tenant_id=$1", tenant); err != nil {
		return err
	}
	return BumpRevisionTx(ctx, tx, tenant)
}

func alterCustomColumn(ctx context.Context, tx pgx.Tx, s Snapshot, o Object, op ColumnOp) error {
	if err := AlterRecordColumn(ctx, tx, o, op); err != nil {
		return err
	}
	if !s.PersonAccounts || o.Name != "Contact" {
		return nil
	}
	account, err := s.Object("Account")
	if err != nil {
		return err
	}
	// Business accounts need nullable mirrors without Contact constraints.
	return AlterRecordColumn(ctx, tx, account, ColumnOp{Kind: op.Kind, Column: personColumn(op.Column), Type: op.Type})
}
