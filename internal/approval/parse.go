package approval

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"salescompel/internal/assignment"
	"salescompel/internal/workflow"
)

type xmlCriteria struct {
	BooleanFilter string `xml:"booleanFilter"`
	Formula       string `xml:"formula"`
	Items         []struct {
		Field      string `xml:"field"`
		Operation  string `xml:"operation"`
		Value      string `xml:"value"`
		ValueField string `xml:"valueField"`
	} `xml:"criteriaItems"`
}

type xmlActions struct {
	Action []workflow.ActionRef `xml:"action"`
}

type xmlStep struct {
	AllowDelegate string     `xml:"allowDelegate"`
	Approval      xmlActions `xml:"approvalActions"`
	Assigned      *struct {
		Approver []struct {
			Name string `xml:"name"`
			Type string `xml:"type"`
		} `xml:"approver"`
		WhenMultiple string `xml:"whenMultipleApprovers"`
	} `xml:"assignedApprover"`
	Description string       `xml:"description"`
	Entry       *xmlCriteria `xml:"entryCriteria"`
	IfNotMet    string       `xml:"ifCriteriaNotMet"`
	Label       string       `xml:"label"`
	Name        string       `xml:"name"`
	Reject      *struct {
		Type string `xml:"type"`
	} `xml:"rejectBehavior"`
	Rejection xmlActions `xml:"rejectionActions"`
}

type xmlProcess struct {
	XMLName     xml.Name `xml:"ApprovalProcess"`
	Active      *string  `xml:"active"`
	AllowRecall string   `xml:"allowRecall"`
	Submitters  []struct {
		Submitter string `xml:"submitter"`
		Type      string `xml:"type"`
	} `xml:"allowedSubmitters"`
	Steps          []xmlStep    `xml:"approvalStep"`
	Description    string       `xml:"description"`
	Entry          *xmlCriteria `xml:"entryCriteria"`
	FinalApproval  xmlActions   `xml:"finalApprovalActions"`
	ApprovalLock   string       `xml:"finalApprovalRecordLock"`
	FinalRejection xmlActions   `xml:"finalRejectionActions"`
	RejectionLock  string       `xml:"finalRejectionRecordLock"`
	Initial        xmlActions   `xml:"initialSubmissionActions"`
	Label          string       `xml:"label"`
	Next           *struct {
		UseOwner string `xml:"useApproverFieldOfRecordOwner"`
		Field    string `xml:"userHierarchyField"`
	} `xml:"nextAutomatedApprover"`
	Order       string     `xml:"processOrder"`
	Recall      xmlActions `xml:"recallActions"`
	Editability string     `xml:"recordEditability"`
}

