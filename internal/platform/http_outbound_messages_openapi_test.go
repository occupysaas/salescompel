package platform

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

const (
	outboundContractMessages   = "candidate/outboundMessages"
	outboundContractDeliveries = "candidate/outboundDeliveries"
)

// outboundContract collects real exchanges for the traffic validator.
type outboundContract struct {
	t         *testing.T
	exchanges []map[string]any
}

// send makes one request as f, keeps the exchange and returns the answer's
// body. issues are what the contract has to find wrong with the request
// itself, such as a value that the server refuses too.
func (c *outboundContract) send(f readFixture, verb, path, body string, status int, issues ...string) string {
	c.t.Helper()
	w := bodyValidationRequest(c.t, f.h, verb, apiBase+path, body, f.token)
	if w.Code != status {
		c.t.Fatalf("%s %s: %d %s, want %d", verb, path, w.Code, w.Body.String(), status)
	}
	request := map[string]any{"contentType": nil}
	if body != "" {
		request = map[string]any{"contentType": "application/json", "body": body}
	}
	var contentType any
	if v := w.Header().Get("Content-Type"); v != "" {
		contentType = v
	}
	if issues == nil {
		issues = []string{}
	}
	c.exchanges = append(c.exchanges, map[string]any{"method": verb, "path": apiBase + path, "request": request, "issues": issues,
		"response": map[string]any{"status": w.Code, "contentType": contentType, "body": w.Body.String()}})
	return w.Body.String()
}

// refusedMethod sends a verb that the contract doesn't have for path. The
// answer must be the 405 that the path's operation declared documents.
func (c *outboundContract) refusedMethod(f readFixture, verb, path, declared string) {
	c.t.Helper()
	c.send(f, verb, path, "", 405)
	c.exchanges[len(c.exchanges)-1]["declared"] = declared
}

