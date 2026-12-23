package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/load"
	"salescompel/internal/recordid"
)

func rid(base string) string { return base + recordid.Checksum(base) }

// rehearsalInput is an export ZIP of made-up rows that fills every kind of table a
// tenant's delete has to order, and the metadata of a custom object.
func rehearsalInput(t *testing.T) (export, metadata string) {
	t.Helper()
	const ns = ` xmlns="http://soap.sforce.com/2006/04/metadata"`
	acct, con, opp := rid("001000000000Rh1"), rid("003000000000Rh1"), rid("006000000000Rh1")
	std, prod, entry, quote := rid("01s000000000Rh1"), rid("01t000000000Rh1"), rid("01u000000000Rh1"), rid("0Q0000000000Rh1")
	gadget := rid("a00000000000Rh1")
	doc, ver, att := rid("069000000000Rh1"), rid("068000000000Rh1"), rid("00P000000000Rh1")
	export = writeZip(t, map[string]string{
		"Account.csv":             "Id,Name,Region__c,Main_Deal__c\n" + acct + ",Acme," + gadget + "," + opp + "\n",
		"Contact.csv":             "Id,LastName,AccountId\n" + con + ",Member," + acct + "\n",
		"Lead.csv":                "Id,LastName,Company\n" + rid("00Q000000000Rh1") + ",Prospect,Globex\n",
		"Campaign.csv":            "Id,Name,Main_Contact__c\n" + rid("701000000000Rh1") + ",Drive," + con + "\n",
		"Pricebook2.csv":          "Id,Name,IsStandard\n" + std + ",Standard,true\n",
		"Product2.csv":            "Id,Name,IsActive\n" + prod + ",Widget,true\n",
		"PricebookEntry.csv":      "Id,Pricebook2Id,Product2Id,UnitPrice,IsActive\n" + entry + "," + std + "," + prod + ",100,true\n",
		"Opportunity.csv":         "Id,Name,StageName,CloseDate,AccountId,Pricebook2Id\n" + opp + ",Deal,Qualify,2030-12-31," + acct + "," + std + "\n",
		"OpportunityLineItem.csv": "Id,OpportunityId,PricebookEntryId,Quantity,UnitPrice\n" + rid("00k000000000Rh1") + "," + opp + "," + entry + ",2,50\n",
		"Quote.csv":               "Id,Name,OpportunityId,Pricebook2Id\n" + quote + ",Q," + opp + "," + std + "\n",
		"QuoteLineItem.csv":       "Id,QuoteId,PricebookEntryId,Quantity,UnitPrice\n" + rid("0QL000000000Rh1") + "," + quote + "," + entry + ",2,50\n",
		"Task.csv":                "Id,Subject,Status,Priority,WhatId\n" + rid("00T000000000Rh1") + ",Call,Not Started,Normal," + acct + "\n",
		"Event.csv":               "Id,Subject,StartDateTime,EndDateTime\n" + rid("00U000000000Rh1") + ",Meet,2030-01-01T10:00:00.000Z,2030-01-01T11:00:00.000Z\n",
		"Note.csv":                "Id,Title,ParentId\n" + rid("002000000000Rh1") + ",Memo," + acct + "\n",
		"Attachment.csv":          "Id,ParentId,Name,ContentType\n" + att + "," + acct + ",a.txt,text/plain\n",
		"Attachments/" + att:      "attachment body",
		"ContentDocument.csv":     "Id,Title\n" + doc + ",Doc\n",
		"ContentVersion.csv":      "Id,ContentDocumentId,VersionNumber,Title,PathOnClient\n" + ver + "," + doc + ",1,Doc,doc.txt\n",
		"ContentVersion/" + ver:   "file body",
		"Gadget__c.csv":           "Id,Name,Parent__c\n" + gadget + ",Gizmo,\n" + rid("a00000000000Rh2") + ",Part," + gadget + "\n",
	})
	metadata = writeZip(t, map[string]string{
		"package.xml": `<?xml version="1.0" encoding="UTF-8"?><Package` + ns + `><types><members>Gadget__c</members><name>CustomObject</name></types><types><members>Account.Region__c</members><members>Account.Main_Deal__c</members><members>Campaign.Main_Contact__c</members><name>CustomField</name></types><version>65.0</version></Package>`,
		"objects/Gadget__c.object": `<?xml version="1.0" encoding="UTF-8"?><CustomObject` + ns + `><label>Gadget</label><pluralLabel>Gadgets</pluralLabel>` +
			`<nameField><label>Name</label><type>Text</type></nameField><deploymentStatus>Deployed</deploymentStatus><sharingModel>ReadWrite</sharingModel>` +
			lookupXML("Parent__c", "Gadget__c", "Parts", "<deleteConstraint>Restrict</deleteConstraint>") + `</CustomObject>`,
		// Account and Opportunity refer to each other, and a campaign keeps the contact of an account.
		"objects/Account.object": `<?xml version="1.0" encoding="UTF-8"?><CustomObject` + ns + `>` + lookupXML("Region__c", "Gadget__c", "Accounts", "<deleteConstraint>Restrict</deleteConstraint>") +
			lookupXML("Main_Deal__c", "Opportunity", "Main_Accounts", "<deleteConstraint>Restrict</deleteConstraint>") + `</CustomObject>`,
		"objects/Campaign.object": `<?xml version="1.0" encoding="UTF-8"?><CustomObject` + ns + `>` + lookupXML("Main_Contact__c", "Contact", "Campaigns_Kept", "<deleteConstraint>Restrict</deleteConstraint>") + `</CustomObject>`,
	})
	return export, metadata
}

