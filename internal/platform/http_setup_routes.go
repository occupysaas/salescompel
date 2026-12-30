package platform

import "net/http"

type candidateRoute func(*Store, Principal, http.ResponseWriter, *http.Request, []string)

// setupRoutes serves the Setup pages' endpoints under candidate/, by the
// path segment after it; each gets the rest of the path.
func setupRoutes(o Options) map[string]candidateRoute {
	return map[string]candidateRoute{
		"screenFlows": func(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
			serveScreenFlows(s, p, w, r, parts, o.now())
		},
		"emailDeliverability": func(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
			serveEmailDeliverability(s, p, w, r, parts, o.BounceMailbox)
		},
		"listEmails": func(s *Store, p Principal, w http.ResponseWriter, r *http.Request, parts []string) {
			serveListEmails(s, p, w, r, parts, o)
		},
		"validationRules": serveValidationRules,
		"flows":           serveFlows,
		"assignmentRules": serveAssignmentRules,
		"workflowRules":   serveWorkflowRules,
		"formulaFields":   serveFormulaFields,
		"flowFailures":    serveFlowFailures,
		"flowErrorEmail":  serveFlowErrorEmail,
		"territories":     serveTerritories,
		// Plan 104: Named and External Credentials and their secrets.
		"namedCredentials":    serveNamedCredentials,
		"externalCredentials": serveExternalCredentials,
		// Plan 105: External Service registrations.
		"externalServices": serveExternalServices,
		// Plan 98: outbound messages and their queued and failed deliveries.
		"outboundMessages":   serveOutboundMessages,
		"outboundDeliveries": serveOutboundDeliveries,
	}
}
