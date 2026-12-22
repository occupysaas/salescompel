package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

const listEmailsPath = "candidate/listEmails"

// listDay is the list fixture's clock: the day list email is charged to.
var listDay = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

// listFixture sends to an SMTP sink, charges listDay and has an active text
// template that everyone may read.
type listFixture struct {
	emailFixture
	tpl string
}

func newListFixture(t *testing.T) listFixture {
	t.Helper()
	f := newEmailFixture(t)
	f.h = NewHandlerWithOptions(f.s, "", Options{Mailer: f.mailer, Now: func() time.Time { return listDay }})
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, "Hi {!Contact.FirstName}", "Hello", "")
	return listFixture{f, tpl}
}

func listBody(requestID, object, tpl string, ids ...string) map[string]any {
	if ids == nil {
		ids = []string{}
	}
	return map[string]any{"requestId": requestID, "object": object, "templateId": tpl, "recipientIds": ids}
}

// post sends body as fx and checks the status; the answer must hold no
// address.
func (f listFixture) post(fx readFixture, body map[string]any, status int) any {
	f.t.Helper()
	out := lvRequest(f.t, fx, "POST", listEmailsPath, body, status)
	noAddress(f.t, out)
	return out
}

// noAddress fails when an answer holds an address.
func noAddress(t *testing.T, out any) {
	t.Helper()
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "@") {
		t.Fatalf("answer holds an address: %s", b)
	}
}

// wantListError checks an error answer's code.
func wantListError(t *testing.T, out any, code string) {
	t.Helper()
	list, _ := out.([]any)
	if len(list) != 1 || list[0].(map[string]any)["errorCode"] != code {
		t.Fatalf("got %v, want %s", out, code)
	}
}

// reasons maps each recipient of an answer to "status/reason".
func reasons(t *testing.T, out any) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, v := range out.(map[string]any)["recipients"].([]any) {
		r := v.(map[string]any)
		reason, _ := r["reason"].(string)
		got[r["id"].(string)] = r["status"].(string) + "/" + reason
	}
	return got
}

// stored counts the tenant's list and recipient rows.
func (f listFixture) stored() (lists, people int) {
	f.t.Helper()
	return f.setupCount("SELECT count(*)::int FROM sc_flow.list_emails WHERE tenant_id=$1"),
		f.setupCount("SELECT count(*)::int FROM sc_flow.list_email_recipients WHERE tenant_id=$1")
}

// wantStored checks the stored rows and the day's list email count.
func (f listFixture) wantStored(lists, people int, used int64) {
	f.t.Helper()
	if l, r := f.stored(); l != lists || r != people {
		f.t.Fatalf("stored %d lists, %d recipients; want %d, %d", l, r, lists, people)
	}
	if u := f.massUsed(listDay); u != used {
		f.t.Fatalf("mass_used %d, want %d", u, used)
	}
}

func TestListEmailCreate(t *testing.T) {
	f := newListFixture(t)
	good := []string{
		f.created("Contact", `{"FirstName":"A","LastName":"One","Email":"one@example.com"}`),
		f.created("Contact", `{"FirstName":"B","LastName":"Two","Email":"same@example.com"}`),
		// Two people with one address each get one (D80-17).
		f.created("Contact", `{"FirstName":"C","LastName":"Three","Email":"same@example.com"}`),
	}
	optedOut := f.created("Contact", `{"LastName":"Out","Email":"out@example.com","HasOptedOutOfEmail":true}`)
	bounced := f.created("Contact", `{"LastName":"Bounced","Email":"bounced@example.com","EmailBouncedDate":"2026-12-01T00:00:00.000+0000"}`)
	noAddr := f.created("Contact", `{"LastName":"Blank"}`)
	unknown := testID("003")
	out := f.post(f.readFixture, listBody("create-0001", "Contact", f.tpl, append(good, optedOut, bounced, noAddr, unknown)...), 201)
	view := out.(map[string]any)
	if view["status"] != "Running" || view["total"] != float64(7) || view["pending"] != float64(3) || view["skipped"] != float64(4) ||
		view["object"] != "Contact" || view["templateId"] != f.tpl || view["createdById"] != f.user || view["requestId"] != "create-0001" ||
		!strings.HasPrefix(view["id"].(string), listEmailPrefix) || view["createdDate"] != "2026-12-14T12:00:00.000+0000" {
		t.Fatalf("answer %v", view)
	}
	want := map[string]string{good[0]: "pending/", good[1]: "pending/", good[2]: "pending/",
		optedOut: "skipped/opted-out", bounced: "skipped/bounced", noAddr: "skipped/no-address", unknown: "skipped/not-found"}
	if got := reasons(t, out); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("recipients %v, want %v", got, want)
	}
	f.wantStored(1, 7, 3)
	var due time.Time
	f.sqlScan(&due, "SELECT min(due_at) FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND status='pending'", f.tenant)
	if !due.Equal(listDay) {
		t.Fatalf("due at %v", due)
	}
	// Storing a list sends nothing yet: Task 11 prepares and delivers.
	if n := len(f.sink.Messages()); n != 0 {
		t.Fatalf("sink got %d messages", n)
	}
	if u := f.emailUsed(listDay); u != 0 {
		t.Fatalf("single email used %d", u)
	}
}

