package formula

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func storedFormula(object, name, source, returnType string) metadata.StoredField {
	raw, _ := json.Marshal(map[string]any{"name": name, "label": name, "type": "Formula", "formula": source, "returnType": returnType, "scale": 2})
	return metadata.StoredField{Object: object, Name: name, Label: name, Kind: "Formula", Definition: raw}
}

func liveNames(s *metadata.Snapshot, object string) []string {
	o, _ := s.Object(object)
	var out []string
	for _, f := range o.Fields {
		if f.Formula != nil {
			out = append(out, f.Name)
		}
	}
	slices.Sort(out)
	return out
}

func reasonOf(s *metadata.Snapshot, name string) (string, bool) {
	for _, sf := range s.Stored {
		if sf.Name == name {
			return sf.Reason, sf.Live
		}
	}
	return "", false
}

// Live adds the formulas the engine accepts and gives every other one a
// reason. A formula that reads a rejected formula is rejected with it.
func TestLiveFormulaFields(t *testing.T) {
	s := probeSnapshot()
	s.Stored = []metadata.StoredField{
		storedFormula("Probe__c", "Twice__c", "Num__c * 2", "Number"),
		storedFormula("Probe__c", "Four__c", "Twice__c * 2", "Number"),
		storedFormula("Probe__c", "Parent__c", "Account__r.Shout__c", "Text"),
		storedFormula("Account", "Shout__c", "UPPER(Name)", "Text"),
		storedFormula("Probe__c", "Bad__c", "Missing__c + 1", "Number"),
		storedFormula("Probe__c", "On_Bad__c", "Bad__c + 1", "Number"),
		storedFormula("Probe__c", "Wrong__c", "Num__c", "Text"),
		storedFormula("Probe__c", "Clock__c", "Num__c", "Time"),
		storedFormula("Probe__c", "Self__c", "Self__c + 1", "Number"),
		storedFormula("Probe__c", "Num__c", "1", "Number"),
		{Object: "Probe__c", Name: "Rich__c", Kind: "RichTextArea"},
	}
	Live(s)
	if got := liveNames(s, "Probe__c"); !slices.Equal(got, []string{"Four__c", "Parent__c", "Twice__c"}) {
		t.Fatal(got)
	}
	if got := liveNames(s, "Account"); !slices.Equal(got, []string{"Shout__c"}) {
		t.Fatal(got)
	}
	twice, _ := s.Field("Probe__c", "Twice__c")
	if !twice.Calculated || twice.Createable || twice.Updateable || twice.Groupable || twice.Type != "double" || twice.Scale != 2 ||
		*twice.CalculatedFormula != "Num__c * 2" || twice.Column != metadata.FormulaColumn("twice__C") || !twice.Computed() {
		t.Fatalf("%+v", twice)
	}
	for name, want := range map[string]string{
		"Bad__c": "Field Missing__c does not exist", "On_Bad__c": "not supported yet", "Wrong__c": "incompatible with expected data type",
		"Clock__c": "return type Time is not supported yet", "Self__c": "refers to itself", "Num__c": "already exists", "Rich__c": "",
	} {
		reason, live := reasonOf(s, name)
		if live || !strings.Contains(reason, want) || (want != "" && reason == "") {
			t.Errorf("%s: live %v, reason %q", name, live, reason)
		}
	}
	if _, live := reasonOf(s, "Four__c"); !live {
		t.Error("Four__c not marked live")
	}
	// A second pass over the same snapshot changes nothing.
	Live(s)
	if got := liveNames(s, "Probe__c"); !slices.Equal(got, []string{"Four__c", "Parent__c", "Twice__c"}) {
		t.Fatal("second pass", got)
	}
	// A formula over a formula field compiles to the inner formula's inputs.
	checked, problems := Compile(s, "Probe__c", "Four__c > 10", Options{Type: TBool, Blanks: BlankAsBlank, Context: ContextValidation})
	if len(problems) > 0 || !slices.ContainsFunc(checked.Reads, func(r FieldRef) bool { return r.Field.Name == "Num__c" }) {
		t.Fatal(problems, checked)
	}
	if got := ReferencingFields(s, "Probe__c", "Num__c"); !slices.Equal(got, []string{"Probe__c.Twice__c", "Probe__c.Four__c"}) {
		t.Fatal(got)
	}
	if got := ReferencingFields(s, "Account", "Name"); !slices.Equal(got, []string{"Probe__c.Parent__c", "Account.Shout__c"}) {
		t.Fatal(got)
	}
	if got := ReferencingFields(s, "Probe__c", "Twice__c"); !slices.Equal(got, []string{"Probe__c.Four__c"}) {
		t.Fatal(got)
	}
}

func TestParseFieldDefinitionXML(t *testing.T) {
	raw, _ := json.Marshal(map[string]string{"name": "F__c", "label": "Old", "type": "Formula",
		"xml": `<fields><fullName>F__c</fullName><formula>Name &amp; "x"</formula><formulaTreatBlanksAs>BlankAsBlank</formulaTreatBlanksAs><label>New</label><precision>12</precision><scale>3</scale><type>Currency</type></fields>`})
	d, err := ParseFieldDefinition(raw)
	if err != nil || d.Source != `Name & "x"` || d.ReturnType != "Currency" || d.Precision != 12 || d.Scale != 3 || d.BlankAsZero || d.Label != "New" {
		t.Fatalf("%+v %v", d, err)
	}
	f, ok := d.Field()
	if !ok || f.Type != "currency" || f.Precision != 12 || f.Formula.BlankAsZero {
		t.Fatalf("%+v", f)
	}
}
