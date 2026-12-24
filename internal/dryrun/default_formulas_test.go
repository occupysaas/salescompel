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

// defaultCheck runs the real metadeploy.Check on a bundle that adds the
// given fields to Account, in a fresh tenant, and classifies the result.
func defaultCheck(t *testing.T, fields string) MetadataView {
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
	tenant := fmt.Sprintf("dryrundefault%d", time.Now().UnixNano())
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
	manifest := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "CustomField", Members: []string{"Account.Ok__c", "Account.Later__c", "Account.Bad__c"}}}}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for path, data := range map[string]string{
		"package.xml":            string(manifest.Marshal()),
		"objects/Account.object": "<CustomObject>" + fields + "</CustomObject>",
	} {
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

// itemsOf are the items named name.
func itemsOf(v MetadataView, name string) []Item {
	var out []Item
	for _, it := range v.Items {
		if it.Name == name {
			out = append(out, it)
		}
	}
	return out
}

func textField(name, defaultValue string) string {
	return "<fields><fullName>" + name + "</fullName><label>" + strings.TrimSuffix(name, "__c") +
		"</label><type>Text</type><length>80</length><defaultValue>" + strings.ReplaceAll(defaultValue, "&", "&amp;") + "</defaultValue></fields>"
}

// TestDryRunDefaultFormulas: a default the engine accepts is supported, one
// it keeps stored for a later plan's feature is formula-not-live with the
// check's reason, and one with a formula error is refused.
func TestDryRunDefaultFormulas(t *testing.T) {
	v := defaultCheck(t, textField("Ok__c", `"x"&$User.FirstName`)+textField("Later__c", "GEOLOCATION(1,2)")+textField("Bad__c", `"x"&`))
	if items := itemsOf(v, "Account.Ok__c"); len(items) != 1 || items[0].Classification != Supported || items[0].Severity != Info {
		t.Errorf("accepted: %+v", items)
	}
	later := itemsOf(v, "Account.Later__c")
	if len(later) != 1 || later[0].Code != "formula-not-live" || later[0].Classification != StoredNotEnforced || later[0].Severity != Blocker ||
		!strings.Contains(later[0].Message, "not applied") || !strings.Contains(later[0].Message, "GEOLOCATION") {
		t.Errorf("stored: %+v", later)
	}
	if bad := itemsOf(v, "Account.Bad__c"); len(bad) != 1 || bad[0].Code != "metadata-refused" || bad[0].Classification != Unsupported {
		t.Errorf("refused: %+v", bad)
	}
}

// TestStoredDefaultOnlyForDefaultInfo: only the deploy check's stored-default
// Info message makes an applied field a blocker; another Info message, or
// the same text on another type, does not.
func TestStoredDefaultOnlyForDefaultInfo(t *testing.T) {
	const text = "The default value is stored by SalesCompel and returned on retrieve; not applied. Reason."
	applied := func(kind, problem string) metadeploy.Checked {
		return metadeploy.Checked{Component: mdapi.Component{Type: kind, FullName: "Account.F__c", FileName: "objects/Account.object"},
			Outcome: metadeploy.OutcomeApplied, Messages: []mdapi.DeployMessage{{ProblemType: "Info", Problem: problem}}}
	}
	v := ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{applied("CustomField", text)}}, nil, "", nil)
	if len(v.Items) != 1 || v.Items[0].Code != "formula-not-live" || v.Items[0].Message != text {
		t.Fatalf("stored default: %v", codes(v.Items))
	}
	for _, c := range []metadeploy.Checked{applied("CustomField", "Calculated by SalesCompel."), applied("ValidationRule", text)} {
		v = ClassifyMetadata(metadeploy.CheckResult{Components: []metadeploy.Checked{c}}, nil, "", nil)
		for _, it := range v.Items {
			if it.Code == "formula-not-live" {
				t.Errorf("%s %v: %v", c.Component.Type, c.Messages, codes(v.Items))
			}
		}
	}
}