var (
	approverTypes  = set("adhoc", "user", "userHierarchyField", "relatedUserField", "queue")
	submitterTypes = set("group", "role", "user", "roleSubordinates", "roleSubordinatesInternal", "owner", "creator",
		"partnerUser", "customerPortalUser", "portalRole", "portalRoleSubordinates", "allInternalUsers")
	stepName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(_[A-Za-z0-9]+)*$`)
)

func set(values ...string) map[string]bool {
	m := map[string]bool{}
	for _, v := range values {
		m[v] = true
	}
	return m
}

// SubmitterNeedsName reports submitter types whose submitter field names
// someone; the others ignore it.
func SubmitterNeedsName(kind string) bool {
	return kind != "owner" && kind != "creator" && kind != "allInternalUsers"
}

// Parse reads the file of component fullName (Object.Name). It refuses what
// the Metadata API reference marks as required or invalid; whether the
// process can run on this org is CheckProcess's question.
func Parse(fullName string, content []byte) (Process, error) {
	object, name, ok := strings.Cut(fullName, ".")
	if !ok || object == "" || name == "" || strings.Contains(name, ".") {
		return Process{}, fmt.Errorf("the name %q is not Object.ProcessName", fullName)
	}
	var doc xmlProcess
	if err := decodeDocument(content, &doc); err != nil {
		return Process{}, err
	}
	p := Process{Object: object, Name: name, Label: strings.TrimSpace(doc.Label), Description: doc.Description, Editability: strings.TrimSpace(doc.Editability)}
	var err error
	if doc.Active == nil {
		return Process{}, fmt.Errorf("Required field is missing: active")
	}
	if p.Active, err = parseBool("active", *doc.Active); err != nil {
		return Process{}, err
	}
	if p.Label == "" {
		return Process{}, fmt.Errorf("Required field is missing: label")
	}
	if p.Editability != AdminOnly && p.Editability != AdminOrCurrentApprover {
		return Process{}, fmt.Errorf("recordEditability: %q is not AdminOnly or AdminOrCurrentApprover", doc.Editability)
	}
	if p.AllowRecall, err = parseBool("allowRecall", doc.AllowRecall); err != nil {
		return Process{}, err
	}
	if p.FinalApprovalLock, err = parseBool("finalApprovalRecordLock", doc.ApprovalLock); err != nil {
		return Process{}, err
	}
	if p.FinalRejectionLock, err = parseBool("finalRejectionRecordLock", doc.RejectionLock); err != nil {
		return Process{}, err
	}
	if o := strings.TrimSpace(doc.Order); o != "" {
		if p.Order, err = strconv.Atoi(o); err != nil {
			return Process{}, fmt.Errorf("processOrder: %q is not a number", doc.Order)
		}
	}
	if doc.Next != nil {
		p.HierarchyField = strings.TrimSpace(doc.Next.Field)
		if p.UseOwnerHierarchy, err = parseBool("useApproverFieldOfRecordOwner", doc.Next.UseOwner); err != nil {
			return Process{}, err
		}
		if p.HierarchyField == "" {
			return Process{}, fmt.Errorf("nextAutomatedApprover: Required field is missing: userHierarchyField")
		}
	}
	for _, s := range doc.Submitters {
		kind := strings.TrimSpace(s.Type)
		if !submitterTypes[kind] {
			return Process{}, fmt.Errorf("allowedSubmitters: %q is not a submitter type", s.Type)
		}
		who := strings.TrimSpace(s.Submitter)
		if SubmitterNeedsName(kind) && who == "" {
			return Process{}, fmt.Errorf("allowedSubmitters: a %s submitter needs a name", kind)
		}
		p.Submitters = append(p.Submitters, Submitter{Submitter: who, Type: kind})
	}
	if p.Entry, err = criteria("entryCriteria", doc.Entry); err != nil {
		return Process{}, err
	}
	for _, refs := range []struct {
		where string
		in    xmlActions
		out   *[]workflow.ActionRef
	}{{"initialSubmissionActions", doc.Initial, &p.Initial}, {"finalApprovalActions", doc.FinalApproval, &p.FinalApproval},
		{"finalRejectionActions", doc.FinalRejection, &p.FinalRejection}, {"recallActions", doc.Recall, &p.Recall}} {
		if *refs.out, err = actions(refs.where, refs.in); err != nil {
			return Process{}, err
		}
	}
	if len(doc.Steps) > MaxSteps {
		return Process{}, fmt.Errorf("an approval process can have at most %d steps", MaxSteps)
	}
	seen := map[string]bool{}
	for i, x := range doc.Steps {
		s, err := step(i, x)
		if err != nil {
			return Process{}, err
		}
		key := strings.ToLower(s.Name)
		if seen[key] {
			return Process{}, fmt.Errorf("approvalStep: the name %s is used twice", s.Name)
		}
		seen[key] = true
		p.Steps = append(p.Steps, s)
	}
	return p, nil
}

func step(i int, x xmlStep) (Step, error) {
	s := Step{Name: strings.TrimSpace(x.Name), Label: strings.TrimSpace(x.Label), Description: x.Description,
		IfCriteriaNotMet: strings.TrimSpace(x.IfNotMet)}
	where := fmt.Sprintf("approvalStep %d", i+1)
	var err error
	if s.Name == "" || s.Label == "" {
		return Step{}, fmt.Errorf("%s: Required field is missing: name and label", where)
	}
	if !stepName.MatchString(s.Name) {
		return Step{}, fmt.Errorf("%s: %q is not a valid step name", where, s.Name)
	}
	where = "approvalStep " + s.Name
	if s.AllowDelegate, err = parseBool(where+": allowDelegate", x.AllowDelegate); err != nil {
		return Step{}, err
	}
	if x.Assigned == nil {
		return Step{}, fmt.Errorf("%s: Required field is missing: assignedApprover", where)
	}
	if len(x.Assigned.Approver) > MaxApprovers {
		return Step{}, fmt.Errorf("%s: a step can have at most %d approvers", where, MaxApprovers)
	}
	for _, a := range x.Assigned.Approver {
		kind, name := strings.TrimSpace(a.Type), strings.TrimSpace(a.Name)
		if !approverTypes[kind] {
			return Step{}, fmt.Errorf("%s: %q is not an approver type", where, a.Type)
		}
		if kind == "adhoc" || kind == "userHierarchyField" {
			name = ""
		} else if name == "" {
			return Step{}, fmt.Errorf("%s: a %s approver needs a name", where, kind)
		}
		s.Approvers = append(s.Approvers, Approver{Name: name, Type: kind})
	}
	switch s.WhenMultiple = strings.TrimSpace(x.Assigned.WhenMultiple); s.WhenMultiple {
	case "", "Unanimous", "FirstResponse":
	default:
		return Step{}, fmt.Errorf("%s: %q is not Unanimous or FirstResponse", where, x.Assigned.WhenMultiple)
	}
	switch s.IfCriteriaNotMet {
	case "", "ApproveRecord", "GotoNextStep":
	case "RejectRecord":
		if i != 0 {
			return Step{}, fmt.Errorf("%s: RejectRecord is allowed only on the first step", where)
		}
	default:
		return Step{}, fmt.Errorf("%s: %q is not a value of ifCriteriaNotMet", where, x.IfNotMet)
	}
	if x.Reject != nil {
		s.RejectBehavior = strings.TrimSpace(x.Reject.Type)
	}
	switch {
	case i == 0 && s.RejectBehavior != "":
		return Step{}, fmt.Errorf("%s: rejectBehavior is not allowed on the first step", where)
	case i > 0 && s.RejectBehavior == "":
		return Step{}, fmt.Errorf("%s: Required field is missing: rejectBehavior", where)
	case s.RejectBehavior != "" && s.RejectBehavior != "RejectRequest" && s.RejectBehavior != "BackToPrevious":
		return Step{}, fmt.Errorf("%s: %q is not RejectRequest or BackToPrevious", where, s.RejectBehavior)
	}
	if s.Entry, err = criteria(where+": entryCriteria", x.Entry); err != nil {
		return Step{}, err
	}
	if s.ApprovalActions, err = actions(where+": approvalActions", x.Approval); err != nil {
		return Step{}, err
	}
	if s.RejectionActions, err = actions(where+": rejectionActions", x.Rejection); err != nil {
		return Step{}, err
	}
	return s, nil
}

func criteria(where string, x *xmlCriteria) (Criteria, error) {
	if x == nil {
		return Criteria{}, nil
	}
	c := Criteria{BooleanFilter: strings.TrimSpace(x.BooleanFilter), Formula: strings.TrimSpace(x.Formula)}
	for _, it := range x.Items {
		if strings.TrimSpace(it.ValueField) != "" {
			return Criteria{}, fmt.Errorf("%s: approval processes don't support valueField", where)
		}
		c.Items = append(c.Items, assignment.Criterion{Field: strings.TrimSpace(it.Field), Operation: strings.TrimSpace(it.Operation), Value: it.Value})
	}
	if c.Formula != "" && (len(c.Items) > 0 || c.BooleanFilter != "") {
		return Criteria{}, fmt.Errorf("%s: give criteria items or a formula, not both", where)
	}
	if c.BooleanFilter != "" {
		if _, err := assignment.ParseBooleanFilter(c.BooleanFilter, len(c.Items)); err != nil {
			return Criteria{}, fmt.Errorf("%s: booleanFilter: %v", where, err)
		}
	}
	return c, nil
}

func actions(where string, x xmlActions) ([]workflow.ActionRef, error) {
	var out []workflow.ActionRef
	for _, a := range x.Action {
		a.Name, a.Type = strings.TrimSpace(a.Name), strings.TrimSpace(a.Type)
		if a.Name == "" || a.Type == "" {
			return nil, fmt.Errorf("%s: an action needs a name and a type", where)
		}
		out = append(out, a)
	}
	return out, nil
}

func parseBool(field, v string) (bool, error) {
	switch strings.TrimSpace(v) {
	case "", "false", "0":
		return false, nil
	case "true", "1":
		return true, nil
	}
	return false, fmt.Errorf("%s: %q is not true or false", field, v)
}

// decodeDocument decodes exactly one XML root.
func decodeDocument(content []byte, dst any) error {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(content, []byte{0xef, 0xbb, 0xbf})))
	found := false
	for {
		tok, err := dec.Token()
		if err == io.EOF && found {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if found {
				return fmt.Errorf("unexpected second XML root %q", t.Name.Local)
			}
			if t.Name.Local != "ApprovalProcess" {
				return fmt.Errorf("expected an ApprovalProcess root, not %q", t.Name.Local)
			}
			if err = dec.DecodeElement(dst, &t); err != nil {
				return err
			}
			found = true
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return fmt.Errorf("unexpected text outside the ApprovalProcess root")
			}
		}
	}
}
