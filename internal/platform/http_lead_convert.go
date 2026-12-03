package platform

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"salescompel/internal/records"
)

// serveConvertLead is the candidate route for lead conversion. Salesforce
// documents conversion only as a SOAP call, which the candidate does not have
// (G37-01); the argument and result names are the documented ones.
func serveConvertLead(s *Store, p Principal, w http.ResponseWriter, r *http.Request, id string, now time.Time) {
	if !method(w, r, "POST") {
		return
	}
	data, err := uniqueBody(r)
	if err != nil {
		writeError(w, err)
		return
	}
	in, err := convertArguments(data)
	if err != nil {
		writeError(w, err)
		return
	}
	in.LeadID = id
	out, err := s.ConvertLead(r.Context(), p, in, now)
	if err != nil {
		writeError(w, err)
		return
	}
	var opportunity any
	if out.OpportunityID != "" {
		opportunity = out.OpportunityID
	}
	writeJSON(w, 200, map[string]any{"leadId": out.LeadID, "accountId": out.AccountID, "contactId": out.ContactID, "opportunityId": opportunity, "success": true, "errors": []any{}})
}

// maxConvertArguments is the number of arguments convertArguments knows.
const maxConvertArguments = 8

// uniqueBody decodes a JSON object like body, but refuses a name that appears
// twice, also in another case. A conversion can't be undone, so the route never
// picks one of two values. More names than arguments exist are refused before
// comparing them all.
func uniqueBody(r *http.Request) (map[string]any, error) {
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil, invalid("JSON_PARSER_ERROR", "Expected a JSON object")
	}
	data := map[string]any{}
	for dec.More() {
		token, err := dec.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil, invalid("JSON_PARSER_ERROR", "Invalid JSON member")
		}
		if len(data) == maxConvertArguments {
			return nil, invalid("JSON_PARSER_ERROR", "Too many arguments")
		}
		for previous := range data {
			if strings.EqualFold(previous, name) {
				return nil, invalid("JSON_PARSER_ERROR", "Duplicate argument: "+name)
			}
		}
		var value any
		if err = dec.Decode(&value); err != nil {
			return nil, invalid("JSON_PARSER_ERROR", "Invalid JSON value")
		}
		data[name] = value
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, invalid("JSON_PARSER_ERROR", "Invalid JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, invalid("JSON_PARSER_ERROR", "Unexpected trailing JSON")
	}
	return data, nil
}

// convertArguments reads the arguments. null means absent. An argument the
// candidate does not support is refused instead of ignored, and so is an empty
// ID, which would otherwise create a record the caller meant to name. Of several
// faults the first by name is reported, so equal requests get equal answers.
func convertArguments(data map[string]any) (records.LeadConvert, error) {
	var in records.LeadConvert
	texts := map[string]*string{"convertedStatus": &in.ConvertedStatus, "accountId": &in.AccountID, "contactId": &in.ContactID,
		"opportunityId": &in.OpportunityID, "opportunityName": &in.OpportunityName, "ownerId": &in.OwnerID}
	flags := map[string]*bool{"doNotCreateOpportunity": &in.DoNotCreateOpportunity, "overwriteLeadSource": &in.OverwriteLeadSource}
	for _, name := range slices.Sorted(maps.Keys(data)) {
		value := data[name]
		text, isText := texts[name]
		flag, isFlag := flags[name]
		ok := isText || isFlag
		if value != nil {
			switch v := value.(type) {
			case string:
				if ok = isText; ok {
					*text = v
				}
			case bool:
				if ok = isFlag; ok {
					*flag = v
				}
			default:
				ok = false
			}
		}
		if !ok {
			return in, invalid("JSON_PARSER_ERROR", "Unknown argument or wrong type: "+name)
		}
		if value == "" && strings.HasSuffix(name, "Id") {
			return in, fieldProblem("MALFORMED_ID", "Empty ID in "+name, name)
		}
	}
	return in, nil
}
