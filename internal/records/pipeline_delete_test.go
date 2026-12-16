package records

import (
	"context"
	"slices"
	"testing"
)

func observeBinStages(t *testing.T, object string) *[]Stage {
	t.Helper()
	var stages []Stage
	old := stageObserved
	t.Cleanup(func() { stageObserved = old })
	stageObserved = func(_ context.Context, st Stage, s *saveState) {
		if s.object == object {
			stages = append(stages, st)
		}
	}
	return &stages
}

func TestDeleteStageRun(t *testing.T) {
	b := newBinDB(t)
	id := b.create("Opportunity", map[string]any{"Name": "Stages", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	stages := observeBinStages(t, "Opportunity")
	old := hooks["Opportunity"]
	t.Cleanup(func() { hooks["Opportunity"] = old })
	h := old
	var before, after bool
	h.BeforeDelete = func(ctx context.Context, db database, p Principal, id string) error {
		before = len(*stages) > 0 && (*stages)[len(*stages)-1] == StageSystemBefore
		return old.BeforeDelete(ctx, db, p, id)
	}
	h.AfterDelete = func(ctx context.Context, db database, p Principal, id string, row map[string]any) error {
		after = len(*stages) > 0 && (*stages)[len(*stages)-1] == StageSystemAfter
		if old.AfterDelete != nil {
			return old.AfterDelete(ctx, db, p, id, row)
		}
		return nil
	}
	hooks["Opportunity"] = h
	b.mustRemove("Opportunity", id)
	if !slices.Equal(*stages, DeleteStages) || !before || !after {
		t.Fatalf("stages %v, hooks in expected stages: before=%v after=%v", *stages, before, after)
	}
}

func TestPrepareDeleteActionInSystemAfter(t *testing.T) {
	b := newBinDB(t)
	id := b.create("EmailMessage", map[string]any{"Subject": "Stages"})
	stages := observeBinStages(t, "EmailMessage")
	old := hooks["EmailMessage"]
	t.Cleanup(func() { hooks["EmailMessage"] = old })
	h := old
	var ran bool
	h.PrepareDelete = func(ctx context.Context, db database, p Principal, id string) (func() error, error) {
		action, err := old.PrepareDelete(ctx, db, p, id)
		if err != nil {
			return nil, err
		}
		return func() error {
			var gone bool
			if err := db.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM "+table(p, "EmailMessage")+" WHERE tenant_id=$1 AND id=$2)", p.Tenant, id).Scan(&gone); err != nil {
				return err
			}
			ran = gone && len(*stages) > 0 && (*stages)[len(*stages)-1] == StageSystemAfter
			if action != nil {
				return action()
			}
			return nil
		}, nil
	}
	hooks["EmailMessage"] = h
	b.mustRemove("EmailMessage", id)
	if !ran {
		t.Fatalf("prepared action did not observe deleted row in system-after, stages %v", *stages)
	}
}

func TestUndeleteStageRun(t *testing.T) {
	b := newBinDB(t)
	id := b.create("Account", map[string]any{"Name": "Restore"})
	b.mustRemove("Account", id)
	stages := observeBinStages(t, "Account")
	if got := b.undelete(id); !got[0].Success || !slices.Equal(*stages, UndeleteStages) {
		t.Fatalf("restore %v, stages %v", got, *stages)
	}
}

func TestCascadeRowsRunNoSlot(t *testing.T) {
	b := newBinDB(t)
	id := b.create("Account", map[string]any{"Name": "Root"})
	child := b.create("Contact", map[string]any{"LastName": "Child", "AccountId": id})
	var root []Stage
	old := stageObserved
	t.Cleanup(func() { stageObserved = old })
	stageObserved = func(_ context.Context, st Stage, s *saveState) {
		switch s.object {
		case "Contact":
			t.Errorf("child ran %s", st)
		case "Account":
			root = append(root, st)
		}
	}
	b.mustRemove("Account", id)
	if !slices.Equal(root, DeleteStages) || b.binRow("Contact", child).root != id {
		t.Fatalf("cascade root stages %v", root)
	}
}
