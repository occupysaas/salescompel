package metadata_test

import (
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	. "salescompel/internal/metadata"
	"testing"
)

func personOrg(t *testing.T, account, contact string) *pgxpool.Pool {
	t.Helper()
	p := catalogPool(t)
	seed(t, p, "people")
	if contact != "" {
		_, err := p.Exec(t.Context(), `INSERT INTO sc_sharing.object_settings(tenant_id,object_id,internal_access)
 SELECT tenant_id,id,CASE api_name WHEN 'Account' THEN $1 ELSE $2 END FROM sc_catalog.objects WHERE tenant_id='people' AND api_name IN ('Contact','Account')
 ON CONFLICT(tenant_id,object_id) DO UPDATE SET internal_access=excluded.internal_access`, account, contact)
		if err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func personTier(t *testing.T, p *pgxpool.Pool) Field {
	f, err := CreateField(t.Context(), p, "people", FieldInput{Object: "Contact", Name: "Tier__c", Label: "Tier", Type: "Text", Length: 37})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func checkTierPC(t *testing.T, p *pgxpool.Pool, f Field, want bool) {
	t.Helper()
	col := f.Column + "_pc"
	pc, err := lifecycleSnapshot(t, p, "people").Field("Account", "Tier__pc")
	if (err == nil) != want || want && pc.Column != col {
		t.Fatalf("mirror %v %v", pc, err)
	}
	var n int
	err = p.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_schema IN ('public','sc_bin') AND table_name='accounts' AND column_name=$1 AND character_maximum_length=37`, col).Scan(&n)
	if err != nil || want && n != 2 || !want && n != 0 {
		t.Fatalf("columns %d %v", n, err)
	}
}

func personTypes(t *testing.T, p *pgxpool.Pool) string {
	var ids string
	err := p.QueryRow(t.Context(), `SELECT coalesce(string_agg(id,',' ORDER BY id),'') FROM sc_setup.record_types WHERE tenant_id='people' AND sobject_type='Account'`).Scan(&ids)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestEnablePersonAccounts(t *testing.T) {
	p := personOrg(t, AccessEdit, AccessControlledByParent)
	f := personTier(t, p)
	before := lifecycleSnapshot(t, p, "people")
	if err := EnablePersonAccounts(t.Context(), p, "people"); err != nil {
		t.Fatal(err)
	}
	s := lifecycleSnapshot(t, p, "people")
	if !s.PersonAccounts || s.Revision != before.Revision+1 {
		t.Fatal(s.PersonAccounts, s.Revision)
	}
	rt, err := s.Field("Account", "RecordTypeId")
	if err != nil {
		t.Fatal(err)
	}
	err = OwnerTx(t.Context(), p, "people", func(tx pgx.Tx) error {
		var stored string
		col := pgx.Identifier{rt.Column}.Sanitize()
		return tx.QueryRow(t.Context(), `INSERT INTO accounts(tenant_id,id,name,`+col+`)
 SELECT tenant_id,'001000000000001AAA','Person',id FROM sc_setup.record_types
 WHERE tenant_id='people' AND sobject_type='Account' AND developer_name='PersonAccount'
 RETURNING `+col).Scan(&stored)
	})
	if err != nil {
		t.Fatalf("insert Account with PersonAccount record type: %v", err)
	}
	checkTierPC(t, p, f, true)
	var count int
	err = p.QueryRow(t.Context(), `SELECT count(*) FROM sc_setup.record_types r
 JOIN sc_setup.record_type_visibilities v ON v.tenant_id=r.tenant_id AND v.record_type_id=r.id
 JOIN sc_setup.profiles p ON p.tenant_id=v.tenant_id AND p.permission_set_id=v.parent_id
 WHERE r.tenant_id='people' AND r.sobject_type='Account' AND r.is_active AND v.visible AND p.name='System Administrator'
 AND (r.developer_name,r.name,r.is_person_type,v.is_default) IN (('PersonAccount','Person Account',true,false),('Business_Account','Business Account',false,true))`).Scan(&count)
	if err != nil || count != 2 {
		t.Fatal(count, err)
	}
}

func TestEnablePersonAccountsTwice(t *testing.T) {
	p := personOrg(t, "", "")
	if err := EnablePersonAccounts(t.Context(), p, "people"); err != nil {
		t.Fatal(err)
	}
	ids, rev := personTypes(t, p), lifecycleSnapshot(t, p, "people").Revision
	if err := EnablePersonAccounts(t.Context(), p, "people"); err != nil {
		t.Fatal(err)
	}
	if ids == "" || ids != personTypes(t, p) || rev != lifecycleSnapshot(t, p, "people").Revision {
		t.Fatal("changed on repeat")
	}
}

func TestEnablePersonAccountsPrivatePair(t *testing.T) {
	p := personOrg(t, AccessNone, AccessNone)
	if err := EnablePersonAccounts(t.Context(), p, "people"); err != nil {
		t.Fatal(err)
	}
}

func TestEnablePersonAccountsNeedsParentSharing(t *testing.T) {
	for _, access := range []string{AccessNone, AccessRead} {
		p := personOrg(t, AccessEdit, access)
		f := personTier(t, p)
		rev := lifecycleSnapshot(t, p, "people").Revision
		if err := EnablePersonAccounts(t.Context(), p, "people"); !errors.Is(err, ErrContactSharingNotParent) {
			t.Fatal(err)
		}
		s := lifecycleSnapshot(t, p, "people")
		if s.PersonAccounts || s.Revision != rev || personTypes(t, p) != "" {
			t.Fatal("changed on rejection")
		}
		checkTierPC(t, p, f, false)
	}
}

func TestContactCustomFieldAddsPC(t *testing.T) {
	p := personOrg(t, "", "")
	if err := EnablePersonAccounts(t.Context(), p, "people"); err != nil {
		t.Fatal(err)
	}
	f := personTier(t, p)
	checkTierPC(t, p, f, true)
	if err := DeleteField(t.Context(), p, "people", "Contact", f.Name); err != nil {
		t.Fatal(err)
	}
	checkTierPC(t, p, f, false)
}

func TestEnablePersonAccountsExistingDefault(t *testing.T) {
	p := personOrg(t, "", "")
	ctx := t.Context()
	_, err := p.Exec(ctx, `INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,created_by,modified_by)
 VALUES('people','012000000000003AAA','Account','Keep','Keep','actor','actor');
 INSERT INTO sc_setup.record_type_visibilities(tenant_id,parent_id,record_type_id,sobject_type,visible,is_default)
 SELECT tenant_id,permission_set_id,'012000000000003AAA','Account',true,true FROM sc_setup.profiles WHERE tenant_id='people' AND name='System Administrator'`)
	if err != nil {
		t.Fatal(err)
	}
	if err = EnablePersonAccounts(ctx, p, "people"); err != nil {
		t.Fatal(err)
	}
	var n, valid int
	err = p.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE v.visible AND ((r.developer_name='Keep' AND v.is_default) OR (r.developer_name='PersonAccount' AND NOT v.is_default)))
 FROM sc_setup.record_types r LEFT JOIN sc_setup.record_type_visibilities v ON v.tenant_id=r.tenant_id AND v.record_type_id=r.id WHERE r.tenant_id='people' AND r.sobject_type='Account'`).Scan(&n, &valid)
	if err != nil || n != 2 || valid != 2 {
		t.Fatal(n, valid, err)
	}
	if _, err = CreateField(ctx, p, "people", FieldInput{Object: "Account", Name: "Direct__pc", Label: "Direct", Type: "Text", Length: 12}); err == nil || err.Error() != "invalid field name, label or type" {
		t.Fatalf("Direct__pc rejection: %v", err)
	}
}

func TestEnablePersonAccountsMissingAdmin(t *testing.T) {
	p := personOrg(t, "", "")
	if _, err := p.Exec(t.Context(), `UPDATE sc_setup.profiles SET name='Renamed' WHERE tenant_id='people' AND name='System Administrator'`); err != nil {
		t.Fatal(err)
	}
	if err := EnablePersonAccounts(t.Context(), p, "people"); err == nil || err.Error() != "System Administrator profile not found" {
		t.Fatalf("missing profile error: %v", err)
	}
}

func TestEnablePersonAccountsAdoptsTypes(t *testing.T) {
	p := personOrg(t, "", "")
	ctx := t.Context()
	_, err := p.Exec(ctx, `INSERT INTO sc_setup.record_types(tenant_id,id,sobject_type,developer_name,name,is_active,created_by,modified_by)
 VALUES('people','012000000000003AAA','Account','PersonAccount','Individual',false,'actor','actor'),
 ('people','012000000000004AAA','Account','Business_Account','Company',true,'actor','actor');
 INSERT INTO sc_setup.record_type_visibilities(tenant_id,parent_id,record_type_id,sobject_type,visible,is_default)
 SELECT tenant_id,permission_set_id,'012000000000003AAA','Account',false,false FROM sc_setup.profiles WHERE tenant_id='people' AND name='System Administrator'`)
	if err != nil {
		t.Fatal(err)
	}
	ids := personTypes(t, p)
	if err = EnablePersonAccounts(ctx, p, "people"); err != nil {
		t.Fatal(err)
	}
	var n int
	err = p.QueryRow(ctx, `SELECT count(*) FROM sc_setup.record_types r JOIN sc_setup.record_type_visibilities v ON v.tenant_id=r.tenant_id AND v.record_type_id=r.id
 JOIN sc_setup.profiles p ON p.tenant_id=v.tenant_id AND p.permission_set_id=v.parent_id
 WHERE r.tenant_id='people' AND p.name='System Administrator' AND v.visible AND r.is_active AND r.is_person_type=(r.developer_name='PersonAccount')`).Scan(&n)
	if err != nil || n != 2 || ids != personTypes(t, p) {
		t.Fatal(n, err)
	}
}
