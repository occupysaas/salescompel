package metadeploy

import "testing"

// TestDeployNoLookupToFlowViews: a deployed field can't reference a flow view.
func TestDeployNoLookupToFlowViews(t *testing.T) {
	for _, target := range []string{"FlowDefinitionView", "FlowVersionView"} {
		t.Run(target, func(t *testing.T) {
			f := setup(t)
			xml := "<CustomObject>" + fieldXML("Ref__c", "Lookup", "<referenceTo>"+target+"</referenceTo><relationshipName>Refs</relationshipName>") + "</CustomObject>"
			r := f.files(map[string]string{"objects/Account.object": xml, "package.xml": manifest("CustomField", "Account.Ref__c")})
			if r.Status != "Failed" || len(r.Details.ComponentFailures) != 1 {
				t.Fatal(r.Status, r.Details)
			}
			if got, want := r.Details.ComponentFailures[0].Problem, "In field: referenceTo - no CustomObject named "+target+" found"; got != want {
				t.Fatal(got)
			}
		})
	}
}

// TestDeployNoGrantsOnFlowViews: a deployed permission set stores no object or
// field permissions on a flow view; the grant on Account still lands.
func TestDeployNoGrantsOnFlowViews(t *testing.T) {
	f := setup(t)
	body := "<PermissionSet><label>Example</label>" +
		"<objectPermissions><object>FlowDefinitionView</object><allowRead>true</allowRead></objectPermissions>" +
		"<objectPermissions><object>Account</object><allowRead>true</allowRead></objectPermissions>" +
		"<fieldPermissions><field>FlowVersionView.Label</field><readable>true</readable></fieldPermissions>" +
		"</PermissionSet>"
	r := f.component("PermissionSet", "permissionsets/Example.permissionset", body)
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	var views, accounts int
	if err := f.Pool.QueryRow(f.ctx, `select
 (select count(*) from sc_setup.object_permissions where tenant_id=$1 and sobject_type in ('FlowDefinitionView','FlowVersionView'))
 + (select count(*) from sc_setup.field_permissions where tenant_id=$1 and sobject_type in ('FlowDefinitionView','FlowVersionView')),
 (select count(*) from sc_setup.object_permissions o join sc_setup.permission_sets p on p.tenant_id=o.tenant_id and p.id=o.parent_id where o.tenant_id=$1 and p.name='Example' and o.sobject_type='Account')`, f.tenant).Scan(&views, &accounts); err != nil {
		t.Fatal(err)
	}
	if views != 0 || accounts != 1 {
		t.Fatal(views, accounts)
	}
}
