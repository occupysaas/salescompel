package platform

import "net/http"

// setupRoutes serves the Setup pages' endpoints under candidate/, by the
// path segment after it; each gets the rest of the path.
var setupRoutes = map[string]func(*Store, Principal, http.ResponseWriter, *http.Request, []string){
	"validationRules": serveValidationRules,
	"flows":           serveFlows,
	"assignmentRules": serveAssignmentRules,
	"workflowRules":   serveWorkflowRules,
	"formulaFields":   serveFormulaFields,
	"flowFailures":    serveFlowFailures,
	"flowErrorEmail":  serveFlowErrorEmail,
}
