package flow

// Reason names one thing the runtime can't run. Element is the XML element
// kind (recordUpdates, start, ...; processType for the flow's type) and Name
// its <name>.
type Reason struct{ Element, Name, Code, Message string }

// Report is the outcome of the support check.
type Report struct {
	Supported bool
	Reasons   []Reason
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
	p, err := Parse(content)
	if err != nil {
		return Report{Reasons: []Reason{{Code: CodeUnparseable, Message: "The flow file can't be read: " + err.Error()}}}
	}
	var reasons []Reason
	if !SupportsType(p.ProcessType, p.TriggerType) {
		name := p.ProcessType
		if p.TriggerType != "" {
			name += "/" + p.TriggerType
		}
		reasons = append(reasons, Reason{Element: "processType", Name: name, Code: CodeRuntimeMissing, Message: msgRuntimeMissing})
	}
	for _, e := range p.Elements {
		if !Supports(e.Kind) {
			reasons = append(reasons, Reason{Element: e.Kind, Name: e.Name, Code: CodeRuntimeMissing, Message: msgRuntimeMissing})
		}
	}
	return Report{Supported: len(reasons) == 0, Reasons: reasons}
}
