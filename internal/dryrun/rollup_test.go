package dryrun

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/migration"
)

// rollupCheck runs the real metadeploy.Check on a bundle that adds
// Master__c, Detail__c (master-detail to Master__c, Amount__c, formula
// Calc__c) and Master__c.Total__c with the summary members given, then
// classifies the result. stubCheck stores every Summary field, so it cannot
// tell a supported, unsupported and invalid roll-up apart.
func rollupCheck(t *testing.T, members string) MetadataView {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("dryrunrollup%d", time.Now().UnixNano())
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "insert into tenants(id) values($1)", tenant); err != nil {
			return err
		}
		_, err := metadata.SeedTenant(ctx, tx, tenant)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	el := func(name, value string) string { return "<" + name + ">" + value + "</" + name + ">" }
	object := func(label, sharing, fields string) string {
		return "<CustomObject>" + el("label", label) + el("pluralLabel", label+"s") +
			"<nameField><label>Name</label><type>Text</type></nameField>" + el("sharingModel", sharing) + fields + "</CustomObject>"
	}
	detail := "<fields><fullName>Master__c</fullName><label>Master</label><type>MasterDetail</type><referenceTo>Master__c</referenceTo><relationshipName>Details</relationshipName></fields>" +
		"<fields><fullName>Amount__c</fullName><label>Amount</label><type>Number</type><precision>18</precision><scale>2</scale></fields>" +
		"<fields><fullName>Calc__c</fullName><label>Calc</label><type>Number</type><precision>18</precision><scale>2</scale><formula>1</formula></fields>"
	total := "<fields><fullName>Total__c</fullName><label>Total</label><type>Summary</type>" + members + "</fields>"
	manifest := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "CustomObject", Members: []string{"*"}}}}
	files := map[string]string{
		"package.xml":              string(manifest.Marshal()),
		"objects/Master__c.object": object("Master", "ReadWrite", total),
		"objects/Detail__c.object": object("Detail", "ControlledByParent", detail),
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for path, data := range files {
		f, err := w.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	r, err := (&metadeploy.Engine{Pool: pool}).Check(ctx, tx, tenant, "", b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if r.ErrorMessage != "" {
		t.Fatal(r.ErrorMessage)
	}
	return ClassifyMetadata(r, nil, "", nil)
}

// rollupItems are the items of Master__c.Total__c.
func rollupItems(v MetadataView) []Item {
	var out []Item
	for _, it := range v.Items {
		if it.Name == "Master__c.Total__c" {
			out = append(out, it)
		}
	}
	return out
}

func TestDryRunRollupSupported(t *testing.T) {
	v := rollupCheck(t, "<summaryForeignKey>Detail__c.Master__c</summaryForeignKey><summarizedField>Detail__c.Amount__c</summarizedField><summaryOperation>sum</summaryOperation>")
	items := rollupItems(v)
	if len(items) != 1 || items[0].Classification != Supported || items[0].Code == "rollup-not-live" {
		t.Fatalf("%+v", items)
	}
}

func TestDryRunRollupUnsupported(t *testing.T) {
	v := rollupCheck(t, "<summaryForeignKey>Detail__c.Master__c</summaryForeignKey><summarizedField>Detail__c.Calc__c</summarizedField><summaryOperation>sum</summaryOperation>")
	items := rollupItems(v)
	want := Codes["rollup-not-live"] + " Reason: the summarized field is a formula or a roll-up."
	if len(items) != 1 || items[0].Code != "rollup-not-live" || items[0].Classification != StoredNotEnforced || items[0].Message != want {
		t.Fatalf("%+v", items)
	}
}

func TestDryRunRollupInvalid(t *testing.T) {
	v := rollupCheck(t, "<summaryForeignKey>Detail__c.Master__c</summaryForeignKey><summaryOperation>count</summaryOperation>"+
		"<summaryFilterItems><field>Detail__c.Amount__c</field><operation>within</operation><value>1</value></summaryFilterItems>")
	items := rollupItems(v)
	if len(items) != 1 || items[0].Code != "metadata-refused" || items[0].Classification != Unsupported || !strings.Contains(items[0].Message, "within") {
		t.Fatalf("%+v", items)
	}
}

// TestDryRunRollupDataColumn: a supported roll-up is still a computed
// field, so its data column is dropped (computed-value-dropped in data.go).
func TestDryRunRollupDataColumn(t *testing.T) {
	v := rollupCheck(t, "<summaryForeignKey>Detail__c.Master__c</summaryForeignKey><summaryOperation>count</summaryOperation>")
	if items := rollupItems(v); len(items) != 1 || items[0].Classification != Supported {
		t.Fatalf("%+v", items)
	}
	if !v.Computed["master__c.total__c"] {
		t.Fatal("Master__c.Total__c is not computed")
	}
}
