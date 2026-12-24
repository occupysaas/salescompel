package records

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func dbError(err error) error { return dbErrorFor(err, "") }

// dbErrorFor maps storage failures to API errors. op is "delete" for record
// deletion, where a restricting foreign key means the record is still referenced.
func dbErrorFor(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(404, "NOT_FOUND", "Record not found")
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "23505":
			if pe.ConstraintName == "campaign_members_lead" || pe.ConstraintName == "campaign_members_contact" {
				return invalid("DUPLICATE_VALUE", "Already a campaign member.")
			}
			if pe.ConstraintName == "users_federation_identifier" { // Plan 124
				return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "This Federation ID is already in use. Use a different Federation ID.: SAML Federation ID", "FederationIdentifier")
			}
			if strings.Contains(pe.ConstraintName, "compat_key") {
				return fieldProblem("DUPLICATE_VALUE", "External ID already exists", "Compat_Key__c")
			}
			return invalid("DUPLICATE_VALUE", "Duplicate value")
		case "23503":
			if op == "delete" && strings.HasPrefix(pe.ConstraintName, "fk_") {
				return invalid("DELETE_FAILED", "Record is referenced by another record")
			}
			return invalid("INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
		case "23502", "23514":
			return invalid("REQUIRED_FIELD_MISSING", "Required value is missing")
		case "22001":
			return invalid("STRING_TOO_LONG", "Field value too long")
		case "22003":
			return invalid("NUMBER_OUTSIDE_VALID_RANGE", "Number is outside the field's valid range")
		}
	}
	return &APIError{Status: 500, Code: "SERVER_UNAVAILABLE", Message: "Storage operation failed", Cause: err}
}

// dbErrorPreserve keeps an APIError and maps any other storage failure.
func dbErrorPreserve(err error) error {
	var api *APIError
	var limit *LimitError
	if errors.As(err, &limit) || errors.As(err, &api) {
		return err
	}
	return dbError(err)
}
