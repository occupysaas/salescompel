package contract

import (
	"encoding/json"
	"strings"
)

const ValidationException = "FIELD_CUSTOM_VALIDATION_EXCEPTION"

var validationMarkup = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")

// WireMessage escapes markup in validation messages while preserving the stored text.
func (e APIError) WireMessage() string {
	if e.Code == ValidationException && !e.FormulaRuntime {
		return validationMarkup.Replace(e.Message)
	}
	return e.Message
}
func (e APIError) MarshalJSON() ([]byte, error) {
	type plain APIError
	if e.Code != ValidationException && e.Code != "LIMIT_EXCEEDED" && e.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" {
		return json.Marshal(plain(e))
	}
	fields := e.Fields
	if fields == nil {
		fields = []string{}
	}
	return json.Marshal(struct {
		Code    string   `json:"errorCode"`
		Message string   `json:"message"`
		Fields  []string `json:"fields"`
	}{e.Code, e.WireMessage(), fields})
}
