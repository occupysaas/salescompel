package metadeploy

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

func territoryPackage(members map[string][]string) string {
	p := mdapi.Package{Version: "65.0"}
	for _, kind := range territoryTypes {
		if m := members[kind]; m != nil {
			p.Types = append(p.Types, mdapi.PackageType{Name: kind, Members: m})
		}
	}
	return string(p.Marshal())
}

func territoryFiles() map[string]string {
	doc := func(root, body string) string {
		return `<?xml version="1.0" encoding="UTF-8"?>` + "\n<" + root + ` xmlns="http://soap.sforce.com/2006/04/metadata">` + body + "</" + root + ">\n"
	}
	return map[string]string{
		"package.xml":                                territoryPackage(map[string][]string{"Territory2Type": {"Geo"}, "Territory2Model": {"FY27"}, "Territory2": {"FY27.West", "FY27.California"}, "Territory2Rule": {"FY27.*"}}),
		"territory2Types/Geo.territory2Type":         doc("Territory2Type", "<name>Geographic</name><description>By place</description><priority>3</priority>"),
		"territory2Models/FY27/FY27.territory2Model": doc("Territory2Model", "<name>Fiscal 2027</name><description>Next year</description>"),
		"territory2Models/FY27/territories/West.territory2": doc("Territory2", "<name>West</name><accountAccessLevel>Read</accountAccessLevel><opportunityAccessLevel>Read</opportunityAccessLevel><territory2Type>Geo</territory2Type>"+
			"<ruleAssociations><inherited>true</inherited><ruleName>Nevada</ruleName></ruleAssociations>"),
		"territory2Models/FY27/territories/California.territory2": doc("Territory2", "<name>California</name><accountAccessLevel>Edit</accountAccessLevel><caseAccessLevel>None</caseAccessLevel><contactAccessLevel>Edit</contactAccessLevel>"+
			"<opportunityAccessLevel>Edit</opportunityAccessLevel><parentTerritory>West</parentTerritory><territory2Type>Geo</territory2Type>"+
			"<ruleAssociations><inherited>false</inherited><ruleName>CA_Banks</ruleName></ruleAssociations>"),
		"territory2Models/FY27/rules/CA_Banks.territory2Rule": doc("Territory2Rule", "<active>true</active><booleanFilter>1 AND 2</booleanFilter><name>California banks</name><objectType>Account</objectType>"+
			"<ruleItems><field>Account.BillingState</field><operation>equals</operation><value>CA</value></ruleItems><ruleItems><field>Account.Industry</field><operation>equals</operation><value>Banking</value></ruleItems>"),
		"territory2Models/FY27/rules/Nevada.territory2Rule": doc("Territory2Rule", "<active>true</active><name>Nevada</name><objectType>Account</objectType>"+
			"<ruleItems><field>Account.NoSuchField__c</field><operation>equals</operation><value>NV</value></ruleItems>"),
	}
}

func (f fixture) territoryRows(query string, args ...any) string {
	f.t.Helper()
	tx, err := f.Pool.Begin(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err = tx.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		f.t.Fatal(err)
	}
	var out *string
	if err = tx.QueryRow(f.ctx, "select string_agg(v,' | ' order by v) from ("+query+") q(v)", append([]any{f.tenant}, args...)...).Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	if out == nil {
		return ""
	}
	return *out
}

