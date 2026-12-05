package migration

import (
	"context"
	"testing"
)

func TestLeadsDeleteConvertedTargets(t *testing.T) {
	ctx := context.Background()
	p := testPool(t)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO tenants(id) VALUES('converted-delete')`,
		`INSERT INTO public.accounts(tenant_id,id,name) VALUES('converted-delete','001000000000001AAA','Example')`,
		`INSERT INTO public.contacts(tenant_id,id,last_name,account_id) VALUES('converted-delete','003000000000001AAA','Turner','001000000000001AAA')`,
		`INSERT INTO public.opportunities(tenant_id,id,name,stage_name,close_date,account_id) VALUES('converted-delete','006000000000001AAA','Example','Qualify','2030-12-31','001000000000001AAA')`,
		`INSERT INTO public.leads(tenant_id,id,last_name,company,is_converted,converted_account_id,converted_contact_id,converted_opportunity_id) VALUES('converted-delete','00Q000000000001EAA','Turner','Example',true,'001000000000001AAA','003000000000001AAA','006000000000001AAA')`,
		`DELETE FROM public.opportunities WHERE tenant_id='converted-delete'`,
		`DELETE FROM public.contacts WHERE tenant_id='converted-delete'`,
		`DELETE FROM public.accounts WHERE tenant_id='converted-delete'`,
	}
	for _, sql := range statements {
		if _, err := p.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	var cleared bool
	if err := p.QueryRow(ctx, `SELECT converted_account_id IS NULL AND converted_contact_id IS NULL AND converted_opportunity_id IS NULL FROM public.leads WHERE tenant_id='converted-delete'`).Scan(&cleared); err != nil {
		t.Fatal(err)
	}
	if !cleared {
		t.Fatal("converted target references survived deletion")
	}
}
