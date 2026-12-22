package records

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

type deleteState struct {
	*saveState
	rd      *rollupDelete
	cleared hookLinks
	after   func() error
	fx      *cascadeEffects
	checked bool
}

func (s *deleteState) runStage(ctx context.Context, st Stage) error {
	switch st {
	case StageAccess:
		return s.deleteAccess(ctx)
	case StageSystemBefore:
		var err error
		s.after, err = prepareDeleteHook(context.WithValue(ctx, hookLinksKey{}, &s.cleared), s.db, s.p, s.o, s.id)
		return err
	case StageSave:
		return s.deleteRows(ctx)
	case StageSystemAfter:
		if s.after != nil {
			return s.after()
		}
	case StageRollups:
		return s.fx.run(ctx, s.db, s.p)
	case StageSharing:
		return purgeBin(ctx, s.db, s.p, binPurgeBatch)
	default:
		return s.runSlots(ctx, st)
	}
	return nil
}

func (s *deleteState) deleteAccess(ctx context.Context) error {
	o, err := writeAccess(s.p, s.object, "delete", nil)
	if err != nil {
		return err
	}
	return s.initializeDelete(ctx, o)
}

func (s *deleteState) initializeDelete(ctx context.Context, o Object) error {
	db, p, id := s.db, s.p, s.id
	var err error
	s.o, s.object = o, o.Name
	if metadata.IsSetupObject(o.Name) {
		s.setup = true
		_, err = setupWrite(ctx, db, p, "delete", o.Name, id, nil)
		return err
	}
	if o.Name == "OpportunityContactRole" {
		nid, e := normalizeID(p, o.Name, id)
		if e != nil {
			return dbError(pgx.ErrNoRows)
		}
		if e = contactRoleBefore(ctx, db, p, "delete", nid, nil); e != nil {
			return e
		}
	}
	nid, err := checkDelete(ctx, db, p, o, id)
	if err != nil {
		return err
	}
	if err = checkApprovalLock(ctx, db, p, o, nid); err != nil {
		return err
	}
	preview, err := lockPendingCascade(ctx, db, p, o, nid)
	if err != nil {
		return err
	}
	s.rd, err = beginRollupDelete(ctx, db, p, o, nid, preview)
	return err
}

// Lock requests before masters, in the same ancestor-first order even when
// another delete starts partway down this cascade. Share the unlocked preview
// with roll-ups. Requests arriving after the pending check can escape (G75-14).
func lockPendingCascade(ctx context.Context, db database, p Principal, o Object, id string) (binSet, error) {
	var pending bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND status='Pending')`, p.Tenant).Scan(&pending); err != nil {
		return nil, dbError(err)
	}
	if !pending {
		return nil, nil
	}
	var ids []string
	set, err := walkCascade(ctx, db, p, binSet{o.Name: {id}}, false, &ids)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(ctx, `SELECT i.id FROM sc_setup.process_instance_rows i
 JOIN unnest($2::text[]) WITH ORDINALITY u(id,n) ON i.target_object_id=u.id
 WHERE i.tenant_id=$1 AND i.status='Pending' ORDER BY u.n FOR UPDATE OF i`, p.Tenant, ids)
	return set, dbError(err)
}

func (s *deleteState) deleteRows(ctx context.Context) error {
	db, p, o := s.db, s.p, s.o
	nid, err := normalizeID(p, o.Name, s.id)
	if err != nil {
		return dbError(pgx.ErrNoRows)
	}
	set, err := cascadeSet(ctx, db, p, o.Name, nid)
	if err != nil {
		return err
	}
	if err = checkCascadeLocks(ctx, db, p, nid, set); err != nil {
		return err
	}
	s.checked = true
	s.fx, err = prepareCascade(ctx, db, p, o.Name, nid, set, s.rd)
	if err != nil {
		return err
	}
	links, err := restoreLinks(ctx, db, p, set)
	if err != nil {
		return err
	}
	links = append(links, s.cleared.links...)
	if err = moveToBin(ctx, db, p, nid, set, links); err != nil {
		return err
	}
	if err = removeRecord(ctx, db, p, o.Name, nid); err != nil {
		return err
	}
	if err = removeLooseChildren(ctx, db, p, set); err != nil {
		return err
	}
	if err = clearRelationLinks(ctx, db, p, links); err != nil {
		return err
	}
	if err = touchLinks(ctx, db, p, links); err != nil {
		return err
	}
	ids := set.ids()
	// Work items and history cascade from their instance.
	if _, err = db.Exec(ctx, `DELETE FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND target_object_id=ANY($2)`, p.Tenant, ids); err != nil {
		return dbError(err)
	}
	if _, err = db.Exec(ctx, `WITH candidates AS (SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=ANY($2)
 AND kind='process' AND state IN ('pending','running')),
 gone AS (SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=ANY($2)
 AND kind='process' AND state IN ('pending','running') ORDER BY id FOR UPDATE SKIP LOCKED),
 skipped AS (INSERT INTO sc_flow.process_cancellations(tenant_id,item_id)
 SELECT $1,id FROM candidates WHERE id NOT IN (SELECT id FROM gone))
 DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=ANY($2)
 AND (id IN (SELECT id FROM gone) OR kind<>'process' AND state='pending')`, p.Tenant, ids); err != nil {
		return err
	}
	if err = removeSearch(ctx, db, p, ids); err != nil {
		return err
	}
	if err = dropShares(ctx, db, p, ids); err != nil {
		return err
	}
	return nil
}

type undeleteState struct {
	*saveState
	row      binRow
	restored restoreState
}

func (s *undeleteState) runStage(ctx context.Context, st Stage) error {
	switch st {
	case StageAccess:
		var err error
		s.row, err = lockBinRow(ctx, s.db, s.p, s.id)
		if err != nil {
			return err
		}
		switch {
		case !s.row.found || !s.row.visible:
			return errNotDeleted
		case s.row.root != s.row.id:
			return errChildAlone
		case !s.row.owner:
			return errInsufficientAccess
		}
		s.o, s.object, s.id = s.row.o, s.row.o.Name, s.row.id
		s.ctx = withoutRules(ctx)
	case StageSave:
		return s.restoreRoot(ctx)
	case StageSystemAfter:
		return runUndeleteHooks(ctx, s.db, s.p, &s.restored)
	case StageRollups:
		return finishUndeleteRollups(ctx, s.db, s.p, &s.restored)
	default:
		return s.runSlots(ctx, st)
	}
	return nil
}