// A list whose people are all skipped is stored, charged 0 and Sent.
func TestListEmailAllSkipped(t *testing.T) {
	f := newListFixture(t)
	out := f.created("Contact", `{"LastName":"Out","Email":"out@example.com","HasOptedOutOfEmail":true}`)
	view := f.post(f.readFixture, listBody("skipped-01", "Contact", f.tpl, out), 201).(map[string]any)
	if view["status"] != "Sent" || view["total"] != float64(1) || view["pending"] != float64(0) || view["skipped"] != float64(1) {
		t.Fatalf("answer %v", view)
	}
	f.wantStored(1, 1, 0)
}

func TestListEmailLeads(t *testing.T) {
	f := newListFixture(t)
	converted := f.created("Lead", `{"LastName":"Converted","Company":"Co","Email":"converted@example.com"}`)
	f.sqlAs("UPDATE public.leads SET is_converted=true WHERE tenant_id=$1 AND id=$2", f.tenant, converted)
	good := f.created("Lead", `{"LastName":"Good","Company":"Co","Email":"lead@example.com"}`)
	out := f.created("Lead", `{"LastName":"Out","Company":"Co","Email":"lout@example.com","HasOptedOutOfEmail":true}`)
	bounced := f.created("Lead", `{"LastName":"Bounced","Company":"Co","Email":"lb@example.com"}`)
	// A Lead's bounce fields are set on update only (D80-15).
	if code, body := f.do("PATCH", "sobjects/Lead/"+bounced, `{"EmailBouncedDate":"2026-12-01T00:00:00.000+0000"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	got := reasons(t, f.post(f.readFixture, listBody("leads-0001", "Lead", f.tpl, good, out, bounced, converted), 201))
	want := map[string]string{converted: "skipped/not-eligible", good: "pending/", out: "skipped/opted-out", bounced: "skipped/bounced"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("recipients %v, want %v", got, want)
	}
	f.wantStored(1, 4, 1)
}

// Every refused body stores nothing and charges nothing.
func TestListEmailBadRequest(t *testing.T) {
	f := newListFixture(t)
	contact := f.created("Contact", `{"LastName":"A","Email":"a@example.com"}`)
	lead := f.created("Lead", `{"LastName":"L","Company":"Co","Email":"l@example.com"}`)
	many := make([]string, 201)
	for i := range many {
		many[i] = testID("003")
	}
	lightning := insertTemplate(t, f.writeFixture, "custom", "SFX", true, "Hello", "", "<p>Hi</p>")
	visualforce := insertTemplate(t, f.writeFixture, "visualforce", "", true, "Hello", "", "<p>Hi</p>")
	inactive := insertTemplate(t, f.writeFixture, "text", "", false, "Hello", "Body", "")
	cases := map[string]struct {
		body map[string]any
		code string
	}{
		"201 IDs":           {listBody("bad-00001", "Contact", f.tpl, many...), "INVALID_INPUT"},
		"0 IDs":             {listBody("bad-00002", "Contact", f.tpl), "INVALID_INPUT"},
		"an Account ID":     {listBody("bad-00003", "Contact", f.tpl, contact, f.account), "MALFORMED_ID"},
		"a Lead ID":         {listBody("bad-00004", "Contact", f.tpl, contact, lead), "MALFORMED_ID"},
		"a malformed ID":    {listBody("bad-00005", "Contact", f.tpl, contact, "003xyz"), "MALFORMED_ID"},
		"object Account":    {listBody("bad-00006", "Account", f.tpl, f.account), "INVALID_INPUT"},
		"a Lightning one":   {listBody("bad-00007", "Contact", lightning, contact), "INVALID_INPUT"},
		"a Visualforce one": {listBody("bad-00008", "Contact", visualforce, contact), "INVALID_INPUT"},
		"an inactive one":   {listBody("bad-00009", "Contact", inactive, contact), "INVALID_INPUT"},
		"no template":       {listBody("bad-00010", "Contact", testID("00X"), contact), "INVALID_INPUT"},
		"a short requestId": {listBody("short", "Contact", f.tpl, contact), "INVALID_INPUT"},
		"a long requestId":  {listBody(strings.Repeat("a", 65), "Contact", f.tpl, contact), "INVALID_INPUT"},
		"a requestId space": {listBody("bad 00011", "Contact", f.tpl, contact), "INVALID_INPUT"},
		"an extra field":    {map[string]any{"requestId": "bad-00012", "object": "Contact", "templateId": f.tpl, "recipientIds": []string{contact}, "cc": "x"}, "JSON_PARSER_ERROR"},
	}
	for name, c := range cases {
		out := f.post(f.readFixture, c.body, 400)
		wantListError(t, out, c.code)
		if l, r := f.stored(); l+r != 0 {
			t.Fatalf("%s: stored %d lists, %d recipients", name, l, r)
		}
	}
	f.wantStored(0, 0, 0)
	// The same ID in 15 and 18 characters is one person.
	view := f.post(f.readFixture, listBody("ids-00001", "Contact", f.tpl, contact, contact[:15]), 201).(map[string]any)
	if view["total"] != float64(1) || view["pending"] != float64(1) {
		t.Fatalf("answer %v", view)
	}
	f.wantStored(1, 1, 1)
}

// A list that doesn't fit the day is refused as a whole.
func TestListEmailLimit(t *testing.T) {
	f := newListFixture(t)
	f.massMax(3)
	if !f.reserveMass(2, listDay) {
		t.Fatal("refused")
	}
	a := f.created("Contact", `{"LastName":"A","Email":"a@example.com"}`)
	b := f.created("Contact", `{"LastName":"B","Email":"b@example.com"}`)
	out := f.created("Contact", `{"LastName":"Out","Email":"out@example.com","HasOptedOutOfEmail":true}`)
	wantListError(t, f.post(f.readFixture, listBody("limit-0001", "Contact", f.tpl, a, b), 400), "MASS_MAIL_LIMIT_EXCEEDED")
	f.wantStored(0, 0, 2)
	// Only eligible people are charged: one fits.
	f.post(f.readFixture, listBody("limit-0002", "Contact", f.tpl, a, out), 201)
	f.wantStored(1, 2, 3)
}

// TestListEmailSameRequest: a repeated request, in turn or at once, gives one
// list, one charge and the same ID; the same requestId with other people is
// refused.
func TestListEmailSameRequest(t *testing.T) {
	f := newListFixture(t)
	a := f.created("Contact", `{"LastName":"A","Email":"a@example.com"}`)
	b := f.created("Contact", `{"LastName":"B","Email":"b@example.com"}`)
	c := f.created("Contact", `{"LastName":"C","Email":"c@example.com"}`)
	first := f.post(f.readFixture, listBody("same-0001", "Contact", f.tpl, a, b), 201).(map[string]any)
	// The same people in another order and length are the same content.
	again := f.post(f.readFixture, listBody("same-0001", "Contact", f.tpl, b[:15], a), 201).(map[string]any)
	if first["id"] != again["id"] || fmt.Sprint(reasons(t, first)) != fmt.Sprint(reasons(t, again)) {
		t.Fatalf("first %v, again %v", first, again)
	}
	f.wantStored(1, 2, 2)
	wantListError(t, f.post(f.readFixture, listBody("same-0001", "Contact", f.tpl, a, c), 400), "INVALID_INPUT")
	f.wantStored(1, 2, 2)

	raw, err := json.Marshal(listBody("same-0002", "Contact", f.tpl, a, b, c))
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	codes, ids := make([]int, 2), make([]string, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			w := bodyValidationRequest(t, f.h, "POST", apiBase+listEmailsPath, string(raw), f.token)
			codes[i] = w.Code
			var view map[string]any
			if json.Unmarshal(w.Body.Bytes(), &view) == nil {
				ids[i], _ = view["id"].(string)
			}
		}()
	}
	close(start)
	wg.Wait()
	if codes[0] != 201 || codes[1] != 201 || ids[0] == "" || ids[0] != ids[1] {
		t.Fatalf("codes %v, ids %v", codes, ids)
	}
	f.wantStored(2, 5, 5)
}

// An equal request that commits after this one found the requestId free and
// before it stores the list wins the unique key: this one returns the
// winner's list and charges nothing.
func TestListEmailSameRequestStoredMeanwhile(t *testing.T) {
	f := newListFixture(t)
	a := f.created("Contact", `{"LastName":"A","Email":"a@example.com"}`)
	b := f.created("Contact", `{"LastName":"B","Email":"b@example.com"}`)
	in := listEmailInput{RequestID: "meanwhile-1", Object: "Contact", TemplateID: f.tpl, RecipientIDs: []string{a, b}}
	winner := ""
	t.Cleanup(func() { testHookListEmailStore = nil })
	testHookListEmailStore = func() {
		testHookListEmailStore = nil
		out, err := f.s.CreateListEmail(context.Background(), Principal{Tenant: f.tenant, User: f.user}, f.mailer, in, nil, listDay)
		if err != nil {
			t.Error(err)
			return
		}
		winner = out.ID
	}
	got := f.post(f.readFixture, listBody("meanwhile-1", "Contact", f.tpl, b, a), 201).(map[string]any)
	if winner == "" || got["id"] != winner || got["pending"] != float64(2) {
		t.Fatalf("winner %q, answer %v", winner, got)
	}
	f.wantStored(1, 2, 2)
}
