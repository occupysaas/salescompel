package records

import (
	"testing"

	"salescompel/internal/metadata"
)

const (
	notDeleted    = "entity is not deleted"
	childAlone    = "Cannot undelete a record that was deleted with its parent. Undelete the parent first."
	parentDeleted = "Cannot undelete because a parent record is deleted."
)

// familyState is everything the Review Focus wants equal before the delete
// and after the undelete.
func familyState(b *binDB, f accountFamily, outsideQuote string) map[string]string {
	b.t.Helper()
	state := map[string]string{
		"campaign": b.text(campaignTotalsSQL, f.campaign),
		"sync": b.text(`SELECT concat_ws('|',(o.synced_quote_id=q.id)::text,q.is_syncing::text,(l.opportunity_line_item_id=$4)::text)
 FROM public.opportunities o, public.quotes q, public.quote_line_items l
 WHERE o.tenant_id=$1 AND o.id=$2 AND q.tenant_id=$1 AND q.id=$3 AND l.tenant_id=$1 AND l.quote_id=q.id`, f.opportunity, f.quote, f.line),
		"opportunity": b.text("SELECT concat_ws('|',amount,has_opportunity_line_item) FROM public.opportunities WHERE tenant_id=$1 AND id=$2", f.opportunity),
		"quote":       b.text("SELECT concat_ws('|',line_item_count,subtotal,total_price,grand_total) FROM public.quotes WHERE tenant_id=$1 AND id=$2", f.quote),
		"link":        b.text("SELECT coalesce(contact_id,'null') FROM public.quotes WHERE tenant_id=$1 AND id=$2", outsideQuote),
	}
	for _, r := range f.rows() {
		state["search "+r[1]] = b.text("SELECT count(*)::text FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=$2", r[1])
		state["created "+r[1]] = b.text("SELECT created_date::text FROM "+b.object(r[0]).TableSQL()+" WHERE tenant_id=$1 AND id=$2", r[1])
	}
	return state
}

// The Task 5 Account scenario, undeleted: every row comes back, with the
// cleared lookups, totals, sync pair and search entries it had. Manual
// shares do not come back (D30-30).
func TestUndeleteRoundTrip(t *testing.T) {
	b := newBinDB(t)
	f := newAccountFamily(b, "Round")
	outsideOpp := b.create("Opportunity", map[string]any{"Name": "Outside", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	outsideQuote := b.create("Quote", map[string]any{"Name": "Outside", "OpportunityId": outsideOpp, "ContactId": f.contacts[1]})
	// A link whose field is set again while the record is in the bin keeps
	// the new value.
	moved := b.create("Quote", map[string]any{"Name": "Moved", "OpportunityId": outsideOpp, "ContactId": f.contacts[1]})
	elsewhere := b.create("Contact", map[string]any{"LastName": "Elsewhere"})
	contact := b.object("Contact")
	if _, err := b.pool.Exec(b.ctx, `INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level)
 VALUES($1,$2,$3,$4,$5,'Read')`, b.p.Tenant, "02c"+f.contacts[0][3:], contact.ID, f.contacts[0], "005000000000002AAA"); err != nil {
		t.Fatal(err)
	}
	before := familyState(b, f, outsideQuote)
	if before["search "+f.contacts[0]] == "0" || before["link"] != f.contacts[1] {
		t.Fatal("fixture", before)
	}
	stamp := b.text("SELECT system_modstamp::text FROM public.accounts WHERE tenant_id=$1 AND id=$2", f.account)

	b.mustRemove("Account", f.account)
	if b.text("SELECT coalesce(contact_id,'null') FROM public.quotes WHERE tenant_id=$1 AND id=$2", outsideQuote) != "null" {
		t.Fatal("the delete did not clear the outside quote's contact")
	}
	b.update("Quote", moved, map[string]any{"ContactId": elsewhere})
	succeeded(b, b.undelete(f.account[:15])[0], f.account)
	if got := b.text("SELECT coalesce(contact_id,'null') FROM public.quotes WHERE tenant_id=$1 AND id=$2", moved); got != elsewhere {
		t.Error("a link overwrote a value set while in the bin", got)
	}

	var objects []string
	for _, r := range f.rows() {
		objects = append(objects, r[0])
		if !b.live(r[0], r[1]) {
			t.Fatal("not restored", r)
		}
	}
	if n := b.binCount(f.account, objects...); n != 0 {
		t.Fatal("bin rows remain", n)
	}
	after := familyState(b, f, outsideQuote)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s: %s before the delete, %s after the undelete", k, v, after[k])
		}
	}
	if n := b.count("SELECT count(*) FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=$2", f.contacts[0]); n != 0 {
		t.Error("a manual share came back", n)
	}
	got := b.text("SELECT concat_ws('|',(system_modstamp>$3::timestamptz)::text,(last_modified_date=system_modstamp)::text,is_deleted::text) FROM public.accounts WHERE tenant_id=$1 AND id=$2", f.account, stamp)
	if got != "true|true|false" {
		t.Error("account audit after undelete", got)
	}
}

