package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"salescompel/internal/jsonstrict"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

type leadConvertBody struct {
	ConvertedStatus        string `json:"convertedStatus"`
	AccountID              string `json:"accountId"`
	ContactID              string `json:"contactId"`
	OpportunityName        string `json:"opportunityName"`
	OwnerID                string `json:"ownerId"`
	DoNotCreateOpportunity bool   `json:"doNotCreateOpportunity"`
	OverwriteLeadSource    bool   `json:"overwriteLeadSource"`
}

func decodeLeadConvert(r *http.Request) (leadConvertBody, error) {
	var body leadConvertBody
	raw, err := io.ReadAll(r.Body)
	var members map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &members) != nil || members == nil {
		return body, invalid("JSON_PARSER_ERROR", "Expected a JSON object")
	}
	// encoding/json silently accepts null for scalar fields.
	for _, value := range members {
		if bytes.Equal(value, []byte("null")) {
			return body, invalid("JSON_PARSER_ERROR", "Invalid JSON value")
		}
	}
	if err = jsonstrict.Decode(raw, &body); err != nil {
		return body, invalid("JSON_PARSER_ERROR", err.Error())
	}
	return body, nil
}

func serveLeadConvert(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, id string) {
	if !p.Perms.System().ConvertLeads {
		writeError(w, problem(403, "INSUFFICIENT_ACCESS", "You don't have permission to convert leads."))
		return
	}
	if _, err := recordid.Normalize("00Q", id); err != nil {
		writeError(w, problem(404, "NOT_FOUND", "Lead not found"))
		return
	}
	if !method(w, r, "POST") {
		return
	}
	body, err := decodeLeadConvert(r)
	if err != nil {
		writeError(w, err)
		return
	}
	req := records.ConvertRequest{
		LeadID:                 id,
		ConvertedStatus:        body.ConvertedStatus,
		AccountID:              body.AccountID,
		ContactID:              body.ContactID,
		OpportunityName:        body.OpportunityName,
		OwnerID:                body.OwnerID,
		DoNotCreateOpportunity: body.DoNotCreateOpportunity,
		OverwriteLeadSource:    body.OverwriteLeadSource,
	}
	var result records.ConvertResult
	err = s.within(ctx, p, func(s *Store, p Principal) error {
		var err error
		result, err = s.recordTx(p).ConvertLead(ctx, req)
		return err
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"leadId": result.LeadID, "accountId": result.AccountID, "contactId": result.ContactID, "opportunityId": result.OpportunityID})
}

// Candidate capability discovery; conversion still authorizes every write.
func serveLeadPermissions(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request) {
	if !method(w, r, "GET") {
		return
	}
	var allowed bool
	err := s.within(ctx, p, func(s *Store, p Principal) error {
		allowed = p.Perms.System().ConvertLeads
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"convertLeads": allowed})
}
