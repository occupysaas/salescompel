package metadeploy

import (
	"salescompel/internal/mdapi"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/flow"
)

func launchFixture(t *testing.T) fixture {
	f := targetFixture(t)
	flow.RegisterType("InvocableProcess", "")
	flow.Register("actionCalls")
	t.Cleanup(func() { flow.UnregisterType("InvocableProcess", ""); flow.Unregister("actionCalls") })
	return f
}

func launchingFile(target string) string {
	return "<Flow><label>Process</label><status>Active</status><processType>InvocableProcess</processType><startElementReference>Launch</startElementReference><actionCalls><name>Launch</name><actionType>flow</actionType><actionName>" + target + "</actionName></actionCalls></Flow>"
}

func TestDeployProcessWithLaunchedFlow(t *testing.T) {
	f := launchFixture(t)
	f.flowFiles(map[string]string{"flows/A.flow": launchingFile("Z"), "flows/Z.flow": flowFile("child", "Active")})
	if f.activeVersion("A") != 1 || f.activeVersion("Z") != 1 {
		t.Fatal("both should be active")
	}
	f.flowFiles(map[string]string{"flows/B.flow": launchingFile("Y"), "flows/Y-1.flow": flowFile("good", "Draft"), "flows/Y-2.flow": strings.Replace(flowFile("bad", "Active"), "Description", "Gone__c", 1), "flowDefinitions/Y.flowDefinition": definitionFile(1)})
	if f.activeVersion("B") != 1 || f.activeVersion("Y") != 1 {
		t.Fatal("definition should select the runnable version")
	}
	f.flowFiles(map[string]string{"flows/X.flow": flowFile("stored", "Draft")})
	f.flowFiles(map[string]string{"flows/C.flow": launchingFile("X"), "flowDefinitions/X.flowDefinition": definitionFile(1)})
	if f.activeVersion("C") != 1 || f.activeVersion("X") != 1 {
		t.Fatal("definition should activate stored draft")
	}
	f.flowFiles(map[string]string{"flows/D.flow": launchingFile("Z"), "flows/Z.flow": strings.Replace(flowFile("draft", "Draft"), "Description", "Gone__c", 1)})
	if f.activeVersion("D") != 1 || f.activeVersion("Z") != 1 {
		t.Fatal("new draft should preserve active target")
	}
}

func TestDeployProcessWithRefusedLaunch(t *testing.T) {
	f := launchFixture(t)
	r := f.flowFiles(map[string]string{"flows/A.flow": launchingFile("Z"), "flows/Middle.flow": launchingFile("A"), "flows/Z.flow": strings.Replace(flowFile("bad", "Active"), "Description", "Unknown__c", 1)})
	for _, name := range []string{"A", "Middle", "Z"} {
		w := problems(messages(r, "Flow", name), "Warning")
		if f.activeVersion(name) != 0 || f.versions(name) == "" || len(w) != 1 || !strings.Contains(w[0], "Unknown__c") || name != "Z" && !strings.Contains(w[0], "Z can't run:") {
			t.Errorf("%s: %v", name, w)
		}
	}
}

func TestDeployLaunchCycle(t *testing.T) {
	f := launchFixture(t)
	r := f.flowFiles(map[string]string{"flows/A.flow": launchingFile("Z"), "flows/Z.flow": launchingFile("a")})
	for _, name := range []string{"A", "Z"} {
		w := problems(messages(r, "Flow", name), "Warning")
		if f.activeVersion(name) != 0 || len(w) != 1 || !strings.Contains(strings.ToLower(w[0]), "cycle") {
			t.Errorf("%s: %v", name, w)
		}
	}
}

func TestDeployLaunchCycleWithPreviousActive(t *testing.T) {
	f := launchFixture(t)
	f.flowFiles(map[string]string{"flows/A.flow": flowFile("previous A", "Active"), "flows/B.flow": flowFile("previous B", "Active")})
	r := f.flowFiles(map[string]string{"flows/A.flow": launchingFile("B"), "flows/B.flow": launchingFile("A"), "flows/Caller.flow": launchingFile("A")})
	for _, name := range []string{"A", "B"} {
		w := problems(messages(r, "Flow", name), "Warning")
		if f.activeVersion(name) != 1 || len(w) != 1 || !strings.Contains(strings.ToLower(w[0]), "cycle") {
			t.Errorf("%s active %d, warnings %v", name, f.activeVersion(name), w)
		}
	}
	if f.activeVersion("Caller") != 1 {
		t.Fatal("previous active A should still be callable")
	}
}

func TestDeploySubflowCannotCallPackagedInvocable(t *testing.T) {
	f := launchFixture(t)
	f.flowFiles(map[string]string{"flows/A.flow": parentFile("Z"), "flows/Z.flow": launchingFile("X"), "flows/X.flow": flowFile("child", "Active")})
	if f.activeVersion("A") != 0 || f.activeVersion("Z") != 1 {
		t.Fatal("ordinary subflow called an invocable process")
	}
}

// D74-04 orders writes as well as planning against the final active versions.
func TestDeployLaunchActivationOrder(t *testing.T) {
	f := launchFixture(t)
	files := map[string]string{"package.xml": manifestOf("Flow", "FlowDefinition"), "flows/A.flow": launchingFile("Z"), "flows/Z.flow": flowFile("target", "Draft"), "flowDefinitions/Z.flowDefinition": definitionFile(1)}
	a, err := mdapi.ReadZip(archive(t, files), mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	cs, _, _ := Components(a)
	ops, err := f.Engine.validate(f.ctx, job{tenant: f.tenant, user: "fixture"}, a, cs, details())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, op := range ops {
		names = append(names, op.c.Type+"/"+op.c.FullName)
	}
	if !slices.Equal(names, []string{"Flow/Z", "FlowDefinition/Z", "Flow/A"}) {
		t.Fatal(names)
	}
}