func TestUndeleteRefusals(t *testing.T) {
	b := newBinDB(t)
	f := newAccountFamily(b, "Refused")
	b.mustRemove("Account", f.account)

	// A parent outside the record's own delete went to the bin later.
	parent := b.create("Account", map[string]any{"Name": "Parent"})
	orphan := b.create("Contact", map[string]any{"LastName": "Orphan", "AccountId": parent})
	b.mustRemove("Contact", orphan)
	b.mustRemove("Account", parent)

	// A unique external ID taken while the record is in the bin.
	dup := b.create("Account", map[string]any{"Name": "Dup", "Compat_Key__c": "undelete-dup"})
	b.mustRemove("Account", dup)
	b.create("Account", map[string]any{"Name": "Taker", "Compat_Key__c": "undelete-dup"})

	live := b.create("Account", map[string]any{"Name": "Live"})
	good := b.create("Account", map[string]any{"Name": "Good"})
	b.mustRemove("Account", good)
	unknown := "001" + live[3:14] + "Z"

	r := b.undelete(f.contacts[0], orphan, dup, live, unknown, "bogus", good[:15], f.account)
	failed(b, r[0], f.contacts[0], "UNDELETE_FAILED", childAlone)
	failed(b, r[1], orphan, "UNDELETE_FAILED", parentDeleted)
	if r[2].Success || r[2].Err == nil || r[2].Err.Code != "DUPLICATE_VALUE" || r[2].ID != dup {
		t.Fatalf("duplicate result %+v %+v", r[2], r[2].Err)
	}
	failed(b, r[3], live, "UNDELETE_FAILED", notDeleted)
	if r[4].Success || r[4].Err == nil || r[4].Err.Code != "UNDELETE_FAILED" || r[4].Err.Message != notDeleted {
		t.Fatalf("unknown id %+v %+v", r[4], r[4].Err)
	}
	failed(b, r[5], "bogus", "UNDELETE_FAILED", notDeleted)
	succeeded(b, r[6], good)
	succeeded(b, r[7], f.account)
	if b.live("Contact", orphan) || b.live("Account", dup) || !b.binRow("Account", dup).found || !b.binRow("Contact", orphan).found {
		t.Fatal("a refused id was restored")
	}
	if !b.live("Account", good) || !b.live("Contact", f.contacts[0]) {
		t.Fatal("a good id was not restored")
	}

	// Access: a user who can't see the row gets the unknown-id answer; one
	// who can see it without owner-level access is refused.
	hidden := b.create("Account", map[string]any{"Name": "Hidden"})
	b.mustRemove("Account", hidden)
	private := b.standardUser("005000000000011AAA", map[string]string{"Account": metadata.AccessNone})
	failed(b, b.undeleteAs(private, hidden)[0], hidden, "UNDELETE_FAILED", notDeleted)
	public := b.standardUser("005000000000012AAA", nil)
	failed(b, b.undeleteAs(public, hidden)[0], hidden, "INSUFFICIENT_ACCESS_OR_READONLY", "insufficient access rights on object id")
	if b.live("Account", hidden) {
		t.Fatal("restored without access")
	}
}

