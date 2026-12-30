package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"salescompel/internal/metadata"
	"salescompel/internal/platform"
	"salescompel/internal/recordid"
	"salescompel/internal/workflow"
)

func TestServeOutboundWorkersFlag(t *testing.T) {
	f, err := parseServeFlags([]string{"--outbound-workers=0"})
	if err != nil || f.outboundWorkers != 0 {
		t.Fatalf("disabled workers = %d, err = %v", f.outboundWorkers, err)
	}
	if f, err = parseServeFlags(nil); err != nil || f.outboundWorkers != 2 {
		t.Fatalf("default workers = %d, err = %v", f.outboundWorkers, err)
	}
	if _, err = parseServeFlags([]string{"--outbound-workers=-1"}); err == nil {
		t.Fatal("negative outbound workers accepted")
	}
}

// serve sends a queued message through its callout client, whose allowlist
// opens the listener, with its public URL, and ends without an error on SIGTERM.
func TestServeSendsOutboundMessages(t *testing.T) {
	ownDatabase(t)
	pool := adminFixture(t)
	ctx := t.Context()
	var out bytes.Buffer
	if err := dispatch([]string{"user", "create"}, &out); err != nil {
		t.Fatal(err)
	}
	tenant, user := os.Getenv("SALESCOMPEL_TENANT"), strings.TrimSpace(out.String())
	got := make(chan string, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- string(body)
		io.WriteString(w, `<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/"><Body><notificationsResponse xmlns="http://soap.sforce.com/2005/09/outbound"><Ack>true</Ack></notificationsResponse></Body></Envelope>`)
	}))
	defer server.Close()
	set, err := workflow.Parse("Account", []byte("<Workflow><outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion><endpointUrl>"+server.URL+
		"</endpointUrl><integrationUser>"+os.Getenv("SALESCOMPEL_USERNAME")+"</integrationUser><name>Sent</name></outboundMessages></Workflow>"))
	if err != nil {
		t.Fatal(err)
	}
	delivery, err := recordid.New("04l")
	if err != nil {
		t.Fatal(err)
	}
	if err = metadata.OwnerTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		if err := workflow.Merge(ctx, tx, set, user); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE sc_flow.outbound_messages SET sending=true WHERE tenant_id=$1", tenant); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,expires_at)
 SELECT tenant_id,$2,id,'001000000000001AAA',now()+interval '1 day' FROM sc_flow.outbound_messages WHERE tenant_id=$1`, tenant, delivery)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	recordsURL, identityURL := runtimeLogins(t, os.Getenv("TEST_DATABASE_URL"))
	t.Setenv("DATABASE_URL", recordsURL)
	t.Setenv("AUTH_DATABASE_URL", identityURL)
	t.Setenv("SALESCOMPEL_CALLOUT_ALLOW", "127.0.0.1")
	s, err := platform.OpenRuntime(ctx, platform.StoreConfig{RecordsURL: recordsURL, IdentityURL: identityURL})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Caught here too: when serve has ended by itself, the signal would end the
	// tests.
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGTERM)
	defer signal.Stop(caught)
	stopped := make(chan error, 1)
	go func() {
		stopped <- serve(s, []string{"--addr=127.0.0.1:0", "--assets=", "--public-url=https://crm.example.com", "--bulk-workers=0", "--scheduler-workers=0"}, io.Discard)
	}()
	select {
	case body := <-got:
		if !strings.Contains(body, "<Id>"+delivery+"</Id>") || !strings.Contains(body, "<PartnerUrl>https://crm.example.com/services/Soap/u/65.0/") {
			t.Errorf("sent %s", body)
		}
	case err := <-stopped:
		t.Fatal("serve ended: ", err)
	case <-time.After(2 * time.Minute):
		t.Fatal("nothing was sent")
	}
	// A shutdown during the call would leave the outcome unknown (D98-09), so
	// the signal waits until the acknowledgment is recorded. The worker runs, so
	// serve listens for it.
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
		var left int
		if err = pool.QueryRow(ctx, "SELECT count(*) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1", tenant).Scan(&left); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-stopped:
			t.Fatal("serve ended: ", err)
		default:
		}
		if left == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the acknowledged delivery is still there")
		}
	}
	if err = syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stopped:
		if err != nil {
			t.Error("serve: ", err)
		}
	case <-time.After(2 * time.Minute):
		t.Fatal("serve didn't stop")
	}
	if len(got) != 0 {
		t.Errorf("%d more requests", len(got))
	}
}

// ownDatabase points the test at a fresh database. The workers of serve take
// the deliveries of every tenant, also those of other packages' tests.
func ownDatabase(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("TEST_DATABASE_URL required") // An empty one would reach a default server.
	}
	root, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	name := fmt.Sprintf("serve_outbound_%d", time.Now().UnixNano())
	if _, err = root.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := root.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	for _, key := range []string{"TEST_DATABASE_URL", "TEST_RECORDS_URL", "TEST_IDENTITY_URL"} {
		if os.Getenv(key) == "" {
			continue // runtimeLogins has a default for the logins.
		}
		u, err := url.Parse(os.Getenv(key))
		if err != nil {
			t.Fatal("parse ", key)
		}
		u.Path = "/" + name
		t.Setenv(key, u.String())
	}
}
