// Package migration owns explicit, forward-only database changes.
package migration

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"time"
)

//go:embed legacy/* migrations/* v1.go
var sources embed.FS

const LockID int64 = 739102

type Entry struct {
	Version  int64  `json:"version"`
	Name     string `json:"name"`
	Checksum string `json:"checksum"`
	Applied  bool   `json:"applied"`
}
type change struct {
	entry Entry
	run   func(context.Context, pgx.Tx) error
}

func manifest() []change {
	hash := sha256.New()
	files, err := sources.ReadDir("legacy")
	if err != nil {
		panic("migration: embedded legacy sources unreadable: " + err.Error())
	}
	for _, f := range files {
		v, rErr := sources.ReadFile("legacy/" + f.Name())
		if rErr != nil {
			panic("migration: embedded legacy source unreadable: " + f.Name())
		}
		hash.Write([]byte(f.Name()))
		hash.Write(v)
	}
	v1, rErr := sources.ReadFile("v1.go")
	if rErr != nil {
		panic("migration: embedded v1.go unreadable")
	}
	hash.Write(v1)
	sql, sErr := sources.ReadFile("migrations/0002_tenant_catalog.sql")
	if sErr != nil {
		panic("migration: embedded 0002_tenant_catalog.sql unreadable")
	}
	sum := sha256.Sum256(sql)
	m := []change{{Entry{1, "legacy baseline", hex.EncodeToString(hash.Sum(nil)), false}, adoptChecked}, {Entry{2, "tenant catalog", hex.EncodeToString(sum[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql)); return e }}}

	sql3, s3Err := sources.ReadFile("migrations/0003_tenant_rls.sql")
	if s3Err != nil {
		panic("migration: embedded 0003_tenant_rls.sql unreadable")
	}
	sum3 := sha256.Sum256(sql3)
	m = append(m, change{Entry{3, "tenant row security", hex.EncodeToString(sum3[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql3)); return e }})
	sql4, s4Err := sources.ReadFile("migrations/0004_field_types.sql")
	if s4Err != nil {
		panic("migration: embedded 0004_field_types.sql unreadable")
	}
	sum4 := sha256.Sum256(sql4)
	m = append(m, change{Entry{4, "field types", hex.EncodeToString(sum4[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql4)); return e }})
	sql5, s5Err := sources.ReadFile("migrations/0005_child_relationships.sql")
	if s5Err != nil {
		panic("migration: embedded 0005_child_relationships.sql unreadable")
	}
	sum5 := sha256.Sum256(sql5)
	m = append(m, change{Entry{5, "child relationships", hex.EncodeToString(sum5[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql5)); return e }})
	sql6, s6Err := sources.ReadFile("migrations/0006_query_locators.sql")
	if s6Err != nil {
		panic("migration: embedded 0006_query_locators.sql unreadable")
	}
	sum6 := sha256.Sum256(sql6)
	m = append(m, change{Entry{6, "query locators", hex.EncodeToString(sum6[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql6)); return e }})
	sql7, s7Err := sources.ReadFile("migrations/0007_users_permissions.sql")
	if s7Err != nil {
		panic("migration: embedded 0007_users_permissions.sql unreadable")
	}
	sum7 := sha256.Sum256(sql7)
	m = append(m, change{Entry{7, "users and permissions", hex.EncodeToString(sum7[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql7)); return e }})
	sql8, s8Err := sources.ReadFile("migrations/0008_sharing.sql")
	if s8Err != nil {
		panic("migration: embedded 0008_sharing.sql unreadable")
	}
	sum8 := sha256.Sum256(sql8)
	m = append(m, change{Entry{8, "sharing", hex.EncodeToString(sum8[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql8)); return e }})
	sql9, err := sources.ReadFile("migrations/0009_layouts.sql")
	if err != nil {
		panic("migration: embedded 0009_layouts.sql unreadable")
	}
	sum9 := sha256.Sum256(sql9)
	m = append(m, change{Entry{9, "page layouts", hex.EncodeToString(sum9[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql9)); return e }})
	sql10, err := sources.ReadFile("migrations/0010_opportunities.sql")
	if err != nil {
		panic("migration: embedded 0010_opportunities.sql unreadable")
	}
	sum10 := sha256.Sum256(sql10)
	m = append(m, change{Entry{10, "opportunities", hex.EncodeToString(sum10[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql10)); return e }})
	sql11, err := sources.ReadFile("migrations/0011_opportunity_stages.sql")
	if err != nil {
		panic("migration: embedded 0011_opportunity_stages.sql unreadable")
	}
	sum11 := sha256.Sum256(sql11)
	m = append(m, change{Entry{11, "observed opportunity stages", hex.EncodeToString(sum11[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql11)); return e }})
	sql12, err := sources.ReadFile("migrations/0012_search_list_views.sql")
	if err != nil {
		panic("migration: embedded 0012_search_list_views.sql unreadable")
	}
	sum12 := sha256.Sum256(sql12)
	m = append(m, change{Entry{12, "search and list views", hex.EncodeToString(sum12[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql12)); return e }})

	sql13, err := sources.ReadFile("migrations/0013_search_backfill_tenants.sql")
	if err != nil {
		panic("migration: embedded 0013_search_backfill_tenants.sql unreadable")
	}
	sum13 := sha256.Sum256(sql13)
	m = append(m, change{Entry{13, "search backfill tenant enumeration", hex.EncodeToString(sum13[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql13)); return e }})
	sql14, err := sources.ReadFile("migrations/0014_reports_dashboards.sql")
	if err != nil {
		panic("migration: embedded 0014_reports_dashboards.sql unreadable")
	}
	sum14 := sha256.Sum256(sql14)
	m = append(m, change{Entry{14, "reports and dashboards", hex.EncodeToString(sum14[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql14)); return e }})
	sql15, err := sources.ReadFile("migrations/0015_leads.sql")
	if err != nil {
		panic("migration: embedded 0015_leads.sql unreadable")
	}
	sum15 := sha256.Sum256(sql15)
	m = append(m, change{Entry{15, "leads", hex.EncodeToString(sum15[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql15)); return e }})
	sql16, err := sources.ReadFile("migrations/0016_products.sql")
	if err != nil {
		panic("migration: embedded 0016_products.sql unreadable")
	}
	sum16 := sha256.Sum256(sql16)
	m = append(m, change{Entry{16, "products and price books", hex.EncodeToString(sum16[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql16)); return e }})
	sql17, err := sources.ReadFile("migrations/0017_campaigns.sql")
	if err != nil {
		panic("migration: embedded 0017_campaigns.sql unreadable")
	}
	sum17 := sha256.Sum256(sql17)
	m = append(m, change{Entry{17, "campaigns", hex.EncodeToString(sum17[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql17)); return e }})
	sql18, err := sources.ReadFile("migrations/0018_quotes.sql")
	if err != nil {
		panic("migration: embedded 0018_quotes.sql unreadable")
	}
	sum18 := sha256.Sum256(sql18)
	m = append(m, change{Entry{18, "quotes", hex.EncodeToString(sum18[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql18)); return e }})
	sql19, err := sources.ReadFile("migrations/0019_metadata.sql")
	if err != nil {
		panic("migration: embedded 0019_metadata.sql unreadable")
	}
	sum19 := sha256.Sum256(sql19)
	m = append(m, change{Entry{19, "metadata", hex.EncodeToString(sum19[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql19)); return e }})
	sql20, err := sources.ReadFile("migrations/0020_record_lifecycle.sql")
	if err != nil {
		panic("migration: embedded 0020_record_lifecycle.sql unreadable")
	}
	sum20 := sha256.Sum256(sql20)
	m = append(m, change{Entry{20, "record lifecycle", hex.EncodeToString(sum20[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql20)); return e }})
	sql21, err := sources.ReadFile("migrations/0021_bulk_api.sql")
	if err != nil {
		panic("migration: embedded 0021_bulk_api.sql unreadable")
	}
	sum21 := sha256.Sum256(sql21)
	m = append(m, change{Entry{21, "bulk api", hex.EncodeToString(sum21[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql21)); return e }})
	sql22, err := sources.ReadFile("migrations/0022_data_load.sql")
	if err != nil {
		panic("migration: embedded 0022_data_load.sql unreadable")
	}
	sum22 := sha256.Sum256(sql22)
	m = append(m, change{Entry{22, "data load", hex.EncodeToString(sum22[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql22)); return e }})
	sql23, err := sources.ReadFile("migrations/0023_multi_currency.sql")
	if err != nil {
		panic("migration: embedded 0023_multi_currency.sql unreadable")
	}
	sum23 := sha256.Sum256(sql23)
	m = append(m, change{Entry{23, "multi-currency", hex.EncodeToString(sum23[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql23)); return e }})
	sql24, err := sources.ReadFile("migrations/0024_activities.sql")
	if err != nil {
		panic("migration: embedded 0024_activities.sql unreadable")
	}
	sum24 := sha256.Sum256(sql24)
	m = append(m, change{Entry{24, "activities and notes", hex.EncodeToString(sum24[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql24)); return e }})
	sql25, err := sources.ReadFile("migrations/0025_formula_types.sql")
	if err != nil {
		panic("migration: embedded 0025_formula_types.sql unreadable")
	}
	sum25 := sha256.Sum256(sql25)
	m = append(m, change{Entry{25, "formula result types", hex.EncodeToString(sum25[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql25)); return e }})
	sql26, err := sources.ReadFile("migrations/0026_validation_rules.sql")
	if err != nil {
		panic("migration: embedded 0026_validation_rules.sql unreadable")
	}
	sum26 := sha256.Sum256(sql26)
	m = append(m, change{Entry{26, "validation rules", hex.EncodeToString(sum26[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql26)); return e }})
	sql27, err := sources.ReadFile("migrations/0027_token_expiry_indexes.sql")
	if err != nil {
		panic("migration: embedded 0027_token_expiry_indexes.sql unreadable")
	}
	sum27 := sha256.Sum256(sql27)
	m = append(m, change{Entry{27, "token expiry indexes", hex.EncodeToString(sum27[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql27)); return e }})
	sql28, err := sources.ReadFile("migrations/0028_usage_limits.sql")
	if err != nil {
		panic("migration: embedded 0028_usage_limits.sql unreadable")
	}
	sum28 := sha256.Sum256(sql28)
	m = append(m, change{Entry{28, "usage limits", hex.EncodeToString(sum28[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql28)); return e }})
	sql29, err := sources.ReadFile("migrations/0029_account_hierarchy.sql")
	if err != nil {
		panic("migration: embedded 0029_account_hierarchy.sql unreadable")
	}
	sum29 := sha256.Sum256(sql29)
	m = append(m, change{Entry{29, "account hierarchy", hex.EncodeToString(sum29[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql29)); return e }})
	sql30, err := sources.ReadFile("migrations/0030_recently_viewed.sql")
	if err != nil {
		panic("migration: embedded 0030_recently_viewed.sql unreadable")
	}
	sum30 := sha256.Sum256(sql30)
	m = append(m, change{Entry{30, "recently viewed", hex.EncodeToString(sum30[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql30)); return e }})
	sql31, err := sources.ReadFile("migrations/0031_activity_email.sql")
	if err != nil {
		panic("migration: embedded 0031_activity_email.sql unreadable")
	}
	sum31 := sha256.Sum256(sql31)
	m = append(m, change{Entry{31, "activity email", hex.EncodeToString(sum31[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql31)); return e }})
	sql32, err := sources.ReadFile("migrations/0032_rollup_jobs.sql")
	if err != nil {
		panic("migration: embedded 0032_rollup_jobs.sql unreadable")
	}
	sum32 := sha256.Sum256(sql32)
	m = append(m, change{Entry{32, "roll-up jobs", hex.EncodeToString(sum32[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql32)); return e }})
	sql33, err := sources.ReadFile("migrations/0033_flow_storage.sql")
	if err != nil {
		panic("migration: embedded 0033_flow_storage.sql unreadable")
	}
	sum33 := sha256.Sum256(sql33)
	m = append(m, change{Entry{33, "flow storage", hex.EncodeToString(sum33[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql33)); return e }})
	sql34, err := sources.ReadFile("migrations/0034_flow_scheduled_items.sql")
	if err != nil {
		panic("migration: embedded 0034_flow_scheduled_items.sql unreadable")
	}
	sum34 := sha256.Sum256(sql34)
	m = append(m, change{Entry{34, "flow scheduled items", hex.EncodeToString(sum34[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql34)); return e }})
	sql35, err := sources.ReadFile("migrations/0035_assignment_rules.sql")
	if err != nil {
		panic("migration: embedded 0035_assignment_rules.sql unreadable")
	}
	sum35 := sha256.Sum256(sql35)
	m = append(m, change{Entry{35, "assignment rules", hex.EncodeToString(sum35[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql35)); return e }})
	sql36, err := sources.ReadFile("migrations/0036_flow_calls.sql")
	if err != nil {
		panic(err)
	}
	sum36 := sha256.Sum256(sql36)
	m = append(m, change{Entry{36, "flow calls", hex.EncodeToString(sum36[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql36)); return err }})
	sql37, err := sources.ReadFile("migrations/0037_workflow_rules.sql")
	if err != nil {
		panic(err)
	}
	sum37 := sha256.Sum256(sql37)
	m = append(m, change{Entry{37, "workflow rules", hex.EncodeToString(sum37[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql37)); return err }})
	sql38, err := sources.ReadFile("migrations/0038_flow_interviews.sql")
	if err != nil {
		panic(err)
	}
	sum38 := sha256.Sum256(sql38)
	m = append(m, change{Entry{38, "flow interviews", hex.EncodeToString(sum38[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql38)); return err }})
	sql39, err := sources.ReadFile("migrations/0039_email_templates.sql")
	if err != nil {
		panic("migration: embedded 0039_email_templates.sql unreadable")
	}
	sum39 := sha256.Sum256(sql39)
	m = append(m, change{Entry{39, "email templates", hex.EncodeToString(sum39[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, e := tx.Exec(ctx, string(sql39)); return e }})
	sql40, err := sources.ReadFile("migrations/0040_flow_delete_source.sql")
	if err != nil {
		panic(err)
	}
	sum40 := sha256.Sum256(sql40)
	m = append(m, change{Entry{40, "flow delete source", hex.EncodeToString(sum40[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql40)); return err }})
	sql41, err := sources.ReadFile("migrations/0041_flow_screen_source.sql")
	if err != nil {
		panic("migration: embedded 0041_flow_screen_source.sql unreadable")
	}
	sum41 := sha256.Sum256(sql41)
	m = append(m, change{Entry{41, "flow screen source", hex.EncodeToString(sum41[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql41)); return err }})
	sql42, err := sources.ReadFile("migrations/0042_process_items.sql")
	if err != nil {
		panic(err)
	}
	sum42 := sha256.Sum256(sql42)
	m = append(m, change{Entry{42, "process items", hex.EncodeToString(sum42[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql42)); return err }})
	sql43, err := sources.ReadFile("migrations/0043_person_accounts.sql")
	if err != nil {
		panic(err)
	}
	sum43 := sha256.Sum256(sql43)
	m = append(m, change{Entry{43, "person accounts", hex.EncodeToString(sum43[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql43)); return err }})
	sql44, err := sources.ReadFile("migrations/0044_approval_processes.sql")
	if err != nil {
		panic(err)
	}
	sum44 := sha256.Sum256(sql44)
	m = append(m, change{Entry{44, "approval processes", hex.EncodeToString(sum44[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql44)); return err }})
	sql45, err := sources.ReadFile("migrations/0045_load_written_at.sql")
	if err != nil {
		panic(err)
	}
	sum45 := sha256.Sum256(sql45)
	m = append(m, change{Entry{45, "load written at", hex.EncodeToString(sum45[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql45)); return err }})
	sql46, err := sources.ReadFile("migrations/0046_email_deliverability.sql")
	if err != nil {
		panic(err)
	}
	sum46 := sha256.Sum256(sql46)
	m = append(m, change{Entry{46, "email deliverability", hex.EncodeToString(sum46[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql46)); return err }})
	sql47, err := sources.ReadFile("migrations/0047_forecasting.sql")
	if err != nil {
		panic(err)
	}
	sum47 := sha256.Sum256(sql47)
	m = append(m, change{Entry{47, "forecasting", hex.EncodeToString(sum47[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql47)); return err }})
	sql48, err := sources.ReadFile("migrations/0048_territories.sql")
	if err != nil {
		panic(err)
	}
	sum48 := sha256.Sum256(sql48)
	m = append(m, change{Entry{48, "territories", hex.EncodeToString(sum48[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql48)); return err }})
	sql49, err := sources.ReadFile("migrations/0049_queued_single_email.sql")
	if err != nil {
		panic(err)
	}
	sum49 := sha256.Sum256(sql49)
	m = append(m, change{Entry{49, "queued single email", hex.EncodeToString(sum49[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql49)); return err }})
	sql50, err := sources.ReadFile("migrations/0050_query_indexes.sql")
	if err != nil {
		panic(err)
	}
	sum50 := sha256.Sum256(sql50)
	m = append(m, change{Entry{50, "query indexes", hex.EncodeToString(sum50[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql50)); return err }})
	sql51, err := sources.ReadFile("migrations/0051_rehearsal_tenants.sql")
	if err != nil {
		panic(err)
	}
	sum51 := sha256.Sum256(sql51)
	m = append(m, change{Entry{51, "rehearsal tenants", hex.EncodeToString(sum51[:]), false}, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, string(sql51)); return err }})
	return m

}
func history(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}) ([]Entry, error) {
	var exists bool
	if e := db.QueryRow(ctx, "SELECT to_regclass('sc_control.schema_migrations') IS NOT NULL").Scan(&exists); e != nil {
		return nil, e
	}
	if !exists {
		return nil, nil
	}
	rows, e := db.Query(ctx, "SELECT version,name,checksum FROM sc_control.schema_migrations ORDER BY version")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var r Entry
		if e = rows.Scan(&r.Version, &r.Name, &r.Checksum); e != nil {
			return nil, e
		}
		r.Applied = true
		out = append(out, r)
	}
	return out, rows.Err()
}

