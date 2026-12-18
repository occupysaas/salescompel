// Package runlog stores failed interviews after their record transaction finishes.
package runlog

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

// Insert logs failures with the email status of their version. Entries whose
// flow was deleted are skipped.
func Insert(ctx context.Context, tx pgx.Tx, tenant string, fs []records.FlowFailure, emailStatus map[string]string) error {
	byDefinition := make(map[string]*pgx.Batch)
	tenant = cleanText(tenant)
	for _, f := range fs {
		status := emailStatus[f.VersionID]
		if f.Source == deliverySource {
			status = ""
		}
		id, err := recordid.New("0IF")
		if err != nil {
			return err
		}
		definition := cleanText(f.DefinitionID)
		batch := byDefinition[definition]
		if batch == nil {
			batch = new(pgx.Batch)
			byDefinition[definition] = batch
		}
		batch.Queue(`INSERT INTO sc_flow.interview_failures
 (tenant_id,id,definition_id,version_id,version_number,flow_name,element,element_kind,code,message,source,record_id,run_as,interview_guid,email_status,failed_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,nullif($12,''),$13,$14,nullif($15,''),$16)`,
			tenant, id, definition, cleanText(f.VersionID), f.Version, cleanText(f.FlowName),
			cleanText(f.Element), cleanText(f.ElementKind), cleanText(f.Code), cleanText(f.Message),
			cleanText(f.Source), cleanText(f.RecordID), cleanText(f.RunAs), cleanText(f.InterviewGUID),
			cleanText(status), f.At)
	}
	// Each definition has its own savepoint so a concurrent cascading deletion
	// can reject its batch without rolling back any other definition's failures.
	for _, definition := range slices.Sorted(maps.Keys(byDefinition)) {
		err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return sp.SendBatch(ctx, byDefinition[definition]).Close() })
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" && pg.ConstraintName == "interview_failures_tenant_id_definition_id_fkey" {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func cleanText(s string) string { return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "") }

func Prune(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_flow.interview_failures WHERE tenant_id=$1 AND
 (failed_at<$2 OR id IN (SELECT id FROM sc_flow.interview_failures WHERE tenant_id=$1 ORDER BY failed_at DESC,id OFFSET 10000))`, tenant, now.Add(-30*24*time.Hour))
	return err
}
