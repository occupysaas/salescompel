package metadeploy

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
	"strconv"
	"strings"
)

func validationRule(_ context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	obj, name, _ := strings.Cut(c.FullName, ".")
	n := c.Node
	r := validation.Rule{
		Object: obj, Name: name, Active: n.Value("active") == "true",
		Formula: n.Value("errorConditionFormula"), Message: n.Value("errorMessage"),
		Description: n.Value("description"), DisplayField: n.Value("errorDisplayField"),
	}
	if missingStandard(s, obj) {
		return keep(c)
	}
	if _, err := s.Object(obj); err != nil {
		return failure(c, "In field: object - no CustomObject named "+obj+" found")
	}
	if n.Child("active") == nil {
		return failure(c, "active is required")
	}
	if err := validation.Validate(&s.Snapshot, &r); err != nil {
		return failure(c, err.Error())
	}
	_, problems := validation.Check(&s.Snapshot, r)
	var ms []mdapi.DeployMessage
	for _, p := range problems {
		if !unsupportedRuleFeature(p.Code) {
			return failure(c, ruleProblemText(p))
		}
		m := message(c)
		m.ProblemType = "Info"
		m.Problem = p.Message
		ms = append(ms, m)
	}
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		old, err := validation.Get(ctx, tx, s.Tenant, r.FullName())
		created := errors.Is(err, pgx.ErrNoRows)
		if err != nil && !created {
			return false, false, err
		}
		old.ModifiedAt = r.ModifiedAt
		old.ModifiedBy = r.ModifiedBy
		if !created && old == r {
			return false, false, nil
		}
		if s.ruleApplySnapshot == nil {
			snap, err := metadata.LoadSnapshot(ctx, tx, s.Tenant)
			if err != nil {
				return false, false, err
			}
			s.ruleApplySnapshot = &snap
		}
		problems, err := validation.Save(ctx, tx, s.ruleApplySnapshot, s.Tenant, s.User, r)
		if err != nil {
			return false, false, err
		}
		for _, p := range problems {
			if !unsupportedRuleFeature(p.Code) {
				return false, false, errors.New(ruleProblemText(p))
			}
		}
		return true, created, nil
	}}
}
func ruleNode(r validation.Rule) *mdapi.Node {
	pairs := []string{"fullName", r.Name, "active", strconv.FormatBool(r.Active)}
	if r.Description != "" {
		pairs = append(pairs, "description", r.Description)
	}
	pairs = append(pairs, "errorConditionFormula", r.Formula)
	if r.DisplayField != "" {
		pairs = append(pairs, "errorDisplayField", r.DisplayField)
	}
	return node("validationRules", append(pairs, "errorMessage", r.Message)...)
}

// unsupported-function (including globals), unsupported-field-type (including
// formula fields), and currency-cross-object are recognized engine limitations.
func unsupportedRuleFeature(code string) bool {
	switch code {
	case formula.CodeUnsupportedFunction, formula.CodeUnsupportedFieldType, formula.CodeCurrencyCrossObject:
		return true
	default:
		return false
	}
}

func ruleProblemText(p formula.Problem) string {
	if p.Code == formula.CodePicklistUsage {
		return p.Message + ` <a href="javascript:openPopupFocusEscapePounds('https://help.salesforce.com/apex/htdoor?loc=help&target=tips_on_building_formulas.htm%23picklists_and_msps&section=Customizing&language=en_US&release=RELEASE&instance=INSTANCE', 'Help', 700, 600, 'width=700,height=600,resizable=yes,toolbar=yes,status=no,scrollbars=yes,menubar=yes,directories=no,location=no,dependant=no', false, false);">Tell me more</a>`
	}
	return p.Message
}