// A lead's delete clears LeadId on memberships that also name a contact
// (a hook, not a SetNull); the undelete puts it back.
func TestUndeleteLeadMemberLink(t *testing.T) {
	b := newBinDB(t)
	campaign := b.create("Campaign", map[string]any{"Name": "Linked"})
	lead := b.create("Lead", map[string]any{"LastName": "Linked", "Company": "Co"})
	contact := b.create("Contact", map[string]any{"LastName": "Linked"})
	// A converted lead's memberships name its contact too.
	if _, err := b.pool.Exec(b.ctx, "UPDATE public.leads SET is_converted=true,converted_contact_id=$3 WHERE tenant_id=$1 AND id=$2", b.p.Tenant, lead, contact); err != nil {
		t.Fatal(err)
	}
	member := b.create("CampaignMember", map[string]any{"CampaignId": campaign, "ContactId": contact, "LeadId": lead})
	totals := b.text(campaignTotalsSQL, campaign)
	b.mustRemove("Lead", lead)
	if got := b.text("SELECT coalesce(lead_id,'null') FROM public.campaign_members WHERE tenant_id=$1 AND id=$2", member); got != "null" {
		t.Fatal("lead link not cleared", got)
	}
	succeeded(b, b.undelete(lead)[0], lead)
	if got := b.text("SELECT coalesce(lead_id,'null') FROM public.campaign_members WHERE tenant_id=$1 AND id=$2", member); got != lead {
		t.Fatal("lead link not restored", got)
	}
	if got := b.text(campaignTotalsSQL, campaign); got != totals {
		t.Fatalf("campaign totals %s, before %s", got, totals)
	}
}

// Undeleting one side of a synced line pair brings its mirror back, and the
// opportunity and quote totals return.
func TestUndeleteSyncedLine(t *testing.T) {
	b := newBinDB(t)
	f := newAccountFamily(b, "Synced")
	before := familyState(b, f, f.quote)
	for _, side := range [][2]string{{"OpportunityLineItem", f.line}, {"QuoteLineItem", f.quoteLine}} {
		b.mustRemove(side[0], side[1])
		if b.live("OpportunityLineItem", f.line) || b.live("QuoteLineItem", f.quoteLine) {
			t.Fatal("the mirror stayed", side)
		}
		succeeded(b, b.undelete(side[1])[0], side[1])
		after := familyState(b, f, f.quote)
		for _, k := range []string{"sync", "opportunity", "quote", "campaign"} {
			if after[k] != before[k] {
				t.Errorf("%s after undeleting %s: %s, before %s", k, side[0], after[k], before[k])
			}
		}
		if n := b.binCount(f.line, "OpportunityLineItem") + b.binCount(f.quoteLine, "QuoteLineItem"); n != 0 {
			t.Fatal("pair rows remain in the bin", side, n)
		}
	}
}

// A field added and another dropped while the record is in the bin.
func TestUndeleteAfterSchemaChange(t *testing.T) {
	b := newBinDB(t)
	b.customObjects([]string{"Thing__c"}, []metadata.FieldInput{{Object: "Thing__c", Name: "Old__c", Label: "Old", Type: "Text", Length: 20}})
	thing := b.create("Thing__c", map[string]any{"Name": "T", "Old__c": "gone"})
	b.mustRemove("Thing__c", thing)
	if err := metadata.DeleteField(b.ctx, b.pool, b.p.Tenant, "Thing__c", "Old__c"); err != nil {
		t.Fatal(err)
	}
	b.customObjects(nil, []metadata.FieldInput{{Object: "Thing__c", Name: "New__c", Label: "New", Type: "Text", Length: 20}})
	succeeded(b, b.undelete(thing)[0], thing)
	o := b.object("Thing__c")
	column := ""
	for _, fd := range o.Fields {
		if fd.Name == "New__c" {
			column = fd.Column
		}
	}
	if got := b.text("SELECT concat_ws('|',name,coalesce("+column+",'null')) FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", thing); got != "T|null" {
		t.Fatal("restored row", got)
	}
}

