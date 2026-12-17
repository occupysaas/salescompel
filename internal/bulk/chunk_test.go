package bulk_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/bulk"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/platform"
	"salescompel/internal/records"
	"salescompel/internal/validation"
)

type chunkFixture struct {
	t     *testing.T
	store *platform.Store
	p     platform.Principal
}

func newChunkFixture(t *testing.T) chunkFixture {
	t.Helper()
	ctx := t.Context()
	url := os.Getenv("TEST_DATABASE_URL")
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	operator, err := platform.OpenOperator(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer operator.Close()
	tenant := fmt.Sprintf("chunk%d", time.Now().UnixNano())
	user, err := operator.CreateUser(ctx, tenant, tenant+"@example.invalid", "chunk-test-password", "admin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant)
		if err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"Master__c", "Detail__c"} {
		o, err := metadata.CreateObject(ctx, pool, tenant, metadata.ObjectInput{Name: name, Label: "Fixture", PluralLabel: "Fixtures"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, err := pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+o.TableSQL()+" CASCADE")
			if err != nil {
				t.Error(err)
			}
		})
	}
	for _, field := range []metadata.FieldInput{
		{Object: "Detail__c", Name: "Parent__c", Label: "Parent", Type: "MasterDetail", ReferenceTo: "Master__c"},
		{Object: "Master__c", Name: "Lines__c", Label: "Lines", Type: "RollupSummary", Summary: &metadata.Summary{Detail: "Detail__c", ForeignKey: "Parent__c", Operation: "count"}},
	} {
		if _, err := metadata.CreateField(ctx, pool, tenant, field); err != nil {
			t.Fatal(err)
		}
	}
	err = metadata.OwnerTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
		if err != nil {
			return err
		}
		problems, err := validation.Save(ctx, tx, &snap, tenant, user, validation.Rule{Object: "Master__c", Name: "NoDetailsOnB", Active: true, Formula: `AND(Name = "B", Lines__c > 0)`, Message: "details forbidden", DisplayField: "Lines__c"})
		if len(problems) > 0 {
			return fmt.Errorf("master rule: %v", problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := platform.OpenRuntime(ctx, platform.StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	t.Cleanup(records.ObserveStagesForTest(nil))
	return chunkFixture{t, s, platform.Principal{Tenant: tenant, User: user}}
}

func (f chunkFixture) master(name string) string {
	f.t.Helper()
	id, err := f.store.Create(f.t.Context(), f.p, "Master__c", map[string]any{"Name": name})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f chunkFixture) lines(id string, want int) {
	f.t.Helper()
	res, err := f.store.Query(f.t.Context(), f.p, "SELECT Lines__c FROM Master__c WHERE Id = '"+id+"'", 1)
	if err != nil || len(res.Records) != 1 || fmt.Sprint(res.Records[0]["Lines__c"]) != fmt.Sprint(want) {
		f.t.Fatalf("want %d detail rows, got %v, %v", want, res.Records, err)
	}
}

func (f chunkFixture) ingest(rows string) bulk.Job {
	f.t.Helper()
	ctx, svc := f.t.Context(), f.store.Bulk()
	j, err := svc.Create(ctx, f.p, bulk.JobSpec{Kind: bulk.KindIngest, Operation: "insert", Object: "Detail__c"})
	if err != nil {
		f.t.Fatal(err)
	}
	if err = svc.Upload(ctx, f.p, j.ID, strings.NewReader("Name,Parent__c\n"+rows)); err != nil {
		f.t.Fatal(err)
	}
	j, err = svc.SetState(ctx, f.p, bulk.KindIngest, j.ID, bulk.StateUploadComplete)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = svc.ProcessIngest(ctx, &j, nil); err != nil {
		f.t.Fatal(err)
	}
	if j.State != bulk.StateJobComplete {
		f.t.Fatal(j)
	}
	return j
}

func (f chunkFixture) results(j bulk.Job, kind bulk.ResultKind) string {
	f.t.Helper()
	var b strings.Builder
	if err := f.store.Bulk().IngestResults(f.t.Context(), f.p, j.ID, kind, &b); err != nil {
		f.t.Fatal(err)
	}
	return b.String()
}

func TestBulkChunkBoundaries(t *testing.T) {
	f := newChunkFixture(t)
	a := f.master("A")
	calls := 0
	records.RegisterSlot(records.StageAfterSaveFlows, "Master__c", func(context.Context, *records.Automation, records.SlotRow) error {
		calls++
		return nil
	})
	j := f.ingest(strings.Repeat("good,"+a+"\n", 401))
	if calls != 3 || j.RecordsProcessed != 401 || j.RecordsFailed != 0 {
		t.Fatal(calls, j)
	}
	f.lines(a, 401)
}

func TestBulkMasterFailureInChunk(t *testing.T) {
	f := newChunkFixture(t)
	a, b := f.master("A"), f.master("B")
	j := f.ingest(strings.Repeat("good,"+a+"\n", 199) + "bad," + b + "\n")
	if j.RecordsProcessed != 200 || j.RecordsFailed != 1 {
		t.Fatal(j)
	}
	want := `"sf__Id","sf__Error",Name,Parent__c` + "\n" + `"","FIELD_CUSTOM_VALIDATION_EXCEPTION:details forbidden:Lines__c --","bad","` + b + "\"\n"
	if failed := f.results(j, bulk.ResultFailed); failed != want {
		t.Fatal(failed)
	}
	if got := strings.Count(f.results(j, bulk.ResultSuccessful), "\n") - 1; got != 199 {
		t.Fatalf("got %d successful rows", got)
	}
	f.lines(a, 199)
	f.lines(b, 0)
}

func TestBulkChunkLimit(t *testing.T) {
	f := newChunkFixture(t)
	a := f.master("A")
	calls := 0
	records.RegisterSlot(records.StageAfterSaveFlows, "Detail__c", func(context.Context, *records.Automation, records.SlotRow) error {
		calls++
		if calls == 2 {
			return &records.LimitError{Message: "Too many SOQL queries: 101"}
		}
		return nil
	})
	f.store.Bulk().ChunkSize = 2
	j := f.ingest("first," + a + "\nlimit," + a + "\nnext chunk," + a + "\n")
	if j.RecordsProcessed != 3 || j.RecordsFailed != 2 {
		t.Fatal(j)
	}
	if failed := f.results(j, bulk.ResultFailed); strings.Count(failed, "LIMIT_EXCEEDED:Too many SOQL queries: 101:--") != 2 {
		t.Fatal(failed)
	}
	if success := f.results(j, bulk.ResultSuccessful); !strings.Contains(success, "next chunk") {
		t.Fatal(success)
	}
	f.lines(a, 1)
}

func TestBulkChunkResetsLimits(t *testing.T) {
	f := newChunkFixture(t)
	id := f.master("A")
	rows, queries := 0, 0
	records.RegisterSlot(records.StageAfterSaveFlows, "Detail__c", func(ctx context.Context, a *records.Automation, row records.SlotRow) error {
		rows++
		if rows%2 == 0 {
			return nil
		}
		queries++
		_, err := a.Query(ctx, records.ModeUser, "SELECT Id FROM Master__c LIMIT 1")
		return err
	})
	j := f.ingest(strings.Repeat("good,"+id+"\n", 401))
	if rows != 401 || queries != 201 || j.RecordsProcessed != 401 || j.RecordsFailed != 0 {
		t.Fatal(rows, queries, j)
	}
	f.lines(id, 401)
}

func TestBulkQueryLimitIs200(t *testing.T) {
	for _, n := range []int{200, 201} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := newChunkFixture(t)
			id := f.master("A")
			records.RegisterSlot(records.StageAfterSaveFlows, "Detail__c", func(ctx context.Context, a *records.Automation, _ records.SlotRow) error {
				for range n {
					if _, err := a.Query(ctx, records.ModeUser, "SELECT Id FROM Master__c LIMIT 1"); err != nil {
						return err
					}
				}
				return nil
			})
			j := f.ingest("row," + id + "\n")
			if n == 200 && (j.RecordsProcessed != 1 || j.RecordsFailed != 0) {
				t.Fatal(j)
			}
			if n == 201 && !strings.Contains(f.results(j, bulk.ResultFailed), "LIMIT_EXCEEDED:Too many SOQL queries: 201:--") {
				t.Fatal(j, f.results(j, bulk.ResultFailed))
			}
		})
	}
}
