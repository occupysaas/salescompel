package metadeploy

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// Outcome is what a deploy would do with one component.
type Outcome string

const (
	OutcomeApplied Outcome = "applied"
	OutcomeStored  Outcome = "stored"
	OutcomeFailed  Outcome = "failed"
)

// Checked is one component's validation result.
type Checked struct {
	Component mdapi.Component
	Outcome   Outcome
	Messages  []mdapi.DeployMessage
	// StoredElements names, for a Profile or PermissionSet, the top-level
	// elements kept in the remainder instead of applied. Sorted, unique.
	StoredElements []string
	// FlowContent and FlowTargets describe the version checked for the dry run.
	FlowContent []byte
	FlowTargets map[string]flow.Target
	// MissingVersion is the version a FlowDefinition asks for when there is none.
	MissingVersion int
	// Catalog is set for a Workflow file: the tenant catalog with the objects
	// and fields the archive adds. The dry run checks the file's rules
	// against it.
	Catalog *metadata.Snapshot
	// Workflow is set with Catalog when the file was checked: the rules the
	// deploy takes from it, with the actions they have after the deploy, the
	// tenant's stored ones included.
	Workflow *workflow.Set
	// HeldMessages is set with Workflow: the file's outbound messages that can
	// be sent but whose switch will be off (D98-04). Sorted.
	HeldMessages []string
	// UnsentMessages is set with Workflow: the file's outbound messages with a
	// field that can't be sent, so that nothing is (D98-13). Sorted.
	UnsentMessages []string
	// Credential is set for a Named or External Credential (Plan 104).
	Credential *CredentialFacts
}

// CheckResult is the result of Check.
type CheckResult struct {
	ErrorMessage string    // package-level failure (invalid ZIP, no package.xml)
	Components   []Checked // every component, children of wholly stored objects included
	// Files are the archive's files by path (Component.FileName), nil when
	// the archive could not be read. The dry run reads flow files from it.
	Files map[string][]byte
	// Catalog is the tenant catalog the dry run read; nil when the caller
	// gives none. The dry run checks assignment rules against it.
	Catalog *metadata.Snapshot
	// StoredFlows are the tenant's flows as subflow targets, by lower-case
	// name, for a result without FlowTargets. Check leaves it nil: it resolves
	// only the flows that each component calls, in FlowTargets.
	StoredFlows map[string]flow.Target
}

// Check validates zip against tenant inside tx, which the caller opened
// (read-only), as import load deploys it. It writes nothing and creates no job. Package-level failures
// go to ErrorMessage; the error is only for database failures.
func (e *Engine) Check(ctx context.Context, tx pgx.Tx, tenant, user string, zip []byte) (CheckResult, error) {
	var r CheckResult
	a, err := mdapi.ReadZip(zip, mdapi.DefaultLimits)
	if err != nil {
		r.ErrorMessage = err.Error()
		return r, nil
	}
	r.Files = a.Files
	cs, failures, invalid := Components(a)
	if invalid != "" {
		r.ErrorMessage = invalid
		stripCheckedCredentials(nil, r.Files)
		return r, nil
	}
	r.Components = []Checked{}
	for _, m := range failures {
		r.Components = append(r.Components, Checked{Component: mdapi.Component{Type: m.ComponentType, FullName: m.FullName, FileName: m.FileName}, Outcome: OutcomeFailed, Messages: []mdapi.DeployMessage{m}})
	}
	_, err = e.validateTx(ctx, tx, job{tenant: tenant, user: user, hold: true}, a, cs, details(), func(c Checked) {
		r.Components = append(r.Components, c)
	})
	if err != nil {
		return CheckResult{}, err
	}
	stripCheckedCredentials(r.Components, r.Files)
	return r, nil
}

// outcome is failed if any message failed, stored if any is the stored
// notice, otherwise applied. A formula field the engine calculates is applied,
// and so is a field whose default-value formula alone stays stored: the field
// itself is created (the dry run reports the default, DefaultStored). So is a
// standard field whose ignored default (defaultIgnoredText) is all it reports:
// the field is SalesCompel's own, not a stored definition.
func outcome(ms []mdapi.DeployMessage) Outcome {
	stored := false
	for _, m := range ms {
		if !m.Success {
			return OutcomeFailed
		}
		stored = stored || m.ProblemType == "Info" && m.Problem != liveFormulaText && m.Problem != defaultIgnoredText && !strings.HasPrefix(m.Problem, defaultStoredText+" ")
	}
	if stored {
		return OutcomeStored
	}
	return OutcomeApplied
}

func storedKey(c mdapi.Component) string { return c.Type + "/" + c.FullName }

// embedded reports the children a wholly stored object keeps inside its own
// file (validation rules, list views and so on). Split already made
// components of its custom fields and record types.
func embedded(c mdapi.Component, seen func(Checked)) {
	if c.Node == nil {
		return
	}
	kinds := make([]string, 0, len(childTags))
	for kind := range childTags {
		if kind != "CustomField" && kind != "RecordType" {
			kinds = append(kinds, kind)
		}
	}
	slices.Sort(kinds)
	for _, kind := range kinds {
		for _, n := range named(c.Node, childTags[kind]) {
			child := mdapi.Component{Type: kind, FullName: c.FullName + "." + n.Value("fullName"), FileName: c.FileName, Parent: c.FullName, Node: n}
			seen(Checked{Component: child, Outcome: OutcomeStored, Messages: info(child)})
		}
	}
}
