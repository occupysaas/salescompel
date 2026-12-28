package metadeploy

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/extsvc"
	"salescompel/internal/openapi"
)

// The conversion of stored registrations takes its YAML decode slot before
// the catalog lock 739102, which every records transaction of every tenant
// waits for (openapi.Slot). These tests hold the process's slots while they
// run, so they are not parallel: top-level tests that aren't finish before
// any parallel test starts.

// freeSlots counts the YAML decode slots free now by taking them all with
// an ended context, then gives them back.
func freeSlots() int {
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	var taken []*openapi.Slot
	for {
		s, err := openapi.TakeSlot(ended)
		if err != nil {
			break
		}
		taken = append(taken, s)
	}
	for _, s := range taken {
		s.Release()
	}
	return len(taken)
}

// slotHolder holds decode slots for a test and gives them all back once.
type slotHolder struct {
	mu    sync.Mutex
	taken []*openapi.Slot
}

// takeFree takes every slot free now.
func (h *slotHolder) takeFree() {
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	h.mu.Lock()
	defer h.mu.Unlock()
	for {
		s, err := openapi.TakeSlot(ended)
		if err != nil {
			return
		}
		h.taken = append(h.taken, s)
	}
}

func (h *slotHolder) release() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := len(h.taken)
	for _, s := range h.taken {
		s.Release()
	}
	h.taken = nil
	return n
}

// TestConvertExternalServicesHeldSlot: the conversion decodes a stored YAML
// registration in its own slot, so under the lock it waits for no slot even
// when Setup requests or deploys hold every other one: the converter,
// called under the lock, first takes every free slot. Afterwards every slot
// is free again.
func TestConvertExternalServicesHeldSlot(t *testing.T) {
	f := setup(t)
	f.withAPI()
	f.storedComponent(externalServiceType, "PetsYaml", registrationFile("Pets YAML", "Api", petsYAML))
	all := freeSlots()
	var h slotHolder
	t.Cleanup(func() { h.release() })
	convertServiceFn = func(md *extsvc.Metadata, slot *openapi.Slot) (*serviceSchema, *serviceFault) {
		h.takeFree()
		return convertService(md, slot)
	}
	t.Cleanup(func() { convertServiceFn = convertService })
	var logs logLines
	errs := make(chan error, 1)
	go func() { errs <- f.convertServices(&logs) }()
	select {
	case err := <-errs:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		h.release()
		<-errs
		t.Fatal("the conversion waited for a YAML decode slot under the catalog lock")
	}
	if n := f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1 and name='PetsYaml' and source_format='yaml'"); n != 1 {
		t.Fatalf("%d converted YAML registrations, want 1; log %q", n, logs.take())
	}
	if held := h.release(); held+1 != all {
		t.Errorf("the converter found %d slots free beside the run's, want %d", held, all-1)
	}
	if n := freeSlots(); n != all {
		t.Errorf("%d slots free after the run, want %d", n, all)
	}
}

// TestConvertExternalServicesSlotBeforeLock: with every slot taken, the
// conversion waits for one without holding the catalog lock, so records
// transactions go on; once a slot is free it converts. A run that took its
// slot under the lock would hold 739102 exclusively while it waits, which
// the check sees (a slow machine can only make the check pass).
func TestConvertExternalServicesSlotBeforeLock(t *testing.T) {
	f := setup(t)
	f.withAPI()
	f.storedComponent(externalServiceType, "PetsYaml", registrationFile("Pets YAML", "Api", petsYAML))
	all := freeSlots()
	var h slotHolder
	t.Cleanup(func() { h.release() })
	h.takeFree()
	// The run gets a pool of its own, named, so the check sees its locks
	// alone and not those of other packages' tests on the same server.
	const name = "metadeploy-slot-before-lock"
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = name
	pool, err := pgxpool.NewWithConfig(f.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var logs logLines
	errs := make(chan error, 1)
	go func() { errs <- ConvertTenantExternalServices(f.ctx, pool, f.tenant, logs.logf) }()
	const held = `select count(*) from pg_locks where locktype='advisory' and mode='ExclusiveLock' and granted and classid=0 and objid=739102 and objsubid=1
 and pid in (select pid from pg_stat_activity where application_name=$1)`
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		var n int
		if err := f.Pool.QueryRow(f.ctx, held, name).Scan(&n); err != nil {
			h.release()
			<-errs
			t.Fatal(err)
		}
		if n != 0 {
			h.release()
			<-errs
			t.Fatal("the conversion held the catalog lock while it waited for a YAML decode slot")
		}
		select {
		case err := <-errs:
			t.Fatalf("the conversion ended (%v) while every slot was taken", err)
		default:
		}
	}
	if n := h.release(); n != all {
		t.Fatalf("the test held %d slots, want %d", n, all)
	}
	select {
	case err := <-errs:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the conversion did not end once the slots were free")
	}
	if n := f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1 and name='PetsYaml'"); n != 1 {
		t.Fatalf("%d converted YAML registrations, want 1; log %q", n, logs.take())
	}
	if n := freeSlots(); n != all {
		t.Errorf("%d slots free after the run, want %d", n, all)
	}
}
