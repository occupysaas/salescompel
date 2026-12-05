package records

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy/policytest"
)

type leadSourceProbe struct {
	pgx.Tx
	calls int
}
type leadSourceProbeRow struct{}

func (leadSourceProbeRow) Scan(...any) error { return errors.New("unexpected contact access") }
func (p *leadSourceProbe) QueryRow(context.Context, string, ...any) pgx.Row {
	p.calls++
	return leadSourceProbeRow{}
}

func TestConvertUnreadableLeadSourceKeepsContact(t *testing.T) {
	// Simulate the future catalog field (R16) without changing tenant schemas.
	catalog := setupSnapshot()
	for i := range catalog.Objects {
		if catalog.Objects[i].Name == "Contact" {
			catalog.Objects[i].Fields = append(catalog.Objects[i].Fields, metadata.Field{Name: "LeadSource", Column: "lead_source", Createable: true, Updateable: true, Nillable: true})
		}
	}
	db := &leadSourceProbe{}
	tx := &Tx{db: db, catalog: *catalog, principal: Principal{Catalog: catalog, Perms: policytest.Admin()}}
	// Read omits fields the caller cannot read. No key means preserve the
	// existing contact value, rather than treating the hidden value as null.
	if err := tx.overwriteContactLeadSource(context.Background(), "003000000000001AAA", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if db.calls != 0 {
		t.Fatalf("unreadable source touched contact: %d calls", db.calls)
	}
}
