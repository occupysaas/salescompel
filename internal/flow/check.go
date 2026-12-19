package flow

import "encoding/json"

// Reason names one thing the runtime can't run. Element is the XML element
// kind (recordUpdates, start, ...; processType for the flow's type) and Name
// its <name>.
type Reason struct {
	Element string `json:"element"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Report is the outcome of the support check.
type Report struct {
	Supported bool     `json:"supported"`
	Reasons   []Reason `json:"reasons"`
}

// MarshalJSON writes no reasons as [], never null.
func (r Report) MarshalJSON() ([]byte, error) {
	type plain Report
	if r.Reasons == nil {
		r.Reasons = []Reason{}
	}
	return json.Marshal(plain(r))
}

const (
	CodeRuntimeMissing = "runtime-missing"
	CodeUnparseable    = "unparseable"
	msgRuntimeMissing  = "Flows don't run in SalesCompel yet"
)

// Check parses a version and says whether the runtime can run it: its type
// first, then every element in document order. It reads no records and runs
// nothing. Activation calls it every time, so a stored version becomes
// activatable once the runtime grows, without a redeploy.
func Check(content []byte) Report {
	_, report := Compile(nil, content)
	return report
}
