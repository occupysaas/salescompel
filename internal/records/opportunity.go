package records

import (
	"context"
	"errors"
	"reflect"
	"strconv"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

func init() {
	registerHook("Opportunity", Hook{Before: opportunityBefore, After: opportunityAfter, ValidationError: opportunityValidationError})
	registerHook("OpportunityContactRole", Hook{Before: contactRoleBefore, After: contactRoleAfter})
}

// opportunityValidationError supplies D38-05's stage-specific text without
// changing shared validation or any other object's restricted picklists.
func opportunityValidationError(data map[string]any, err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Code == "INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST" && len(api.Fields) == 1 && api.Fields[0] == "StageName" {
		if stage, ok := data["StageName"].(string); ok {
			return invalidStage(stage)
		}
	}
	return err
}

func invalidStage(stage string) error {
	return fieldProblem("INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST", "Invalid or inactive stage: "+stage, "StageName")
}

func opportunityBefore(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	stage, present := data["StageName"]
	if !present {
		return nil
	}
	var closed, won bool
	var probability int
	var category string
	err := db.QueryRow(ctx, `SELECT is_closed,is_won,default_probability::int,forecast_category_name
 FROM sc_setup.opportunity_stages WHERE tenant_id=$1 AND api_name=$2 AND is_active`, p.Tenant, stage).Scan(&closed, &won, &probability, &category)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalidStage(stage.(string))
	}
	if err != nil {
		return dbError(err)
	}
	data["IsClosed"], data["IsWon"], data["ForecastCategoryName"] = closed, won, category
	if _, supplied := data["Probability"]; supplied {
		return nil
	}
	if op == "update" {
		var stored string
		if err = db.QueryRow(ctx, "SELECT stage_name FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&stored); err != nil {
			return dbError(err)
		}
		if stage == stored {
			return nil
		}
	}
	data["Probability"] = strconv.Itoa(probability)
	return nil
}

var opportunityTracked = []string{"StageName", "Amount", "Probability", "CloseDate", "ForecastCategoryName"}
var historyCategories = map[string]string{"Pipeline": "Pipeline", "Best Case": "BestCase", "Commit": "Forecast", "Closed": "Closed", "Omitted": "Omitted"}

// historyCategory rejects corrupt/unrecognized setup data instead of silently
// persisting a category outside the D38-06 snapshot encoding.
func historyCategory(category string) (string, error) {
	code, ok := historyCategories[category]
	if !ok {
		return "", problem(500, "SERVER_UNAVAILABLE", "Unknown forecast category")
	}
	return code, nil
}

func opportunityAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	changed := op == "create"
	for _, name := range opportunityTracked {
		if !reflect.DeepEqual(before[name], data[name]) {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	category, _ := data["ForecastCategoryName"].(string)
	code, err := historyCategory(category)
	if err != nil {
		return err
	}
	historyID, err := recordid.New("008")
	if err != nil {
		return dbError(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO public.opportunity_history
 (tenant_id,id,opportunity_id,stage_name,amount,probability,close_date,forecast_category,created_by_id,created_date)
 SELECT tenant_id,$3,id,stage_name,amount,probability,close_date,$4,$5,now()
 FROM public.opportunities WHERE tenant_id=$1 AND id=$2`, p.Tenant, id, historyID, code, p.User)
	return dbError(err)
}

// Serialize primary assignments on the parent, including concurrent creates.
// Task 4 can add the parent/contact access checks here before this lock.
func contactRoleBefore(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	parent, supplied := data["OpportunityId"]
	if !supplied && op == "update" {
		if err := db.QueryRow(ctx, "SELECT opportunity_id FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&parent); err != nil {
			return dbError(err)
		}
	}
	var locked string
	err := db.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, parent).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	}
	return dbError(err)
}

func contactRoleAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if data["IsPrimary"] != true {
		return nil
	}
	_, err := db.Exec(ctx, "UPDATE public.opportunity_contact_roles SET is_primary=false WHERE tenant_id=$1 AND opportunity_id=$2 AND id<>$3 AND is_primary", p.Tenant, data["OpportunityId"], id)
	return dbError(err)
}
