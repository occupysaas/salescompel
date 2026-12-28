package metadeploy

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
)

// A registration's retrieve is generated from its row (spec "Retrieve"), so
// a Setup change shows up: the schema as deployed, byte for byte, schemaType
// OpenApi, the operations sorted by name and the other kept fields as
// stored. A component stored before Plan 105 and not yet converted (Task 14)
// has no row and is returned as stored.

// serviceContent is generate's result for an ExternalServiceRegistration.
// ok is false when the name has no row, so the stored component path runs.
func serviceContent(ctx context.Context, tx pgx.Tx, tenant string, p mdapi.FileProperties) ([]byte, bool, error) {
	st, err := extsvc.Load(ctx, tx, tenant, p.FullName)
	if err != nil || st == nil {
		return nil, false, err
	}
	return serviceNode(st).Marshal(), true, nil
}

// serviceNode writes a registration's kept fields in element name order, as
// a retrieve from Salesforce writes them. The Named Credential is written as
// namedCredential, the element documented as a name (assumed: the row keeps
// a name, never an id, so namedCredentialReference is not written).
//
// The schema is the source text as deployed. Marshal escapes what XML
// requires (&, <, >, quotes, CR and tab as character references), so parsing
// the retrieved file gives the same text back, a leading BOM included.
func serviceNode(st *extsvc.Stored) *mdapi.Node {
	n := &mdapi.Node{Name: extsvc.MetadataType}
	optional(n, "description", st.Description)
	n.Children = append(n.Children, text("label", st.Label))
	optional(n, "namedCredential", st.NamedCredential)
	ops := slices.Clone(st.Operations)
	slices.SortStableFunc(ops, func(a, b extsvc.OperationSetting) int { return strings.Compare(a.Name, b.Name) })
	for _, o := range ops {
		n.Children = append(n.Children, &mdapi.Node{Name: "operations", Children: []*mdapi.Node{
			text("active", strconv.FormatBool(o.Active)), text("name", o.Name)}})
	}
	n.Children = append(n.Children,
		text("registrationProviderType", st.ProviderType),
		text("schema", string(st.Source)),
		text("schemaType", "OpenApi"))
	for _, field := range extsvc.StoredFields {
		optional(n, field, st.StoredFields[field])
	}
	optional(n, "serviceBinding", st.ServiceBinding)
	n.Children = append(n.Children,
		text("status", st.Status),
		text("systemVersion", strconv.Itoa(st.SystemVersion)))
	// Element name order; operations keep their name order (stable).
	slices.SortStableFunc(n.Children, func(a, b *mdapi.Node) int { return strings.Compare(a.Name, b.Name) })
	return n
}
