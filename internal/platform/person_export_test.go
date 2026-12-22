package platform

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func TestExportPersonAccountsRoundTrip(t *testing.T) {
	loadTenant := func(path string) *loadFixture {
		f := newLoadFixture(t, map[string]string{
			"Account.csv": "Id,LastName,PersonEmail,IsPersonAccount,Name\n001000000000Ac1,One,a@example.org,true,\n001000000000Ac2,,,false,Company\n",
			"Contact.csv": "Id,AccountId,LastName,IsPersonAccount\n003000000000Co2,001000000000Ac2,Two,false\n",
		})
		if err := f.s.tenantTx(f.ctx, f.p.Tenant, func(tx pgx.Tx, _ metadata.Snapshot) error {
			_, err := metadata.AddRecordTypeFieldTx(f.ctx, tx, f.p.Tenant, "Account")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := metadata.EnablePersonAccounts(f.ctx, f.s.pool, f.p.Tenant); err != nil {
			t.Fatal(err)
		}
		o := f.opts()
		o.AcceptBlockers = true
		if path != "" {
			o.Inputs = []string{path}
		}
		if r, err := f.s.Load(f.ctx, o); err != nil || r.Exit != 0 {
			t.Fatalf("load %d %v %+v", r.Exit, err, r.Report.Objects)
		}
		return f
	}
	src := loadTenant("")
	e := exportOpts(src)
	e.Extract.Objects = []string{"Account", "Contact"}
	sum, err := src.s.Export(src.ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	dst := loadTenant(sum.Path)
	for mode, f := range map[string]*loadFixture{"export": src, "load": dst} {
		exit := 0
		if mode == "export" {
			exit = 4
		} // The scoped export omits populated setup objects.
		r := checkExportReport(t, f, sum.Path, mode, exit)
		if mode == "export" {
			for _, obj := range r.Objects {
				for code := range obj.Codes {
					if code != "object-not-exported" {
						t.Fatal(obj)
					}
				}
			}
		}
		for _, name := range []string{"Account", "Contact"} {
			found := false
			for _, o := range r.Objects {
				if o.Object == name && o.InputRows == 2 && o.Matched == 2 && o.Extras == 0 {
					found = true
				}
			}
			if !found {
				t.Fatal(mode, name, r.Objects)
			}
		}
	}
}
