package metadeploy

import (
	"maps"
	"slices"
	"testing"

	"salescompel/internal/workflow"
)

// Others and Messages describe one action, so both lose a removed message.
func TestWorkflowPreviewRemovesMessage(t *testing.T) {
	t.Parallel()
	set, err := workflow.Parse("Opportunity", []byte("<Workflow><outboundMessages><fullName>Gone</fullName></outboundMessages><outboundMessages><fullName>Kept</fullName></outboundMessages></Workflow>"))
	if err != nil {
		t.Fatal(err)
	}
	p := workflowPreview{set: set}
	if ok, err := p.remove("OutboundMessage", "gone", "Opportunity.gone"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, ok := p.set.Messages["Kept"]; !ok || len(p.set.Messages) != 1 || len(p.set.Others) != 1 {
		t.Fatalf("got %+v and %+v", p.set.Messages, p.set.Others)
	}
}

// The checked set describes the file, also for a message that the same package
// deletes afterwards.
func TestCheckedWorkflowKeepsDeletedMessage(t *testing.T) {
	message := func(name string) string {
		return "<outboundMessages><fullName>" + name + "</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl>" +
			"<includeSessionId>false</includeSessionId><integrationUser>sender@example.com</integrationUser><name>" + name + "</name><protected>false</protected></outboundMessages>"
	}
	f := setup(t)
	r := f.check(archive(t, map[string]string{
		"package.xml":                manifestOf("Workflow"),
		wfPath:                       "<Workflow>" + message("Gone") + message("Kept") + "</Workflow>",
		"destructiveChangesPost.xml": manifest("WorkflowOutboundMessage", "Opportunity.Gone"),
	}))
	if d := checked(t, r, "WorkflowOutboundMessage", "Opportunity.Gone"); d.Outcome == OutcomeFailed {
		t.Fatalf("the deletion: %+v", d)
	}
	c := checked(t, r, "Workflow", "Opportunity")
	if c.Outcome == OutcomeFailed || c.Workflow == nil {
		t.Fatalf("no checked set: %+v", c)
	}
	if got := slices.Sorted(maps.Keys(c.Workflow.Messages)); !slices.Equal(got, []string{"Gone", "Kept"}) || len(c.Workflow.Others) != 2 {
		t.Errorf("messages %v, others %v", got, c.Workflow.Others)
	}
}