func TestEmptyRecycleBin(t *testing.T) {
	b := newBinDB(t)
	f := newAccountFamily(b, "Emptied")
	b.mustRemove("Account", f.account)
	live := b.create("Account", map[string]any{"Name": "Live"})
	r := b.empty(f.contacts[0], f.account[:15], live)
	if len(r) != 3 {
		t.Fatal(r)
	}
	failed(b, r[0], f.contacts[0], "INVALID_ID_FIELD", "not in recycle bin")
	succeeded(b, r[1], f.account)
	failed(b, r[2], live, "INVALID_ID_FIELD", "not in recycle bin")
	var objects []string
	for _, row := range f.rows() {
		objects = append(objects, row[0])
	}
	if n := b.binCount(f.account, objects...); n != 0 {
		t.Fatal("bin rows remain", n)
	}
	failed(b, b.undelete(f.account)[0], f.account, "UNDELETE_FAILED", notDeleted)
	if !b.live("Account", live) {
		t.Fatal("the live account went")
	}

	hidden := b.create("Account", map[string]any{"Name": "Hidden"})
	b.mustRemove("Account", hidden)
	private := b.standardUser("005000000000013AAA", map[string]string{"Account": metadata.AccessNone})
	var got []BinResult
	if err := b.binTx(private, func(t *Tx) (err error) { got, err = t.EmptyRecycleBin(b.ctx, []string{hidden}); return }); err != nil {
		t.Fatal(err)
	}
	failed(b, got[0], hidden, "INVALID_ID_FIELD", "not in recycle bin")
	public := b.standardUser("005000000000014AAA", nil)
	if err := b.binTx(public, func(t *Tx) (err error) { got, err = t.EmptyRecycleBin(b.ctx, []string{hidden}); return }); err != nil {
		t.Fatal(err)
	}
	failed(b, got[0], hidden, "INSUFFICIENT_ACCESS_OR_READONLY", "insufficient access rights on object id")
	if !b.binRow("Account", hidden).found {
		t.Fatal("emptied without access")
	}
}

func TestBinRootsVisibility(t *testing.T) {
	b := newBinDB(t)
	owner := b.standardUser("005000000000021AAA", nil)
	other := b.standardUser("005000000000022AAA", nil)
	admin := b.p
	var mine []string
	b.p = owner
	for _, name := range []string{"First", "Second", "Third"} {
		id := b.create("Account", map[string]any{"Name": name})
		b.create("Contact", map[string]any{"LastName": name, "AccountId": id})
		b.mustRemove("Account", id)
		mine = append([]string{id}, mine...) // newest first
	}
	b.p = admin
	foreign := b.create("Account", map[string]any{"Name": "Admin's"})
	b.mustRemove("Account", foreign)

	roots := func(p Principal, limit int, after string) ([]BinRoot, string) {
		var out []BinRoot
		var next string
		if err := b.binTx(p, func(t *Tx) (err error) { out, next, err = t.BinRoots(b.ctx, limit, after); return }); err != nil {
			b.t.Fatal(err)
		}
		return out, next
	}
	page, next := roots(owner, 2, "")
	if len(page) != 2 || next == "" || page[0].ID != mine[0] || page[1].ID != mine[1] {
		t.Fatalf("owner page 1 %+v next %q", page, next)
	}
	if page[0].Object != "Account" || page[0].Name != "Third" || page[0].DeletedByID != owner.User || page[0].DeletedDate.IsZero() {
		t.Fatalf("root %+v", page[0])
	}
	page, next = roots(owner, 2, next)
	if len(page) != 1 || next != "" || page[0].ID != mine[2] {
		t.Fatalf("owner page 2 %+v next %q", page, next)
	}
	if page, _ = roots(other, 10, ""); len(page) != 0 {
		t.Fatalf("another standard user sees %+v", page)
	}
	page, _ = roots(admin, 10, "")
	if len(page) != 4 || page[0].ID != foreign {
		t.Fatalf("modify all sees %+v", page)
	}
	for i := 1; i < len(page); i++ {
		if page[i].DeletedDate.After(page[i-1].DeletedDate) {
			t.Fatal("not newest first", page)
		}
	}
}
