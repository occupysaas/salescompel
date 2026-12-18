package runlog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/mail"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

const (
	// deliverySource marks failures to send a flow's own email. They never
	// cause an error email, which could fail the same way.
	deliverySource = "email-delivery"

	mailFromName    = "SalesCompel flow errors"
	mailPerHour     = 10  // error emails for one flow version
	mailFailures    = 50  // failures listed in one email
	mailSubjectSize = 200 // characters
	mailErrorSize   = 1000
)

// Mail is the state of the transport that error emails go out by. The zero
// value means that email is off.
type Mail struct {
	Enabled      bool
	EnvelopeFrom string
}

// Record logs failures and queues one error email for each flow version
// among them, in tx. The log entries say what became of the email: queued,
// off, no-recipient or capped.
func Record(ctx context.Context, tx pgx.Tx, tenant string, fs []records.FlowFailure, m Mail) error {
	byVersion := make(map[string][]records.FlowFailure)
	for _, f := range fs {
		if f.Source != deliverySource {
			byVersion[f.VersionID] = append(byVersion[f.VersionID], f)
		}
	}
	status := make(map[string]string, len(byVersion))
	// The sorted order keeps two transactions from taking the versions' locks
	// in opposite orders.
	for _, version := range slices.Sorted(maps.Keys(byVersion)) {
		if !m.Enabled {
			status[version] = "off"
			continue
		}
		var err error
		if status[version], err = queueMail(ctx, tx, cleanText(tenant), byVersion[version], m.EnvelopeFrom); err != nil {
			return fmt.Errorf("queue flow error email: %w", err)
		}
	}
	return Insert(ctx, tx, tenant, fs, status)
}

// queueMail queues one email about failures of one flow version and returns
// their email status, "" when the flow is deleted.
func queueMail(ctx context.Context, tx pgx.Tx, tenant string, fs []records.FlowFailure, envelopeFrom string) (string, error) {
	definition, version := cleanText(fs[0].DefinitionID), cleanText(fs[0].VersionID)
	var deployer, zone string
	var to []string
	err := tx.QueryRow(ctx, `SELECT coalesce(u.email,''),coalesce(c.time_zone_sid_key,'UTC'),coalesce(s.error_recipients,'{}')
 FROM sc_catalog.flow_definitions d
 LEFT JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.definition_id)=(d.tenant_id,d.id) AND v.id=$3
 LEFT JOIN sc_setup.users u ON u.tenant_id=d.tenant_id AND u.id=v.deployed_by AND u.is_active
 LEFT JOIN sc_catalog.settings c ON c.tenant_id=d.tenant_id
 LEFT JOIN sc_flow.settings s ON s.tenant_id=d.tenant_id
 WHERE d.tenant_id=$1 AND d.id=$2`, tenant, definition, version).Scan(&deployer, &zone, &to)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	from := envelopeFrom
	if from == "" {
		from = deployer
	}
	if len(to) == 0 {
		to = []string{deployer}
	}
	id, err := recordid.New("0EO")
	if err != nil {
		return "", err
	}
	msg := mail.Message{FromName: mailFromName, FromAddress: from, To: to, MessageID: "<" + id + "@salescompel>",
		Subject: truncate("Error in flow "+oneLine(fs[0].FlowName), mailSubjectSize)}
	// A missing or unusable address is the same as no recipient.
	if msg.Validate() != nil {
		return "no-recipient", nil
	}
	now := fs[0].At
	for _, f := range fs {
		if f.At.After(now) {
			now = f.At
		}
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text||' '||$2::text,71))", tenant, version); err != nil {
		return "", err
	}
	var recent int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM sc_flow.email_outbox WHERE tenant_id=$1 AND kind='error' AND version_id=$2 AND created_at>$3", tenant, version, now.Add(-time.Hour)).Scan(&recent); err != nil {
		return "", err
	}
	if recent >= mailPerHour {
		return "capped", nil
	}
	if msg.Text, err = mailText(ctx, tx, tenant, fs, flow.OrgLocation(zone)); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,definition_id,version_id,version_number,flow_name,due_at,created_at,updated_at)
 VALUES($1,$2,'error',$3,$4,$5,$6,$7,$8,$9,$9,$9)`, tenant, id, msg, len(to), definition, version, fs[0].Version, cleanText(fs[0].FlowName), now)
	return "queued", err
}

// mailText is the plain-text body: the flow, then each failure.
func mailText(ctx context.Context, tx pgx.Tx, tenant string, fs []records.FlowFailure, zone *time.Location) (string, error) {
	shown := fs[:min(len(fs), mailFailures)]
	ids := make([]string, 0, len(shown))
	for _, f := range shown {
		ids = append(ids, cleanText(f.RunAs))
	}
	rows, err := tx.Query(ctx, "SELECT id,coalesce(name,username) FROM sc_setup.users WHERE tenant_id=$1 AND id=ANY($2::text[])", tenant, ids)
	if err != nil {
		return "", err
	}
	names := map[string]string{}
	var id, name string
	if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil }); err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Flow: %s\nVersion: %d\nFailed interviews: %d\nTimes are in %s.\n", oneLine(fs[0].FlowName), fs[0].Version, len(fs), zone)
	for i, f := range shown {
		element, record, user := "none (the flow didn't start)", "none", oneLine(f.RunAs)
		if f.Element != "" {
			element = fmt.Sprintf("%s (%s)", oneLine(f.Element), oneLine(f.ElementKind))
		}
		if f.RecordID != "" {
			record = oneLine(f.RecordID)
		}
		if n := names[cleanText(f.RunAs)]; n != "" {
			user = fmt.Sprintf("%s (%s)", oneLine(n), user)
		}
		fmt.Fprintf(&b, "\n%d. %s\n   Element: %s\n   Error: %s\n   Record: %s\n   User: %s\n", i+1,
			f.At.In(zone).Format("2006-01-02 15:04:05 MST"), element, truncate(oneLine(f.Code)+": "+oneLine(f.Message), mailErrorSize), record, user)
	}
	if more := len(fs) - len(shown); more > 0 {
		fmt.Fprintf(&b, "\nand %d more; see Setup\n", more)
	}
	return b.String(), nil
}

// oneLine makes text from a flow or a user safe in a header and in one line
// of the body: line breaks and other control characters become spaces.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "�")))
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
