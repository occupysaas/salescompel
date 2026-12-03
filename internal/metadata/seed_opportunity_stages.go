package metadata

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// Stage is one immutable D38-01 candidate stage, in sales-process order.
type Stage struct {
	APIName, Label                string
	SortOrder, DefaultProbability *int
	IsClosed, IsWon               bool
	ForecastCategoryName          string
	IsActive                      bool
}

// OpportunityStages returns fresh rows copied literally from D38-01.
func OpportunityStages() []Stage {
	stages := []Stage{
		{"Qualify", "Qualify", stageInt(1), stageInt(10), false, false, "Pipeline", true},
		{"Meet & Present", "Meet & Present", stageInt(2), stageInt(25), false, false, "Pipeline", true},
		{"Propose", "Propose", stageInt(3), stageInt(50), false, false, "Pipeline", true},
		{"Negotiate", "Negotiate", stageInt(4), stageInt(75), false, false, "Pipeline", true},
		{"Closed Won", "Closed Won", stageInt(5), stageInt(100), true, true, "Closed", true},
		{"Closed Lost", "Closed Lost", stageInt(6), stageInt(0), true, false, "Omitted", true},
	}
	for _, name := range []string{"Prospecting", "Qualification", "Needs Analysis", "Value Proposition", "Id. Decision Makers", "Perception Analysis", "Proposal/Price Quote", "Negotiation/Review"} {
		stages = append(stages, Stage{name, name, nil, nil, false, false, "Closed", false})
	}
	return stages
}

func stageInt(value int) *int { return &value }

func seedOpportunityStages(ctx context.Context, tx pgx.Tx, tenant string) error {
	for _, s := range OpportunityStages() {
		id, e := recordid.New("01J")
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO sc_setup.opportunity_stages(id,tenant_id,api_name,master_label,sort_order,default_probability,is_closed,is_won,forecast_category_name,is_active) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)", id, tenant, s.APIName, s.Label, s.SortOrder, s.DefaultProbability, s.IsClosed, s.IsWon, s.ForecastCategoryName, s.IsActive); e != nil {
			return e
		}
	}
	return nil
}
