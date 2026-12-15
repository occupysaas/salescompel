package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	apicontract "salescompel/api"
)

// wantRollupJSON fails unless the raw roll-up item is exactly want: the same
// members, in the same order, with the same values.
func wantRollupJSON(t *testing.T, what string, got json.RawMessage, want string) {
	t.Helper()
	var compact bytes.Buffer
	if e := json.Compact(&compact, got); e != nil {
		t.Fatalf("%s: %v", what, e)
	}
	if compact.String() != want {
		t.Fatalf("%s:\n got %s\nwant %s", what, compact.String(), want)
	}
}

const (
	rollupTotalFull = `{"name":"Total__c","label":"Total","operation":"sum","status":"%s","detail":"Rd__c","foreignKey":"Master__c","field":"Amount__c","filters":[{"field":"Stage__c","operation":"equals","value":"Won"}]}`
	rollupLinesFull = `{"name":"Lines__c","label":"Lines","operation":"count","status":"%s","detail":"Rd__c","foreignKey":"Master__c","filters":[]}`
)

func withStatus(format, status string) string { return strings.Replace(format, "%s", status, 1) }

func TestRollupsEndpoint(t *testing.T) {
	f := newRollupHTTP(t)
	a := f.readFixture
	for _, c := range []struct {
		jobStatus, total, lines string
	}{
		{"", "ready", "ready"},
		{"Pending", "calculating", "ready"},
		{"Running", "calculating", "ready"},
		{"Failed", "failed", "ready"},
	} {
		if c.jobStatus == "" {
			f.setJobs("")
		} else {
			f.setJobs(c.jobStatus, "Total__c")
		}
		names, items := rollupItems(t, a, "Rm__c")
		if !slices.Equal(names, []string{"Total__c", "Lines__c"}) {
			t.Fatalf("job %q: roll-ups %v", c.jobStatus, names)
		}
		wantRollupJSON(t, "Total__c, job "+c.jobStatus, items["Total__c"], withStatus(rollupTotalFull, c.total))
		wantRollupJSON(t, "Lines__c, job "+c.jobStatus, items["Lines__c"], withStatus(rollupLinesFull, c.lines))
	}
	// An object with no roll-up answers an empty list.
	if code, raw := rollupsRaw(a, "Rd__c"); code != 200 || strings.TrimSpace(string(raw)) != `{"rollups":[]}` {
		t.Fatalf("detail object: %d %s", code, raw)
	}
	code, body := f.do("POST", "candidate/sobjects/Rm__c/rollups", "{}", false)
	wantFailure(t, "POST", code, body, 405, "METHOD_NOT_ALLOWED")
}

func TestRollupsEndpointNotFound(t *testing.T) {
	f := newRollupHTTP(t)
	sameAsStored := func(what string, actor readFixture, object string) {
		t.Helper()
		code, body := actor.do("GET", "candidate/sobjects/"+object+"/rollups", "", false)
		wantFailure(t, what, code, body, 404, "NOT_FOUND")
		storedCode, stored := actor.do("GET", "candidate/sobjects/"+object+"/storedFields", "", false)
		if storedCode != code || !reflect.DeepEqual(body, stored) {
			t.Fatalf("%s: rollups %d %v, storedFields %d %v", what, code, body, storedCode, stored)
		}
	}
	sameAsStored("unknown object", f.readFixture, "Nope__c")
	f.setJobs("")
	user, made := f.reader("rnf", "")
	if names, _ := rollupItems(t, user, "Rm__c"); !slices.Equal(names, []string{"Total__c", "Lines__c"}) {
		t.Fatalf("before the revoke: %v", names)
	}
	f.dropGrant("object_permissions", made["Rm__c"])
	sameAsStored("unreadable master", user, "Rm__c")
}

