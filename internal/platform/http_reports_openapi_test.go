package platform

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// spec: rpt-01, rpt-02, rpt-03, dsh-01, dsh-02, fld-02
func TestHTTPReportsOpenAPI(t *testing.T) {
	nodeDir, e := filepath.Abs("../../compat/clients/node")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(nodeDir, "node_modules/tsx")); e != nil {
		t.Skip("install Node dependencies for traffic validation")
	}
	f := newWriteFixture(t)
	reportBulk(t, f, f.user, 23)
	var exchanges []map[string]any
	exchange := func(verb, path string, input any, status int) map[string]any {
		t.Helper()
		raw := ""
		contentType := any(nil)
		if input != nil {
			b, e := json.Marshal(input)
			if e != nil {
				t.Fatal(e)
			}
			raw = string(b)
			contentType = "application/json"
		}
		w := bodyValidationRequest(t, f.h, verb, apiBase+path, raw, f.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		request := map[string]any{"contentType": contentType}
		if input != nil {
			request["body"] = raw
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + path, "request": request, "response": map[string]any{"status": w.Code, "contentType": w.Header().Get("Content-Type"), "body": w.Body.String()}})
		var out map[string]any
		if w.Code != 204 && w.Body.Bytes()[0] == '{' {
			if e = json.Unmarshal(w.Body.Bytes(), &out); e != nil {
				t.Fatal(e)
			}
		}
		return out
	}
	exchange("GET", "candidate/analytics/permissions", nil, 200)
	exchange("GET", "candidate/leads/permissions", nil, 200)
	input := httpReportInput()
	id := exchange("POST", reportsPath, input, 201)["id"].(string)
	exchange("GET", reportsPath+"?folder=Private&q=HTTP", nil, 200)
	exchange("GET", reportsPath+"/"+id, nil, 200)
	exchange("GET", reportsPath+"/fields?object=Opportunity", nil, 200)
	exchange("POST", reportsPath+"/run", input["definition"], 200)
	exchange("POST", reportsPath+"/"+id+"/run", nil, 200)
	exchange("PATCH", reportsPath+"/"+id, map[string]any{"label": "Renamed"}, 204)
	d := map[string]any{"developerName": "TrafficDashboard", "label": "Traffic dashboard", "components": []any{map[string]any{"type": "Metric", "reportId": id}}}
	did := exchange("POST", dashboardsPath, d, 201)["id"].(string)
	exchange("GET", dashboardsPath, nil, 200)
	exchange("GET", dashboardsPath+"/"+did, nil, 200)
	exchange("POST", dashboardsPath+"/"+did+"/run", nil, 200)
	exchange("PATCH", dashboardsPath+"/"+did, map[string]any{"label": "Renamed dashboard"}, 204)
	exchange("DELETE", dashboardsPath+"/"+did, nil, 204)
	exchange("DELETE", reportsPath+"/"+id, nil, 204)
	exchange("GET", reportsPath+"/"+id, nil, 404)
	input["developerName"] = "Invalid"
	input["label"] = ""
	exchange("POST", reportsPath, input, 400)
	lead := conversionLead(t, f, f.user)
	convert := "candidate/leads/" + lead + "/convert"
	exchange("POST", convert, map[string]any{"convertedStatus": "Qualified"}, 200)
	exchange("POST", convert, map[string]any{"convertedStatus": "Qualified"}, 400)
	another := conversionLead(t, f, f.user)
	exchange("POST", "candidate/leads/"+another+"/convert", map[string]any{"convertedStatus": "Qualified", "accountId": f.account, "doNotCreateOpportunity": true}, 200)
	b, e := json.Marshal(exchanges)
	if e != nil {
		t.Fatal(e)
	}
	script := `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 if (exchange.request.body !== undefined) exchange.request.body=new TextEncoder().encode(exchange.request.body);
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({path:exchange.path,...result,body:new TextDecoder().decode(exchange.response.body)}));
}
console.log('Analytics and lead conversion exchanges validated');`
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", script)
	cmd.Dir = nodeDir
	cmd.Stdin = bytes.NewReader(b)
	out, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("traffic validation: %v\n%s", e, out)
	}
	t.Log(string(out))
}
