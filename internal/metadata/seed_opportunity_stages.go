package metadata

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// Stage is one immutable D38-01 candidate stage, in sales-process order.
type Stage struct {
	APIName, Label                string
	SortOrder, DefaultProbability int
	IsClosed, IsWon               bool
	ForecastCategoryName          string
}

// OpportunityStages returns fresh rows copied literally from D38-01.
func OpportunityStages() []Stage {
	return []Stage{
		{"Prospecting", "Prospecting", 1, 10, false, false, "Pipeline"},
		{"Qualification", "Qualification", 2, 10, false, false, "Pipeline"},
		{"Needs Analysis", "Needs Analysis", 3, 20, false, false, "Pipeline"},
		{"Value Proposition", "Value Proposition", 4, 50, false, false, "Pipeline"},
		{"ID Decision Makers", "ID Decision Makers", 5, 60, false, false, "Pipeline"},
		{"Perception Analysis", "Perception Analysis", 6, 70, false, false, "Best Case"},
		{"Proposal/Price Quote", "Proposal/Price Quote", 7, 75, false, false, "Best Case"},
		{"Negotiation/Review", "Negotiation/Review", 8, 90, false, false, "Commit"},
		{"Closed Won", "Closed Won", 9, 100, true, true, "Closed"},
		{"Closed Lost", "Closed Lost", 10, 0, true, false, "Omitted"},
	}
}

func seedOpportunityStages(ctx context.Context, tx pgx.Tx, tenant string) error {
	for _, s := range OpportunityStages() {
		id, e := recordid.New("01J")
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO sc_setup.opportunity_stages(id,tenant_id,api_name,master_label,sort_order,default_probability,is_closed,is_won,forecast_category_name,is_active) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,true)", id, tenant, s.APIName, s.Label, s.SortOrder, s.DefaultProbability, s.IsClosed, s.IsWon, s.ForecastCategoryName); e != nil {
			return e
		}
	}
	return nil
}
