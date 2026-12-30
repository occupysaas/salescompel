package metadeploy

import (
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