// D82-12: a deploy writes the four territory types to the territory tables,
// in any file order, keeps the files for retrieve and leaves the model in
// Planning. A rule that can't be evaluated is stored inactive with a warning.
func TestDeployTerritories(t *testing.T) {
	f := setup(t)
	r := f.deploy(archive(t, territoryFiles()), rollbackOnError)
	if !r.Success || *r.NumberComponentsDeployed != 6 || *r.NumberComponentErrors != 0 {
		t.Fatalf("%+v", r)
	}
	var warned []string
	for _, m := range r.Details.ComponentSuccesses {
		if m.ProblemType == "Warning" {
			warned = append(warned, m.FullName+": "+m.Problem)
		}
	}
	if len(warned) != 1 || !strings.HasPrefix(warned[0], "FY27.Nevada: The rule was stored inactive: ") {
		t.Fatal(warned)
	}
	if got := f.territoryRows("select developer_name||':'||name||':'||state from sc_setup.territory2_models where tenant_id=$1"); got != "FY27:Fiscal 2027:Planning" {
		t.Fatal(got)
	}
	if got := f.territoryRows("select developer_name||':'||master_label||':'||priority from sc_setup.territory2_types where tenant_id=$1"); got != "Geo:Geographic:3" {
		t.Fatal(got)
	}
	if got := f.territoryRows(`select t.developer_name||':'||coalesce(p.developer_name,'-')||':'||t.account_access_level||':'||t.opportunity_access_level||':'||t.contact_access_level||':'||
		(select count(*) from sc_setup.groups g where g.tenant_id=t.tenant_id and g.territory2_id=t.id)
		from sc_setup.territory2 t left join sc_setup.territory2 p on p.tenant_id=t.tenant_id and p.id=t.parent_territory2_id where t.tenant_id=$1`); got != "California:West:Edit:Edit:Edit:2 | West:-:Read:Read:None:2" {
		t.Fatal(got)
	}
	if got := f.territoryRows(`select r.developer_name||':'||r.is_active||':'||coalesce(r.boolean_filter,'-')||':'||
		(select string_agg(i.field||' '||i.operation||' '||i.value,',' order by i.sort_order) from sc_setup.object_territory2_assignment_rule_items i where i.tenant_id=r.tenant_id and i.rule_id=r.id)
		from sc_setup.object_territory2_assignment_rules r where r.tenant_id=$1`); got != "CA_Banks:true:1 AND 2:Account.BillingState equals CA,Account.Industry equals Banking | Nevada:false:-:Account.NoSuchField__c equals NV" {
		t.Fatal(got)
	}
	if got := f.territoryRows(`select r.developer_name||'>'||t.developer_name||':'||a.is_inherited from sc_setup.rule_territory2_associations a
		join sc_setup.object_territory2_assignment_rules r on r.tenant_id=a.tenant_id and r.id=a.rule_id join sc_setup.territory2 t on t.tenant_id=a.tenant_id and t.id=a.territory2_id where a.tenant_id=$1`); got != "CA_Banks>California:false | Nevada>West:true" {
		t.Fatal(got)
	}
	if got := f.territoryRows("select type||':'||full_name||':'||path from sc_setup.metadata_components where tenant_id=$1 and type like 'Territory2%'"); !strings.Contains(got, "Territory2:FY27.West:territory2Models/FY27/territories/West.territory2") || strings.Count(got, " | ") != 5 {
		t.Fatal(got)
	}

	// A second deploy updates in place: one territory, new label and parent.
	files := map[string]string{
		"package.xml": territoryPackage(map[string][]string{"Territory2": {"FY27.California"}}),
		"territory2Models/FY27/territories/California.territory2": strings.Replace(strings.Replace(territoryFiles()["territory2Models/FY27/territories/California.territory2"], "<name>California</name>", "<name>Golden State</name>", 1), "<parentTerritory>West</parentTerritory>", "", 1),
	}
	if r = f.deploy(archive(t, files), rollbackOnError); !r.Success {
		t.Fatalf("%+v", r)
	}
	if got := f.territoryRows(`select t.name||':'||coalesce(t.parent_territory2_id,'-')||':'||(select string_agg(distinct g.name,',') from sc_setup.groups g where g.tenant_id=t.tenant_id and g.territory2_id=t.id)
		from sc_setup.territory2 t where t.tenant_id=$1 and t.developer_name='California'`); got != "Golden State:-:Golden State" {
		t.Fatal(got)
	}
	if got := f.territoryRows("select count(*)::text from sc_setup.territory2 where tenant_id=$1"); got != "2" {
		t.Fatal(got)
	}

	// What a file refers to must exist, in the org or in the deploy.
	for name, change := range map[string][2]string{
		"an unknown type":    {"<territory2Type>Geo</territory2Type>", "<territory2Type>Named</territory2Type>"},
		"an unknown parent":  {"<parentTerritory>West</parentTerritory>", "<parentTerritory>East</parentTerritory>"},
		"an unknown rule":    {"<ruleName>CA_Banks</ruleName>", "<ruleName>Other</ruleName>"},
		"an unknown level":   {"<accountAccessLevel>Edit</accountAccessLevel>", "<accountAccessLevel>Owner</accountAccessLevel>"},
		"itself as a parent": {"<parentTerritory>West</parentTerritory>", "<parentTerritory>California</parentTerritory>"},
	} {
		bad := map[string]string{"package.xml": files["package.xml"], "territory2Models/FY27/territories/California.territory2": strings.Replace(territoryFiles()["territory2Models/FY27/territories/California.territory2"], change[0], change[1], 1)}
		if r = f.deploy(archive(t, bad), rollbackOnError); r.Success || len(r.Details.ComponentFailures) != 1 {
			t.Fatalf("%s was accepted: %+v", name, r)
		}
	}

	// Destructive changes: the territory, then the whole model.
	gone := map[string]string{"package.xml": territoryPackage(nil), "destructiveChanges.xml": territoryPackage(map[string][]string{"Territory2": {"FY27.West"}})}
	if r = f.deploy(archive(t, gone), rollbackOnError); !r.Success {
		t.Fatalf("%+v", r)
	}
	gone["destructiveChanges.xml"] = territoryPackage(map[string][]string{"Territory2Model": {"FY27"}, "Territory2Type": {"Geo"}})
	if r = f.deploy(archive(t, gone), rollbackOnError); r.Success {
		t.Fatal("a type in use was deleted")
	}
	gone["destructiveChanges.xml"] = territoryPackage(map[string][]string{"Territory2Model": {"FY27"}})
	if r = f.deploy(archive(t, gone), rollbackOnError); !r.Success {
		t.Fatalf("%+v", r)
	}
	if got := f.territoryRows(`select (select count(*) from sc_setup.territory2 where tenant_id=$1)+(select count(*) from sc_setup.object_territory2_assignment_rules where tenant_id=$1)+
		(select count(*) from sc_setup.groups where tenant_id=$1 and territory2_id is not null)+(select count(*) from sc_setup.metadata_components where tenant_id=$1 and type in ('Territory2','Territory2Rule','Territory2Model'))||''`); got != "0" {
		t.Fatal(got)
	}
}

func TestTerritoryCommaListIsInactive(t *testing.T) {
	f := setup(t)
	files := territoryFiles()
	path := "territory2Models/FY27/rules/CA_Banks.territory2Rule"
	files[path] = strings.Replace(files[path], ">CA<", ">CA,NV<", 1)
	r := f.deploy(archive(t, files), rollbackOnError)
	if !r.Success {
		t.Fatal(r)
	}
	if got := f.territoryRows("select is_active::text from sc_setup.object_territory2_assignment_rules where tenant_id=$1 and developer_name='CA_Banks'"); got != "false" {
		t.Fatalf("comma list active: %q", got)
	}
	for _, m := range r.Details.ComponentSuccesses {
		if m.FullName == "FY27.CA_Banks" && m.ProblemType == "Warning" && strings.Contains(m.Problem, "comma-separated") {
			return
		}
	}
	t.Fatal("missing inactive rule warning")
}
