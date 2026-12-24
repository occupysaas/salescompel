package migration

import (
	"slices"
	"testing"
)

// TestPersonOptOutNotNull: an install that ran 0046 kept business accounts,
// live and binned, with a blank PersonHasOptedOutOfEmail. 0054 gives them
// false, keeps a stored true, and makes the live column never blank with a
// default of false (D80-23, review of #221).
func TestPersonOptOutNotNull(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	at := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Name == "person opt-out not null" })
	if at < 0 {
		t.Fatal("no person opt-out migration in the manifest")
	}
	if err := up(ctx, p, manifest()[:at]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('optout')")
	productExec(t, p, `INSERT INTO public.accounts(tenant_id,id,name,is_person_account,person_contact_id,person_has_opted_out_of_email) VALUES
 ('optout','001000000000001AAA','Acme',false,NULL,NULL),
 ('optout','001000000000002AAA','Jo Lee',true,'003000000000002AAA',true)`)
	productExec(t, p, `INSERT INTO sc_bin.accounts(tenant_id,id,name,is_person_account,person_contact_id,deleted_date,deleted_by_id,delete_root) VALUES
 ('optout','001000000000003AAA','Beta',false,NULL,now(),'005000000000001AAA','001000000000003AAA')`)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"001000000000001AAA": "false", "001000000000002AAA": "true", "001000000000003AAA": "false"} {
		var got string
		if err := p.QueryRow(ctx, `SELECT coalesce(person_has_opted_out_of_email::text,'null') FROM (SELECT id,person_has_opted_out_of_email FROM public.accounts
 UNION ALL SELECT id,person_has_opted_out_of_email FROM sc_bin.accounts) a WHERE id=$1`, id).Scan(&got); err != nil {
			t.Fatal(id, err)
		}
		if got != want {
			t.Errorf("%s: opt-out %s, want %s", id, got, want)
		}
	}
	productExec(t, p, `INSERT INTO public.accounts(tenant_id,id,name,is_person_account) VALUES('optout','001000000000004AAA','Gamma',false)`)
	var got string
	if err := p.QueryRow(ctx, `SELECT person_has_opted_out_of_email::text FROM public.accounts WHERE id='001000000000004AAA'`).Scan(&got); err != nil || got != "false" {
		t.Fatalf("new business account: opt-out %q, %v; want false", got, err)
	}
	if _, err := p.Exec(ctx, `UPDATE public.accounts SET person_has_opted_out_of_email=NULL WHERE id='001000000000001AAA'`); err == nil {
		t.Fatal("the live opt-out took a blank")
	}
}
