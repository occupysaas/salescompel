package metadeploy

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"slices"
	"sort"
	"strings"
)

type Snapshot struct {
	metadata.Snapshot
	workflowMembers   members
	workflows         map[string]workflowPreview
	User              string
	Tx                pgx.Tx
	Files             map[string][]byte
	ruleApplySnapshot *metadata.Snapshot
	ruleExists        map[string]bool // Overrides from earlier operations in this deploy.
	whole             map[string]bool
	layouts           map[string]bool
	RecordTypes       map[string]string
	// storedElements holds, per Profile or PermissionSet (storedKey), the
	// top-level elements kept in the remainder. Only Check reads it.
	storedElements map[string][]string
	// flows holds what validate knows of each flow (lower-case name), and
	// flowDefinitions the flows whose definition this deploy carries.
	launchDeps      map[string][]string
	plans           *flowPlans
	flows           map[string]*flowState
	deployingFlows  map[string]bool
	flowDefinitions map[string]bool
	// computed holds the bundle's formula and Summary fields, keyed by lower
	// case "object.field", so a roll-up's check does not depend on order.
	computed map[string]bool
	// email holds the email folders and templates this deploy validated.
	email *emailState
	// creds holds the credentials this deploy validates or deletes, and the
	// keys that seal a legacy password (Plan 104).
	creds *credentialState
	// services holds what the deploy's External Service registrations count
	// (Plan 105).
	services *serviceState
	// holdOutbound starts new outbound messages with their switch off, and
	// turns off those whose endpoint, fields or user to send as change (D98-04).
	holdOutbound bool
}
type Step struct {
	Apply func(context.Context, pgx.Tx) (changed, created bool, err error)
}
type applier interface {
	Validate(context.Context, *Snapshot, mdapi.Component) ([]mdapi.DeployMessage, *Step)
}
type validator func(context.Context, *Snapshot, mdapi.Component) ([]mdapi.DeployMessage, *Step)

func (v validator) Validate(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	return v(ctx, s, c)
}

var appliers = map[string]applier{}

func RegisterApplier(typ string, a applier) { appliers[typ] = a }

// SwapApplier registers a and returns a function that puts the previous
// applier back. It is for tests.
func SwapApplier(typ string, a applier) (restore func()) {
	old, had := appliers[typ]
	appliers[typ] = a
	return func() {
		if had {
			appliers[typ] = old
		} else {
			delete(appliers, typ)
		}
	}
}
func init() {
	RegisterApplier("CustomObject", validator(object))
	RegisterApplier("CustomField", validator(field))
	RegisterApplier("ValidationRule", validator(validationRule))
	RegisterApplier("RecordType", validator(recordType))
	RegisterApplier("Flow", validator(flowVersion))
	RegisterApplier("FlowDefinition", validator(flowDefinition))
	RegisterApplier("AssignmentRules", validator(assignmentRules))
	for _, kind := range territoryTypes {
		RegisterApplier(kind, validator(territoryComponent))
	}
	RegisterApplier("EmailFolder", validator(emailFolder))
	RegisterApplier("EmailTemplateFolder", validator(emailFolder))
	RegisterApplier("EmailTemplate", validator(emailTemplate))
	RegisterApplier("Workflow", validator(workflowRules))
	RegisterApplier("ApprovalProcess", validator(approvalProcess))
	RegisterApplier("ExternalCredential", validator(externalCredential))
	RegisterApplier("NamedCredential", validator(namedCredential))
	RegisterApplier(externalServiceType, validator(externalService))
}
func message(c mdapi.Component) mdapi.DeployMessage {
	return mdapi.DeployMessage{FullName: c.FullName, FileName: c.FileName, ComponentType: c.Type, Success: true}
}
func failure(c mdapi.Component, text string) ([]mdapi.DeployMessage, *Step) {
	m := message(c)
	m.Success = false
	m.ProblemType = "Error"
	m.Problem = text
	return []mdapi.DeployMessage{m}, nil
}

type operation struct {
	c            mdapi.Component
	step         *Step
	index        int
	deletion     bool
	storedObject bool
	launches     string // the process whose launches apply has to check
	xml          string
	messages     []string // the outbound messages in a Workflow file
}

