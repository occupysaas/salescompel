package metadeploy

import (
	"strings"
	"testing"

	"salescompel/internal/flow"
)

func targetFixture(t *testing.T) fixture {
	registerFlowUpdate(t)
	flow.Register("subflows")
	t.Cleanup(func() { flow.Unregister("subflows") })
	return setup(t)
}
func parentFile(target string) string {
	return strings.Replace(flowFile("parent", "Active"), "<start/>", "<start/><subflows><name>Call</name><flowName>"+target+"</flowName></subflows>", 1)
}
func TestDeployParentAndChildTogether(t *testing.T) {
	f := targetFixture(t)
	f.flowFiles(map[string]string{"flows/A.flow": parentFile("z"), "flows/Z.flow": flowFile("child", "Active")})
	if f.activeVersion("A") != 1 || f.activeVersion("Z") != 1 {
		t.Fatal("expected both active")
	}
}
func TestDeployParentAfterDraftScreenChild(t *testing.T) {
	f := targetFixture(t)
	f.flowFiles(map[string]string{"flows/A.flow": strings.Replace(flowFile("child", "Draft"), "AutoLaunchedFlow", "Flow", 1), "flows/Z.flow": parentFile("A")})
	if f.versions("A") != "1:child" || f.activeVersion("A") != 0 || f.activeVersion("Z") != 1 {
		t.Fatal("expected draft child and active parent")
	}
}
func TestDeployFlowCycle(t *testing.T) {
	f := targetFixture(t)
	r := f.flowFiles(map[string]string{"flows/A.flow": parentFile("B"), "flows/B.flow": parentFile("A"), "flows/Self.flow": parentFile("self")})
	if f.activeVersion("A") != 1 || f.activeVersion("B") != 1 || f.activeVersion("Self") != 0 || !strings.Contains(strings.Join(problems(messages(r, "Flow", "Self"), "Warning"), " "), "Cycles of subflows are not allowed.") {
		t.Fatal(r)
	}
}

func TestDeployParentWithStoredScreenTarget(t *testing.T) {
	f := targetFixture(t)
	f.flowFiles(map[string]string{"flows/Child.flow": strings.Replace(flowFile("child", "Draft"), "AutoLaunchedFlow", "Flow", 1)})
	r := f.flowFiles(map[string]string{"flows/Parent.flow": parentFile("Child")})
	warnings := problems(messages(r, "Flow", "Parent"), "Warning")
	if f.activeVersion("Parent") != 0 || len(warnings) != 1 || !strings.Contains(warnings[0], "change its referenced flow") {
		t.Fatal(warnings)
	}
	job := f.runFlowJob("Parent", 1)
	if job.Outcome != FlowRefused || len(job.Report.Reasons) != 1 || job.Report.Reasons[0].Code != flow.CodeUnsupportedOption {
		t.Fatal(job)
	}
}

func TestDeployParentAndChildVersionedTargets(t *testing.T) {
	f := targetFixture(t)
	child := strings.Replace(flowFile("child", "Draft"), "AutoLaunchedFlow", "Flow", 1)
	r := f.flowFiles(map[string]string{"flows/Z_Parent-1.flow": parentFile("A_Child"), "flows/A_Child-1.flow": child})
	if f.versions("A_Child") != "1:child" || f.activeVersion("A_Child") != 0 || f.activeVersion("Z_Parent") != 1 {
		t.Fatal(r)
	}
}
