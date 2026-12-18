// Package runlog stores failed interviews after their record transaction finishes.
package runlog

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

func Insert(ctx context.Context, tx pgx.Tx, tenant string, fs []records.FlowFailure, emailStatus map[string]string) error {
	batch := new(pgx.Batch)
	for _, f := range fs {
		id, err := recordid.New("0IF")
		if err != nil {
			return err
		}
		batch.Queue(`INSERT INTO sc_flow.interview_failures
 (tenant_id,id,definition_id,version_id,version_number,flow_name,element,element_kind,code,message,source,record_id,run_as,interview_guid,email_status,failed_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,nullif($12,''),$13,$14,nullif($15,''),$16)`, tenant, id, f.DefinitionID, f.VersionID, f.Version, f.FlowName, f.Element, f.ElementKind, f.Code, f.Message, f.Source, f.RecordID, f.RunAs, f.InterviewGUID, emailStatus[f.VersionID], f.At)
	}
	return tx.SendBatch(ctx, batch).Close()
}

func Prune(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_flow.interview_failures WHERE tenant_id=$1 AND
 (failed_at<$2 OR id IN (SELECT id FROM sc_flow.interview_failures WHERE tenant_id=$1 ORDER BY failed_at DESC,id OFFSET 10000))`, tenant, now.Add(-30*24*time.Hour))
	return err
}