// Review Focus 6: nothing the caller cannot read is named.
func TestRollupsEndpointHidesUnreadable(t *testing.T) {
	f := newRollupHTTP(t)
	f.setJobs("")
	full, _ := f.reader("rfull", "")
	names, items := rollupItems(t, full, "Rm__c")
	if !slices.Equal(names, []string{"Total__c", "Lines__c"}) {
		t.Fatalf("full reader: %v", names)
	}
	wantRollupJSON(t, "full reader Total__c", items["Total__c"], withStatus(rollupTotalFull, "ready"))
	wantRollupJSON(t, "full reader Lines__c", items["Lines__c"], withStatus(rollupLinesFull, "ready"))

	// (a) No read on the detail object: only the master-side members.
	user, _ := f.reader("ra", "Rd__c")
	names, items = rollupItems(t, user, "Rm__c")
	if !slices.Equal(names, []string{"Total__c", "Lines__c"}) {
		t.Fatalf("(a): %v", names)
	}
	wantRollupJSON(t, "(a) Total__c", items["Total__c"], `{"name":"Total__c","label":"Total","operation":"sum","status":"ready"}`)
	wantRollupJSON(t, "(a) Lines__c", items["Lines__c"], `{"name":"Lines__c","label":"Lines","operation":"count","status":"ready"}`)

	// (b) No read on the summarized field: Total__c has no field.
	user, _ = f.reader("rb", "Rd__c.Amount__c")
	_, items = rollupItems(t, user, "Rm__c")
	wantRollupJSON(t, "(b) Total__c", items["Total__c"], `{"name":"Total__c","label":"Total","operation":"sum","status":"ready","detail":"Rd__c","foreignKey":"Master__c","filters":[{"field":"Stage__c","operation":"equals","value":"Won"}]}`)
	wantRollupJSON(t, "(b) Lines__c", items["Lines__c"], withStatus(rollupLinesFull, "ready"))

	// (c) No read on the filter field: Total__c's filters are empty.
	user, _ = f.reader("rc", "Rd__c.Stage__c")
	_, items = rollupItems(t, user, "Rm__c")
	wantRollupJSON(t, "(c) Total__c", items["Total__c"], `{"name":"Total__c","label":"Total","operation":"sum","status":"ready","detail":"Rd__c","foreignKey":"Master__c","field":"Amount__c","filters":[]}`)

	// (d) No read on the roll-up field itself: it is not listed.
	user, _ = f.reader("rd", "Rm__c.Total__c")
	names, items = rollupItems(t, user, "Rm__c")
	if !slices.Equal(names, []string{"Lines__c"}) {
		t.Fatalf("(d): %v", names)
	}
	wantRollupJSON(t, "(d) Lines__c", items["Lines__c"], withStatus(rollupLinesFull, "ready"))
}

// TestOpenAPIDescribesRollups checks the contract entry and sends the
// route's answers through the candidate OpenAPI traffic validator.
func TestOpenAPIDescribesRollups(t *testing.T) {
	contract := apicontract.CandidateOpenAPI()
	path := "/services/data/v65.0/candidate/sobjects/{object}/rollups:"
	_, op, ok := strings.Cut(contract, "\n  "+path+"\n")
	if !ok {
		t.Fatal("missing path " + path)
	}
	if end := strings.Index(op, "\n  /"); end >= 0 {
		op = op[:end]
	}
	for _, marker := range []string{"operationId: candidateRollups", "x-source: candidate\n", `$ref: "#/components/schemas/Rollups"`} {
		if !strings.Contains(op, marker) {
			t.Fatalf("operation lacks %q", marker)
		}
	}
	if !strings.Contains(contract, "\n    Rollups:\n") {
		t.Fatal("missing schema Rollups")
	}
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	f := newRollupHTTP(t)
	f.setJobs("Pending", "Total__c")
	hidden, _ := f.reader("roa", "Rd__c")
	var exchanges []map[string]any
	exchange := func(fx readFixture, object string, status int) {
		t.Helper()
		target := apiBase + "candidate/sobjects/" + object + "/rollups"
		w := bodyValidationRequest(t, fx.h, "GET", target, "", fx.token)
		if w.Code != status {
			t.Fatalf("GET %s: %d %s", object, w.Code, w.Body.String())
		}
		exchanges = append(exchanges, map[string]any{"method": "GET", "path": target, "request": map[string]any{"contentType": nil},
			"response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
	}
	exchange(f.readFixture, "Rm__c", 200)
	exchange(f.readFixture, "Rd__c", 200)
	exchange(hidden, "Rm__c", 200)
	exchange(f.readFixture, "Nope__c", 404)
	b, e := json.Marshal(exchanges)
	if e != nil {
		t.Fatal(e)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
let n=0;
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result,body:new TextDecoder().decode(exchange.response.body)}));
 n++;
}
console.log(n+' roll-up exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", e, out)
	}
	t.Log(string(out))
}
