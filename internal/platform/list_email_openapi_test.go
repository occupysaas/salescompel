package platform

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"testing"
)

// TestOpenAPIDescribesListEmails sends the list email routes through the
// candidate OpenAPI traffic validator: a stored list, a repeat, the overview,
// one list, an unknown one, the limit and a sender without Send Email.
func TestOpenAPIDescribesListEmails(t *testing.T) {
	f := newListFixture(t)
	readOnly := f.newUser("list-openapi", "Read Only")
	contact := f.created("Contact", `{"LastName":"A","Email":"a@example.com"}`)
	out := f.created("Contact", `{"LastName":"Out","Email":"out@example.com","HasOptedOutOfEmail":true}`)
	var exchanges []map[string]any
	var last string
	exchange := func(fx readFixture, verb, path, body string, status int) {
		t.Helper()
		w := bodyValidationRequest(t, fx.h, verb, apiBase+path, body, fx.token)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", verb, path, w.Code, w.Body.String())
		}
		last = w.Body.String()
		request := map[string]any{"contentType": nil}
		if body != "" {
			request = map[string]any{"contentType": "application/json", "body": body}
		}
		var contentType any
		if v := w.Header().Get("Content-Type"); v != "" {
			contentType = v
		}
		exchanges = append(exchanges, map[string]any{"method": verb, "path": apiBase + path, "request": request, "response": map[string]any{"status": w.Code, "contentType": contentType, "body": last}})
	}
	body := `{"requestId":"openapi-01","object":"Contact","templateId":"` + f.tpl + `","recipientIds":["` + contact + `","` + out + `"]}`
	exchange(f.readFixture, "POST", listEmailsPath, body, 201)
	var created map[string]any
	if err := json.Unmarshal([]byte(last), &created); err != nil {
		t.Fatal(err)
	}
	exchange(f.readFixture, "POST", listEmailsPath, body, 201)
	exchange(f.readFixture, "GET", listEmailsPath, "", 200)
	exchange(f.readFixture, "GET", listEmailsPath+"/"+created["id"].(string), "", 200)
	exchange(f.readFixture, "GET", listEmailsPath+"/"+testID(listEmailPrefix), "", 404)
	f.massMax(1)
	f.reserveMass(1, listDay)
	exchange(f.readFixture, "POST", listEmailsPath, `{"requestId":"openapi-02","object":"Contact","templateId":"`+f.tpl+`","recipientIds":["`+contact+`"]}`, 400)
	exchange(readOnly, "POST", listEmailsPath, `{"requestId":"openapi-03","object":"Contact","templateId":"`+f.tpl+`","recipientIds":["`+contact+`"]}`, 403)
	b, err := json.Marshal(exchanges)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--import", "tsx", "--input-type=module", "-e", `import {readFileSync} from 'node:fs';
import {loadCandidateOpenAPI} from './src/candidate-openapi-contract.ts';
import {createCandidateTrafficValidator} from './src/candidate-openapi-traffic.ts';
const validator=await createCandidateTrafficValidator(await loadCandidateOpenAPI());
for (const exchange of JSON.parse(readFileSync(0,'utf8'))) {
 exchange.response.body=new TextEncoder().encode(exchange.response.body);
 if (exchange.request.body!==undefined) exchange.request.body=new TextEncoder().encode(exchange.request.body);
 const result=validator.validate(exchange);
 if (result.requestIssues.length || result.responseIssues.length) throw new Error(JSON.stringify({method:exchange.method,path:exchange.path,...result}));
}`)
	cmd.Dir = "../../compat/clients/node"
	cmd.Stdin = bytes.NewReader(b)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("traffic validation (needs npm ci in compat/clients/node): %v\n%s", err, out)
	}
}
