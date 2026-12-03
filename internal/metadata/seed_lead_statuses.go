package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// LeadStatus is one immutable candidate lead status, in picklist order.
type LeadStatus struct {
	APIName, Label         string
	SortOrder              int
	IsDefault, IsConverted bool
}

// LeadStatuses returns fresh rows copied literally from the Plan 37 record.
func LeadStatuses() []LeadStatus {
	return []LeadStatus{
		{"Open", "Open", 1, true, false},
		{"Contacted", "Contacted", 2, false, false},
		{"Qualified", "Qualified", 3, false, true},
		{"Unqualified", "Unqualified", 4, false, false},
	}
}

func seedLeadStatuses(ctx context.Context, tx pgx.Tx, tenant string) error {
	for _, s := range LeadStatuses() {
		id, e := recordid.New("01L")
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO sc_setup.lead_statuses(id,tenant_id,api_name,master_label,sort_order,is_default,is_converted) VALUES($1,$2,$3,$4,$5,$6,$7)", id, tenant, s.APIName, s.Label, s.SortOrder, s.IsDefault, s.IsConverted); e != nil {
			return e
		}
	}
	return nil
}
