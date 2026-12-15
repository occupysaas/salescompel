package metadeploy

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

func TestRetrieveFlowBytes(t *testing.T) {
	f := setup(t)
	v1, v2 := flowFile("a", ""), flowFile("b", "Active")
	f.flowFiles(map[string]string{"flows/X.flow": v1})
	// A FlowDefinition in the same package as its flow says active; it is
	// stored and retrieved as deployed, while the flow stays inactive.
	def := definitionFile(2)
	f.flowFiles(map[string]string{"flows/X.flow": v2, "flowDefinitions/X.flowDefinition": def})
	f.flowFiles(map[string]string{"flows/Y.flow": flowFile("y", "")})
	a, r := f.retrieve(mdapi.PackageType{Name: "Flow", Members: []string{"X", "X-1", "X-9", "Z-1"}},
		mdapi.PackageType{Name: "FlowDefinition", Members: []string{"X", "Y"}})
	for name, want := range map[string]string{"flows/X.flow": v2, "flows/X-1.flow": v1, "flowDefinitions/X.flowDefinition": def} {
		if got := string(a.Files[name]); got != want {
			t.Fatalf("%s: %q, want %q", name, got, want)
		}
	}
	// Y has no deployed definition: a generated one names the real active
	// version, 0 when none.
	if got := string(a.Files["flowDefinitions/Y.flowDefinition"]); !strings.Contains(got, "<activeVersionNumber>0</activeVersionNumber>") || !strings.Contains(got, "<FlowDefinition xmlns=") {
		t.Fatalf("generated definition: %q", got)
	}
	var problems []string
	for _, m := range r.Messages {
		problems = append(problems, m.Problem)
	}
	want := []string{"Entity of type 'Flow' named 'X-9' cannot be found", "Entity of type 'Flow' named 'Z-1' cannot be found"}
	if !slices.Equal(problems, want) {
		t.Fatalf("messages %q", problems)
	}
	var files []string
	for _, p := range r.FileProperties {
		files = append(files, p.Type+" "+p.FullName+" "+p.FileName)
	}
	for _, w := range []string{"Flow X unpackaged/flows/X.flow", "Flow X-1 unpackaged/flows/X-1.flow", "FlowDefinition Y unpackaged/flowDefinitions/Y.flowDefinition"} {
		if !slices.Contains(files, w) {
			t.Fatalf("file properties %q lack %q", files, w)
		}
	}
	if f.activeVersion("X") != 0 {
		t.Fatal("X became active")
	}
}

func TestRetrieveFlowDefinitionActive(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X-1.flow": flowFile("a", ""), "flows/X-2.flow": flowFile("b", "")})
	// Only flow.Activate sets the active version; no runtime can run a flow
	// yet, so the test sets it directly.
	if _, err := f.Pool.Exec(f.ctx, "update sc_catalog.flow_definitions set active_version=2 where tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	a, _ := f.retrieve(member("FlowDefinition", "x"))
	if got := string(a.Files["flowDefinitions/X.flowDefinition"]); !strings.Contains(got, "<activeVersionNumber>2</activeVersionNumber>") {
		t.Fatalf("generated definition: %q", got)
	}
}

func TestListFlows(t *testing.T) {
	f := setup(t)
	f.flowFiles(map[string]string{"flows/X-1.flow": flowFile("a", ""), "flows/X-2.flow": flowFile("b", ""), "flowDefinitions/X.flowDefinition": definitionFile(0)})
	f.flowFiles(map[string]string{"flows/Y.flow": flowFile("y", "")})
	p, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "Flow"}, {Type: "FlowDefinition"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range p {
		got = append(got, v.Type+" "+v.FullName+" "+v.FileName)
	}
	want := []string{"Flow X flows/X.flow", "Flow Y flows/Y.flow", "FlowDefinition X flowDefinitions/X.flowDefinition"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestDescribeListsFlowTypes(t *testing.T) {
	f := setup(t)
	d, err := DescribeMetadata(f.ctx, f.Pool, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, o := range d.MetadataObjects {
		found[o.XMLNameValue] = o.DirectoryName + " " + o.Suffix
	}
	if found["Flow"] != "flows flow" || found["FlowDefinition"] != "flowDefinitions flowDefinition" {
		t.Fatal(found)
	}
}