func lookupXML(name, to, children, more string) string {
	return "<fields><fullName>" + name + "</fullName><label>" + name[:len(name)-3] + "</label><type>Lookup</type><referenceTo>" + to + "</referenceTo><relationshipLabel>" + children +
		"</relationshipLabel><relationshipName>" + children + "</relationshipName>" + more + "</fields>"
}

func writeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "input.zip")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// tenantRows counts tenant's rows in every table of the database that has a
// tenant_id column, so a table added later is covered too.
func tenantRows(t *testing.T, s *Store, tenant string) map[string]int {
	t.Helper()
	ctx := t.Context()
	rows, err := s.pool.Query(ctx, `SELECT c.oid::regclass::text FROM pg_class c JOIN pg_attribute a ON a.attrelid=c.oid AND a.attname='tenant_id' AND NOT a.attisdropped
		JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.relkind IN ('r','p') AND left(n.nspname,3)<>'pg_' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, table := range tables {
		var n int
		err := s.pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE tenant_id=$1", tenant).Scan(&n)
		if err != nil {
			t.Fatal(table, err)
		}
		if n > 0 {
			out[table] = n
		}
	}
	return out
}

func customTables(t *testing.T, s *Store, tenant string) []string {
	t.Helper()
	rows, err := s.pool.Query(t.Context(), `SELECT c.oid::regclass::text FROM pg_class c JOIN sc_catalog.objects o ON o.physical_table=c.relname AND o.physical_schema='sc_records'
		WHERE o.tenant_id=$1 AND c.relkind='r' ORDER BY 1`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// customColumns lists tenant's custom columns on the tables that all tenants
// share, as table.column.
func customColumns(t *testing.T, s *Store, tenant string) []string {
	t.Helper()
	rows, err := s.pool.Query(t.Context(), `SELECT o.physical_table||'.'||f.physical_column FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.id=f.object_id
		WHERE f.tenant_id=$1 AND o.physical_schema='public' AND f.physical_column ~ '^f_[0-9a-f]{32}$' ORDER BY 1`, tenant)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// presentColumns counts those of columns that a live or bin table has.
func presentColumns(t *testing.T, s *Store, columns []string) (n int) {
	t.Helper()
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname IN ('public','sc_bin') AND c.relkind='r' AND NOT a.attisdropped AND c.relname||'.'||a.attname=ANY($1)`, columns).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeleteRehearsalTenant(t *testing.T) {
	s := testStore(t)
	setTestBlobStore(t, s)
	ctx := t.Context()
	gone, admin := rehearsalTenant(t, s)
	kept, _ := rehearsalTenant(t, s)
	export, zipPath := rehearsalInput(t)
	for _, tenant := range []string{gone, kept} {
		res, err := s.Load(ctx, LoadOptions{Tenant: tenant, Inputs: []string{export}, Metadata: zipPath, SourceOrg: "00D000000000001AAA", Out: filepath.Join(t.TempDir(), "out"), AcceptBlockers: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range res.Report.Objects {
			if len(o.Failed) > 0 || len(o.Skipped) > 0 {
				t.Errorf("%s %s: failed %v skipped %v", o.Object, o.Phase, o.Failed, o.Skipped)
			}
		}
	}
	before, tables := tenantRows(t, s, gone), customTables(t, s, gone)
	for _, table := range []string{"attachments", "content_versions", "campaigns", "events", "leads", "notes", "opportunities", "opportunity_line_items", "quote_line_items", "quotes", "tasks", "sc_files.blobs"} {
		if before[table] == 0 {
			t.Fatalf("%s holds nothing to delete", table)
		}
	}
	columns, keptColumns := customColumns(t, s, gone), customColumns(t, s, kept)
	if len(columns) < 3 || presentColumns(t, s, columns) != 2*len(columns) {
		t.Fatalf("custom columns %v, want each in a live and a bin table", columns)
	}
	if len(tables) != 2 {
		t.Fatalf("custom tables %v, want a live and a bin table", tables)
	}
	other := fmt.Sprint(tenantRows(t, s, kept))

	t.Run("only rehearsals", func(t *testing.T) {
		ordinary := dryTenant(t, s).Tenant
		rows := fmt.Sprint(tenantRows(t, s, ordinary))
		for _, tenant := range []string{ordinary, "no-such-tenant"} {
			if err := s.DeleteRehearsalTenant(ctx, tenant); !errors.Is(err, ErrNotRehearsal) {
				t.Fatalf("%s: %v", tenant, err)
			}
		}
		if got := fmt.Sprint(tenantRows(t, s, ordinary)); got != rows {
			t.Fatalf("ordinary tenant changed:\n%s\n%s", rows, got)
		}
	})
	t.Run("not while loading", func(t *testing.T) {
		unlock, err := load.LockTenant(ctx, s.pool, gone)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		if err := s.DeleteRehearsalTenant(ctx, gone); !errors.Is(err, load.ErrAlreadyRunning) {
			t.Fatal(err)
		}
		if got := tenantRows(t, s, gone); fmt.Sprint(got) != fmt.Sprint(before) {
			t.Fatal("rows changed")
		}
	})
	t.Run("a busy server", func(t *testing.T) {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(739102)"); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteRehearsalTenant(ctx, gone); err == nil || !strings.Contains(err.Error(), "run the cleanup again") {
			t.Fatal(err)
		}
	})
	t.Run("other tenants can work, and a stopped cleanup can go on", func(t *testing.T) {
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(ctx, "SELECT FROM public.leads WHERE tenant_id=$1 FOR UPDATE", gone); err != nil {
			t.Fatal(err)
		}
		var pid int
		if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			t.Fatal(err)
		}
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- s.DeleteRehearsalTenant(cctx, gone) }()
		deadline := time.Now().Add(time.Minute)
		for waiting := false; !waiting; time.Sleep(20 * time.Millisecond) {
			if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				t.Fatalf("cleanup ended early: %v", err)
			default:
			}
			if time.Now().After(deadline) {
				t.Fatal("cleanup never reached the rows")
			}
		}
		// The rows are being deleted now, however long that takes.
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			var free bool
			if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock_shared(739102)").Scan(&free); err != nil || !free {
				t.Errorf("record requests would wait: %v %v", free, err)
			}
			_, err := tx.Exec(ctx, "LOCK TABLE public.accounts,public.contacts,public.opportunities IN ROW EXCLUSIVE MODE NOWAIT")
			return err
		}); err != nil {
			t.Error(err)
		}
		cancel()
		if err := <-done; err == nil {
			t.Fatal("a stopped cleanup reported success")
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		var active int
		if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM public.users WHERE tenant_id=$1 AND active", gone).Scan(&active); err != nil || active != 0 {
			t.Fatalf("%d users can still sign in (%v)", active, err)
		}
	})
	t.Run("everything goes", func(t *testing.T) {
		if err := s.DeleteRehearsalTenant(ctx, gone); err != nil {
			t.Fatal(err)
		}
		if left := tenantRows(t, s, gone); len(left) != 0 {
			t.Fatalf("rows left: %v", left)
		}
		if n := presentColumns(t, s, columns); n != 0 {
			t.Fatalf("%d custom columns are still there", n)
		}
		if n := presentColumns(t, s, keptColumns); n != 2*len(keptColumns) {
			t.Fatalf("the other tenant has %d custom columns left", n)
		}
		for _, table := range tables {
			var there bool
			if err := s.pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&there); err != nil || there {
				t.Fatalf("%s is still there (%v)", table, err)
			}
		}
		if got := fmt.Sprint(tenantRows(t, s, kept)); got != other {
			t.Fatalf("the other tenant changed:\n%s\n%s", other, got)
		}
		if n := len(customTables(t, s, kept)); n != 2 {
			t.Fatalf("the other tenant has %d custom tables", n)
		}
		again, err := s.CreateRehearsalTenant(ctx, gone)
		if err != nil || again != admin {
			t.Fatalf("the name is not free again: %q %v", again, err)
		}
	})
	for _, tenant := range []string{gone, kept} {
		if err := s.DeleteRehearsalTenant(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
}

// Without this order a delete only works while PostgreSQL happens to run the
// cascades in a lucky one.
func TestRestrictedTables(t *testing.T) {
	for _, c := range []struct {
		name string
		keys []foreignKey
		want []string
	}{
		{"children first", []foreignKey{{"b", "a", true}, {"c", "b", true}}, []string{"c", "b"}},
		// Deleting a's rows deletes b's, which c's rows would stop.
		{"through a cascade", []foreignKey{{"a", "x", true}, {"b", "a", false}, {"c", "b", true}}, []string{"c", "a"}},
		{"itself", []foreignKey{{"a", "a", true}, {"a", "x", true}}, []string{"a"}},
		{"only cascades", []foreignKey{{"b", "a", false}}, nil},
		{"a circle ends", []foreignKey{{"a", "b", true}, {"b", "a", true}}, []string{"b", "a"}},
	} {
		if got := restrictedTables(c.keys); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