// historicalChecksums lists pre-fix checksums for migrations whose SQL later
// gained a guard skipping tenants without a catalog (#47) or, for 40, the
// 'screen' source it had dropped. Databases that already applied those
// versions keep passing CheckHead and Up without rewriting
// sc_control.schema_migrations.
var historicalChecksums = map[int64][]string{
	7:  {"bdcc4cb24b54a61b64ce77bc36ed521427ab7300c4a436b3d54c4362d417fa8d"},
	8:  {"0e3af41845e4f421a789ff34994c9bd44c6a88dfe84a13c12d9efb4302e8f935"},
	10: {"59f09ce71f373809f37fcd1608feabbe7d2a8bb9e38cdeed13fa7eb3a60b1b21"},
	11: {"f0dfabbe874322c22cededcb16abe13d62ce02e585141535aeb39408fafd0c1c"},
	15: {"df2d454fc051b96ead56599eb5676c003362a2a1f49ae8ff415428990d84dc82"},
	40: {"e9e2ead52272d92e3c4511c2d2246ed8dd0d3dabbeab038b71e2d7b3d9bb940c"},
}

func checksumMatches(version int64, recorded, current string) bool {
	if recorded == current {
		return true
	}
	for _, h := range historicalChecksums[version] {
		if recorded == h {
			return true
		}
	}
	return false
}

