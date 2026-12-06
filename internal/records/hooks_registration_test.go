package records

import "testing"

func TestRegisterConflictingDeleteHooks(t *testing.T) {
	for name, h := range map[string]Hook{
		"before": {BeforeDelete: campaignStatusDelete},
		"after":  {AfterDelete: recountCampaignDelete},
	} {
		t.Run(name, func(t *testing.T) {
			h.PrepareDelete = campaignPersonHook("Lead").PrepareDelete
			defer delete(hooks, "conflict")
			defer func() {
				if recover() == nil {
					t.Error("registered conflicting delete hooks")
				}
			}()
			registerHook("conflict", h)
		})
	}
}