// outboundContractFlow activates a flow that sends the message Sent, so that
// the message's detail lists one.
func outboundContractFlow(t *testing.T, f readFixture) {
	t.Helper()
	ctx := t.Context()
	if err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE sc_flow.outbound_messages SET runs=true WHERE tenant_id=$1 AND name='Sent'", f.tenant); err != nil {
			return err
		}
		n, _, err := flow.AddVersion(ctx, tx, "Sends", []byte(drySendsFlow), f.user)
		if err != nil {
			return err
		}
		report, err := flow.Activate(ctx, tx, "Sends", n)
		if err == nil && !report.Supported {
			return fmt.Errorf("activation: %v", report.Reasons)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// TestOpenAPIDescribesOutboundMessages sends every Setup request of Plan 98
// through the candidate OpenAPI traffic validator, with each status that the
// contract documents. Left out are 429, 500 and 503, which every operation
// shares, and the 400 and 404 of a list, which no request to its own path gets.
func TestOpenAPIDescribesOutboundMessages(t *testing.T) {
	requireScheduledDB(t)
	base := newWriteFixture(t)
	f := installSavePath(t, base.readFixture)
	// Broken has no endpoint, so it can't be sent.
	installSaveMessage(t, f, strings.Replace(savePathMessage, "<rules>", "<outboundMessages><fullName>Broken</fullName></outboundMessages><rules>", 1))
	viewer := flowViewUser(base, "outbound-openapi", "Outbound_OpenAPI", "PermissionsViewAllData")

	change := func(sql string, args ...any) {
		t.Helper()
		if tag, err := f.s.pool.Exec(t.Context(), sql, append([]any{f.tenant}, args...)...); err != nil || tag.RowsAffected() == 0 {
			t.Fatal(sql, tag, err)
		}
	}
	// Each saved Account queues one delivery of Sent.
	delivery := func(name string) (id string) {
		t.Helper()
		f.sqlScan(&id, "SELECT id FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND record_id=$2", f.tenant, f.created("Account", `{"Name":"`+name+`"}`))
		return id
	}
	waiting, failed, held := delivery("Waiting"), delivery("Failed"), delivery("Held")
	change("UPDATE sc_flow.outbound_deliveries SET state='failed',attempts=3,last_error='status',last_status=500 WHERE tenant_id=$1 AND id=$2", failed)
	change("UPDATE sc_flow.outbound_deliveries SET state='sending',lease_owner='contract',lease_until=now()+interval '1 hour' WHERE tenant_id=$1 AND id=$2", held)
	// One failed delivery more than a page holds, for a next that isn't "".
	change(`INSERT INTO sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,state,expires_at)
	 SELECT d.tenant_id,'04l'||lpad(n::text,15,'0'),d.message_id,d.record_id,'failed',d.expires_at
	 FROM sc_flow.outbound_deliveries d,generate_series(1,100) n WHERE d.tenant_id=$1 AND d.id=$2`, failed)
	outboundContractFlow(t, f.readFixture)
	message := func(name string) (path string) {
		t.Helper()
		f.sqlScan(&path, "SELECT id FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND name=$2", f.tenant, name)
		return outboundContractMessages + "/" + path
	}
	sent, broken := message("Sent"), message("Broken")
	noMessage, noDelivery := outboundContractMessages+"/04k000000000000AAA", outboundContractDeliveries+"/04l000000000000AAA"
	// Not UTF-8, so neither the server nor the contract takes it as an id.
	badMessage, badDelivery := outboundContractMessages+"/%FF", outboundContractDeliveries+"/%FF"

	c, admin := &outboundContract{t: t}, f.readFixture
	c.send(admin, "GET", outboundContractMessages, "", 200)
	var detail struct {
		Problems, Rules, Flows []json.RawMessage
	}
	if err := json.Unmarshal([]byte(c.send(admin, "GET", sent, "", 200)), &detail); err != nil || len(detail.Rules) != 1 || len(detail.Flows) != 1 {
		t.Fatalf("the detail of Sent shows no rule or no flow: %+v %v", detail, err)
	}
	if err := json.Unmarshal([]byte(c.send(admin, "GET", broken, "", 200)), &detail); err != nil || len(detail.Problems) == 0 {
		t.Fatalf("the detail of Broken shows no problem: %+v %v", detail, err)
	}
	c.send(admin, "GET", noMessage, "", 404)
	c.send(admin, "GET", badMessage, "", 400, "parameters")

	const off = `{"sending":false}`
	c.send(admin, "PATCH", sent, off, 200)
	for _, body := range []string{`{}`, `{"sending":null}`, `{"sending":true,"label":"Other"}`} {
		c.send(admin, "PATCH", sent, body, 400, "request-schema")
	}
	c.send(admin, "PATCH", noMessage, off, 404)
	c.send(admin, "PATCH", badMessage, off, 400, "parameters")

	c.send(admin, "GET", sent+"/wsdl", "", 200)
	c.send(admin, "GET", broken+"/wsdl", "", 409)
	c.send(admin, "GET", noMessage+"/wsdl", "", 404)
	c.send(admin, "GET", badMessage+"/wsdl", "", 400, "parameters")

	c.send(admin, "GET", outboundContractDeliveries, "", 200)
	c.send(admin, "GET", outboundContractDeliveries+"?state=waiting", "", 200)
	var page struct {
		Items []json.RawMessage
		Next  string
	}
	if err := json.Unmarshal([]byte(c.send(admin, "GET", outboundContractDeliveries+"?state=failed", "", 200)), &page); err != nil || len(page.Items) != 100 || page.Next == "" {
		t.Fatalf("the first page of 101 failed deliveries has %d and next %q: %v", len(page.Items), page.Next, err)
	}
	if err := json.Unmarshal([]byte(c.send(admin, "GET", outboundContractDeliveries+"?state=failed&before="+url.QueryEscape(page.Next), "", 200)), &page); err != nil || len(page.Items) != 1 || page.Next != "" {
		t.Fatalf("the last page has %d and next %q: %v", len(page.Items), page.Next, err)
	}
	c.send(admin, "GET", outboundContractDeliveries+"?state=sending", "", 400, "parameters")
	c.send(admin, "GET", outboundContractDeliveries+"?before=nope", "", 400)

	at := func(id string) string { return outboundContractDeliveries + "/" + id }
	c.send(admin, "POST", at(waiting)+"/retry", "", 200)
	c.send(admin, "POST", at(failed)+"/retry", "", 200)
	c.send(admin, "POST", at(held)+"/retry", "", 409)
	c.send(admin, "POST", noDelivery+"/retry", "", 404)
	c.send(admin, "POST", badDelivery+"/retry", "", 400, "parameters")
	c.send(admin, "DELETE", at(waiting), "", 204)
	c.send(admin, "DELETE", at(held), "", 409)
	c.send(admin, "DELETE", noDelivery, "", 404)
	c.send(admin, "DELETE", badDelivery, "", 400, "parameters")

	c.refusedMethod(admin, "POST", outboundContractMessages, "GET")
	c.refusedMethod(admin, "DELETE", sent, "GET")
	c.refusedMethod(admin, "DELETE", sent, "PATCH")
	c.refusedMethod(admin, "POST", sent+"/wsdl", "GET")
	c.refusedMethod(admin, "POST", outboundContractDeliveries, "GET")
	c.refusedMethod(admin, "GET", at(failed), "DELETE")
	c.refusedMethod(admin, "GET", at(failed)+"/retry", "POST")

	nobody := admin
	nobody.token = "not-a-token"
	for _, x := range [][3]string{
		{"GET", outboundContractMessages}, {"GET", sent}, {"PATCH", sent, off}, {"GET", sent + "/wsdl"},
		{"GET", outboundContractDeliveries}, {"POST", at(failed) + "/retry"}, {"DELETE", at(failed)},
	} {
		c.send(viewer, x[0], x[1], x[2], 403)
		c.send(nobody, x[0], x[1], x[2], 401)
	}
	c.validate()
}

// validate fails when the contract disagrees with an exchange, or documents a
// status that no exchange has.
func (c *outboundContract) validate() {
	c.t.Helper()
	b, err := json.Marshal(c.exchanges)
	if err != nil {
		c.t.Fatal(err)
	}
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const contract=await loadCandidateOpenAPI();
const validator=await createCandidateTrafficValidator(contract);
const seen=new Set();
const check=(exchange,issues) => {
 const result=validator.validate(exchange);
 if (JSON.stringify(result.requestIssues)!==JSON.stringify(issues) || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,status:exchange.response.status,...result}));
 return result;
};
for (const {declared,issues,...exchange} of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 if (exchange.request.body!==undefined) exchange.request.body=new TextEncoder().encode(exchange.request.body);
 if (declared) check(exchange,['method']);
 const result=check(declared ? {...exchange,method:declared,request:{contentType:null}} : exchange,declared==='PATCH' ? ['request-schema'] : issues);
 seen.add(result.operationId+' '+exchange.response.status);
}
const left=new Set(['candidateOutboundMessagesList 400','candidateOutboundMessagesList 404','candidateOutboundDeliveriesList 404']);
const missing=[];
let operations=0;
for (const [path,item] of Object.entries(contract.paths)) {
 if (!path.includes('/candidate/outbound')) continue;
 for (const operation of Object.values(item)) {
  operations++;
  for (const status of Object.keys(operation.responses)) {
   const key=operation.operationId+' '+status;
   if (!['429','500','503'].includes(status) && !left.has(key) && !seen.has(key)) missing.push(key);
  }
 }
}
if (operations!==7 || missing.length) throw new Error('operations: '+operations+', without an exchange: '+missing.join(', '));`)
	cmd.Dir = "../../compat/clients/node"
	cmd.Stdin = bytes.NewReader(b)
	if out, err := cmd.CombinedOutput(); err != nil {
		c.t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", err, out)
	}
}