// Components splits a, keeps what the manifest names and orders it for
// validation. invalid is a package-level failure; failures are the split
// messages for files the manifest names.
func Components(a *mdapi.Archive) (cs []mdapi.Component, failures []mdapi.DeployMessage, invalid string) {
	cs, msgs := mdapi.Split(a)
	set := manifestMembers(a.Manifest)
	for _, typ := range a.Manifest.Types {
		if unavailableWorkflowChild(typ.Name) {
			failures = append(failures, mdapi.DeployMessage{FileName: "package.xml", ComponentType: typ.Name, ProblemType: "Error", Problem: unavailableType(typ.Name)})
		}
	}
	cs = slices.DeleteFunc(cs, func(c mdapi.Component) bool { return !set.includes(c) })
	for _, m := range msgs {
		if strings.HasPrefix(m.Problem, "The deployment package is invalid:") {
			return nil, nil, m.Problem
		}
		if set.includesFile(m) {
			failures = append(failures, m)
		}
	}
	// Credentials come before the permission sets and profiles that grant
	// their principals; an External Credential before the Named Credentials
	// that name it (Plan 104). An External Service registration comes after
	// its Named Credential and before the flows that call it (Plan 105). A
	// Workflow file comes before the flows too: they may send its outbound
	// messages (Plan 98).
	ranks := map[string]int{"CustomObject": 10, "CustomField": 20, "RecordType": 30, "Layout": 40, "ExternalCredential": 42, "NamedCredential": 44,
		"ExternalServiceRegistration": 46, "PermissionSet": 50, "Profile": 60, "Workflow": 65, "Flow": 70, "FlowDefinition": 80,
		// A template's folder comes first: it may be in the same deploy.
		"EmailFolder": 90, "EmailTemplateFolder": 90, "EmailTemplate": 100}
	rank := func(c mdapi.Component) int {
		// A roll-up comes after the other custom fields: its detail's fields
		// may be in the same bundle.
		if c.Type == "CustomField" && summaryField(c.Node) {
			return ranks["CustomField"] + 1
		}
		if n := ranks[c.Type]; n != 0 {
			return n
		}
		// Other types rank with the email folders, before the templates.
		return 90
	}
	// A definition sees the versions of the same deploy; X-n goes by n, then X.
	sort.SliceStable(cs, func(i, k int) bool {
		if cs[i].Type == "Flow" && cs[k].Type == "Flow" {
			return flowLess(cs[i], cs[k])
		}
		return rank(cs[i]) < rank(cs[k])
	})
	orderFormulaFields(cs)
	return cs, failures, ""
}
func (e *Engine) deploy(ctx context.Context, j job) (mdapi.DeployResult, bool) {
	r := mdapi.DeployResult{Done: true, Status: "Failed", Details: details(), NumberComponentsDeployed: new(int), NumberComponentsTotal: new(int), NumberComponentErrors: new(int)}
	a, err := mdapi.ReadZip(j.zip, mdapi.DefaultLimits)
	if err != nil {
		r.ErrorMessage = err.Error()
		return r, false
	}
	size, files := len(j.zip), len(a.Files)
	r.ZipSize = &size
	r.NumberFiles = &files
	r.NumberTestErrors = new(int)
	r.NumberTestsCompleted = new(int)
	r.NumberTestsTotal = new(int)
	cs, failures, invalid := Components(a)
	if invalid != "" {
		r.ErrorMessage = invalid
		return r, false
	}
	r.Details.ComponentFailures = append(r.Details.ComponentFailures, failures...)
	ops, err := e.validate(ctx, j, a, cs, r.Details)
	if err != nil {
		r.ErrorMessage = err.Error()
		return r, false
	}
	count := len(r.Details.ComponentFailures)
	*r.NumberComponentErrors = count
	*r.NumberComponentsTotal = len(ops) + count
	now := e.now()
	for i := range r.Details.ComponentSuccesses {
		r.Details.ComponentSuccesses[i].CreatedDate = &now
	}
	for i := range r.Details.ComponentFailures {
		r.Details.ComponentFailures[i].CreatedDate = &now
	}
	r.Details.ComponentSuccesses = append(r.Details.ComponentSuccesses, mdapi.DeployMessage{FullName: "package.xml", FileName: "package.xml", CreatedDate: &now, Success: true})
	if count > 0 && j.opts.RollbackOnError {
		return r, false
	}
	*r.NumberComponentsDeployed = len(ops)
	r.Status = "Succeeded"
	r.Success = count == 0
	if count > 0 {
		r.Status = "SucceededPartial"
	}
	if !j.opts.CheckOnly && len(ops) > 0 {
		err = e.apply(ctx, j, ops, &r)
		if err != nil {
			*r.NumberComponentsDeployed = 0
			r.Status = "Failed"
			r.Success = false
			r.ErrorMessage = err.Error()
			for i := range r.Details.ComponentSuccesses {
				m := &r.Details.ComponentSuccesses[i]
				m.Changed = false
				m.Created = false
				m.Deleted = false
			}
			return r, false
		}
		return r, true
	}
	return r, false
}
