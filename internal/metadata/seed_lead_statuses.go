package metadata

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/recordid"
)

// LeadStatus is a D37-01 status in display order.
type LeadStatus struct {
	APIName, Label                   string
	SortOrder                        int
	IsDefault, IsConverted, IsActive bool
}

func LeadStatuses() []LeadStatus {
	return []LeadStatus{
		{"New", "New", 1, true, false, true}, {"Contacted", "Contacted", 2, false, false, true},
		{"Nurturing", "Nurturing", 3, false, false, true}, {"Qualified", "Qualified", 4, false, true, true},
		{"Unqualified", "Unqualified", 5, false, false, true},
	}
}

func seedLeadStatuses(ctx context.Context, tx pgx.Tx, tenant string) error {
	for _, s := range LeadStatuses() {
		id, e := recordid.New("01g")
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO sc_setup.lead_statuses(id,tenant_id,api_name,master_label,sort_order,is_default,is_converted,is_active) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, tenant, s.APIName, s.Label, s.SortOrder, s.IsDefault, s.IsConverted, s.IsActive); e != nil {
			return e
		}
	}
	return nil
}

func leadStatusObject() Object {
	return Object{Name: "LeadStatus", Label: "Lead Status", PluralLabel: "Lead Statuses", Table: "lead_statuses", Prefix: "01g", Fields: []Field{
		{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}},
		setupField("ApiName", "API Name", "api_name", fieldtype.Text, 255, false, false),
		setupField("MasterLabel", "Master Label", "master_label", fieldtype.Text, 255, false, false),
		setupField("SortOrder", "Sort Order", "sort_order", fieldtype.Number, 0, false, false),
		setupField("IsDefault", "Default", "is_default", fieldtype.Checkbox, 0, false, false),
		setupField("IsConverted", "Converted", "is_converted", fieldtype.Checkbox, 0, false, false),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, false),
	}}
}
