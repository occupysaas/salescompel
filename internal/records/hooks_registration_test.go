package records

import "testing"

func TestRegisterConflictingDeleteHooks(t *testing.T) {
	for name, h := range map[string]Hook{
		"before": {BeforeDelete: campaignStatusDelete, Load: LoadKeep},
		"after":  {AfterDelete: recountCampaignDelete, Load: LoadKeep},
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

// A hook must say what it does on a data load (Plan 45), so a new hook can't
// slip into load mode unclassified.
func TestRegisterHookNeedsLoadBehavior(t *testing.T) {
	defer delete(hooks, "unclassified")
	defer func() {
		if recover() == nil {
			t.Error("registered a hook without a load behavior")
		}
	}()
	registerHook("unclassified", Hook{BeforeDelete: campaignStatusDelete})
}

func TestTaskHookRegistration(t *testing.T) {
	if hook := hooks["Task"]; hook.Before == nil || hook.Load != LoadSkip {
		t.Fatal("Task requires a Before hook with LoadSkip")
	}
}
