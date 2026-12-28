package metadeploy

import (
	"context"
	"maps"
	"path"
	"salescompel/internal/mdapi"
	"slices"
	"strings"
)

var baseTypes = map[string][2]string{"Workflow": {"workflows", "workflow"}, "CustomObject": {"objects", "object"}, "Profile": {"profiles", "profile"}, "PermissionSet": {"permissionsets", "permissionset"}, "Layout": {"layouts", "layout"}, "CustomObjectTranslation": {"objectTranslations", "objectTranslation"}, "Translations": {"translations", "translation"}, "Flow": {"flows", "flow"}, "FlowDefinition": {"flowDefinitions", "flowDefinition"}, "AssignmentRules": {"assignmentRules", "assignmentRules"}, "DuplicateRule": {"duplicateRules", "duplicateRule"}, "MatchingRules": {"matchingRules", "matchingRule"}, "EmailTemplate": {"email", "email"}, "ApprovalProcess": {"approvalProcesses", "approvalProcess"},
	"NamedCredential": {"namedCredentials", "namedCredential"}, "ExternalCredential": {"externalCredentials", "externalCredential"},
	"ExternalServiceRegistration": {"externalServiceRegistrations", "externalServiceRegistration"},
	"Territory2Type":              {"territory2Types", "territory2Type"}, "Territory2Model": {"territory2Models", "territory2Model"}, "Territory2": {"territory2Models", "territory2"}, "Territory2Rule": {"territory2Models", "territory2Rule"}}
var childTags = map[string]string{"CustomField": "fields", "BusinessProcess": "businessProcesses", "RecordType": "recordTypes", "CompactLayout": "compactLayouts", "WebLink": "webLinks", "ValidationRule": "validationRules", "SharingReason": "sharingReasons", "ListView": "listViews", "FieldSet": "fieldSets"}

func DescribeMetadata(ctx context.Context, q Querier, tenant string) (mdapi.DescribeMetadataResult, error) {
	r := mdapi.DescribeMetadataResult{PartialSaveAllowed: true}
	types := maps.Clone(baseTypes)
	rows, err := q.Query(ctx, "select distinct on(type) type,path from sc_setup.metadata_components where tenant_id=$1 order by type,path", tenant)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, file string
		if err := rows.Scan(&kind, &file); err != nil {
			return r, err
		}
		if _, ok := types[kind]; !ok && childTags[kind] == "" {
			dir, _, _ := strings.Cut(file, "/")
			types[kind] = [2]string{dir, strings.TrimPrefix(path.Ext(file), ".")}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(types)) {
		d := types[k]
		o := mdapi.MetadataObject{XMLNameValue: k, DirectoryName: d[0], Suffix: d[1]}
		if k == "Workflow" {
			o.ChildXMLNames = slices.Sorted(maps.Keys(workflowTags))
		}
		if k == "CustomObject" {
			o.ChildXMLNames = []string{"CustomField", "BusinessProcess", "RecordType", "CompactLayout", "WebLink", "ValidationRule", "SharingReason", "ListView", "FieldSet"}
		}
		if k == "MatchingRules" {
			o.ChildXMLNames = []string{"MatchingRule"}
		}
		// Templates live in folders and each has a -meta.xml file (D79-10).
		o.InFolder, o.MetaFile = k == "EmailTemplate", k == "EmailTemplate"
		r.MetadataObjects = append(r.MetadataObjects, o)
	}
	return r, rows.Err()
}