func checked(h []Entry) ([]change, error) {
	m := manifest()
	if len(h) > len(m) {
		return nil, errors.New("database migration version is newer than binary")
	}
	for i, r := range h {
		if r.Version != m[i].entry.Version || !checksumMatches(r.Version, r.Checksum, m[i].entry.Checksum) || r.Name != m[i].entry.Name {
			return nil, errors.New("database migration history gap or checksum mismatch")
		}
	}
	return m, nil
}
func Status(ctx context.Context, pool *pgxpool.Pool) ([]Entry, error) {
	h, e := history(ctx, pool)
	if e != nil {
		return nil, e
	}
	m, e := checked(h)
	if e != nil {
		return nil, e
	}
	out := []Entry{}
	for i, c := range m {
		r := c.entry
		r.Applied = i < len(h)
		out = append(out, r)
	}
	return out, nil
}
func CheckHead(ctx context.Context, pool *pgxpool.Pool) error {
	h, e := history(ctx, pool)
	if e != nil {
		return e
	}
	m, e := checked(h)
	if e != nil {
		return e
	}
	if len(h) != len(m) {
		return errors.New("database migration required: run salescompel migrate up with MIGRATION_DATABASE_URL")
	}
	return nil
}
func Up(ctx context.Context, pool *pgxpool.Pool) error { return up(ctx, pool, manifest()) }
func up(ctx context.Context, pool *pgxpool.Pool, changes []change) error {
	c, e := pool.Acquire(ctx)
	if e != nil {
		return e
	}
	defer c.Release()
	if _, e = c.Exec(ctx, "SELECT pg_advisory_lock($1)", LockID); e != nil {
		return e
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := c.Exec(cleanup, "SELECT pg_advisory_unlock($1)", LockID); err != nil {
			c.Conn().Close(cleanup)
		}
	}()
	h, e := history(ctx, c)
	if e != nil {
		return e
	}
	m, e := checked(h)
	if e != nil {
		return e
	}
	_ = m
	for _, v := range changes[len(h):] {
		tx, e := c.Begin(ctx)
		if e != nil {
			return e
		}
		e = func() error {
			defer tx.Rollback(context.Background())
			if _, e := tx.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS sc_control; CREATE TABLE IF NOT EXISTS sc_control.schema_migrations(version bigint PRIMARY KEY,name text NOT NULL,checksum text NOT NULL,applied_at timestamptz NOT NULL DEFAULT now())"); e != nil {
				return e
			}
			if e := v.run(ctx, tx); e != nil {
				return e
			}
			if _, e := tx.Exec(ctx, "INSERT INTO sc_control.schema_migrations(version,name,checksum) VALUES($1,$2,$3)", v.entry.Version, v.entry.Name, v.entry.Checksum); e != nil {
				return e
			}
			return tx.Commit(ctx)
		}()
		if e != nil {
			return fmt.Errorf("migration %d failed: %w", v.entry.Version, e)
		}
	}
	return nil
}

// Quote permits generated identifiers only; user values are always parameters.
func Quote(parts ...string) string { return pgx.Identifier(parts).Sanitize() }
