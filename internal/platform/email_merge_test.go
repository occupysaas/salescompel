package platform

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// mergeFixture is an admin (f.user) and a standard user b, with Private
// org-wide defaults on Contact, Account, Opportunity and Campaign, and
// Contact.Phone hidden from the Standard User profile.
type mergeFixture struct {
	writeFixture
	b string
}

func newMergeFixture(t *testing.T) mergeFixture {
	t.Helper()
	f := newWriteFixture(t)
	b := sharingUser(t, f, "merge-b", "Standard User")
	for _, object := range []string{"Contact", "Account", "Opportunity", "Campaign"} {
		setOWD(t, f, object, "None")
	}
	hideStandardField(t, f, "Contact.Phone")
	return mergeFixture{f, b}
}

// hideStandardField removes read and edit on field from the Standard User
// profile.
func hideStandardField(t *testing.T, f writeFixture, field string) {
	t.Helper()
	conversionSQL(t, f, `UPDATE sc_setup.field_permissions g SET permissions_read=false,permissions_edit=false FROM sc_setup.profiles p
		WHERE p.tenant_id=$1 AND p.name='Standard User' AND g.tenant_id=p.tenant_id AND g.parent_id=p.permission_set_id AND g.field=$2`, field)
}

// template stores an active template of typ in unfiled$public, as a deploy
// does, and returns its ID.
func (f mergeFixture) template(t *testing.T, typ, subject, body, htmlValue string) string {
	t.Helper()
	return f.templateRow(t, typ, "", true, subject, body, htmlValue)
}

func (f mergeFixture) templateRow(t *testing.T, typ, uiType string, active bool, subject, body, htmlValue string) string {
	t.Helper()
	return insertTemplate(t, f.writeFixture, typ, uiType, active, subject, body, htmlValue)
}

// insertTemplate stores a template of typ (uiType "" is Aloha) in
// unfiled$public with f's owner role, as a deploy does, and returns its ID.
func insertTemplate(t *testing.T, f writeFixture, typ, uiType string, active bool, subject, body, htmlValue string) string {
	t.Helper()
	ctx := context.Background()
	org := f.one("SELECT Id FROM Organization", "Id")
	id := testID("00X")
	ui := "Aloha"
	var text, markup any
	if uiType != "" {
		ui = uiType
	}
	if body != "" {
		text = body
	}
	if htmlValue != "" {
		markup = htmlValue
	}
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `INSERT INTO sc_setup.email_templates(tenant_id,id,folder_name,folder_id,developer_name,name,template_type,ui_type,is_active,subject,body,html_value,content,created_by,modified_by)
			VALUES($1,$2,'unfiled$public',$3,$4::text,$4::text,$5,$6,$7,$8,$9,$10,$11,$12,$12)`,
			f.tenant, id, org, "Merge_"+id, typ, ui, active, subject, text, markup, []byte(body+htmlValue), f.user)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// merge runs mergeTemplate as user in a request transaction.
func (f mergeFixture) merge(t *testing.T, user, template, recipient, related string) (mergedEmail, *actionError) {
	t.Helper()
	var out mergedEmail
	var refused *actionError
	if err := as(t, f.writeFixture, user, func(s *Store, p Principal) error {
		out, refused = s.mergeTemplate(context.Background(), p, template, recipient, related)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out, refused
}

// mergeText merges and fails on a refusal; it returns the text part.
func (f mergeFixture) mergeText(t *testing.T, user, template, recipient, related string) string {
	t.Helper()
	out, refused := f.merge(t, user, template, recipient, related)
	if refused != nil {
		t.Fatalf("merge refused: %+v", refused)
	}
	return out.Text
}

func TestMergeSources(t *testing.T) {
	f := newMergeFixture(t)
	f.sqlAs(`UPDATE sc_setup.users SET first_name='Sender' WHERE tenant_id=$1 AND id=$2`, f.tenant, f.user)
	acme := mustCreate(t, f.writeFixture, f.user, "Account", map[string]any{"Name": "Acme"})
	globex := mustCreate(t, f.writeFixture, f.user, "Account", map[string]any{"Name": "Globex"})
	ada := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"FirstName": "Ada", "LastName": "Lovelace", "AccountId": acme})
	alone := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"FirstName": "Alan", "LastName": "Turing"})
	deal := mustCreate(t, f.writeFixture, f.user, "Opportunity", map[string]any{"Name": "Deal", "StageName": "Prospecting", "CloseDate": "2026-12-31", "AccountId": globex})
	tpl := f.template(t, "text", "Hi {!Contact.FirstName}",
		"{!Opportunity.Name}|{!Account.Name}|{!Contact.CreatedDate}|{!User.FirstName}|{!Organization.Name, org}|{!Case.Subject, case}|{!Receiving_User.FirstName, ru}", "")
	out, refused := f.merge(t, f.user, tpl, ada, deal)
	if refused != nil {
		t.Fatal(refused)
	}
	created, _ := f.emailRow(t, "SELECT CreatedDate FROM Contact WHERE Id = '"+ada+"'")["CreatedDate"].(string)
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`).MatchString(created) {
		t.Fatalf("CreatedDate %q", created)
	}
	if want := "Deal|Acme|" + created[:10] + "|Sender|org|case|ru"; out.Text != want || out.Subject != "Hi Ada" || out.HTML != "" {
		t.Fatalf("merged %+v, want text %q", out, want)
	}
	// Recipient first; a Contact with no Account gives the Opportunity's.
	if got := f.mergeText(t, f.user, tpl, alone, deal); !strings.HasPrefix(got, "Deal|Globex|") {
		t.Fatalf("contact without account: %q", got)
	}
}

// TestMergeSameObjectRecipientFirst: with a recipient and a related record of
// the same object, {!Contact.X} reads the recipient (D79-02).
func TestMergeSameObjectRecipientFirst(t *testing.T) {
	f := newMergeFixture(t)
	a := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Recipient"})
	b := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Related"})
	tpl := f.template(t, "text", "Hi {!Contact.LastName}", "{!Contact.LastName}", "")
	out, refused := f.merge(t, f.user, tpl, a, b)
	if refused != nil || out.Text != "Recipient" || out.Subject != "Hi Recipient" {
		t.Fatalf("recipient A, related B: %+v %+v", out, refused)
	}
	if got := f.mergeText(t, f.user, tpl, b, a); got != "Related" {
		t.Fatalf("recipient B, related A: %q", got)
	}
}

// TestMergeUserAlwaysSender: {!User.X} merges the sender, also when the
// recipient or the related record is another user (D79-02).
func TestMergeUserAlwaysSender(t *testing.T) {
	f := newMergeFixture(t)
	f.sqlAs(`UPDATE sc_setup.users SET first_name='Sender' WHERE tenant_id=$1 AND id=$2`, f.tenant, f.user)
	f.sqlAs(`UPDATE sc_setup.users SET first_name='Other' WHERE tenant_id=$1 AND id=$2`, f.tenant, f.b)
	if got := f.emailRow(t, "SELECT FirstName FROM User WHERE Id = '"+f.b+"'")["FirstName"]; got != "Other" {
		t.Fatalf("the other user reads as %v", got)
	}
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Reader"})
	tpl := f.template(t, "text", "From {!User.FirstName}", "{!User.FirstName}", "")
	for name, ids := range map[string][2]string{"user as recipient": {f.b, ""}, "user as related record": {contact, f.b}} {
		out, refused := f.merge(t, f.user, tpl, ids[0], ids[1])
		if refused != nil || out.Text != "Sender" || out.Subject != "From Sender" {
			t.Errorf("%s: %+v %+v", name, out, refused)
		}
	}
}

func TestMergeHiddenFieldBlank(t *testing.T) {
	f := newMergeFixture(t)
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Shown", "Phone": "555-0100", "OwnerId": f.b})
	tpl := f.template(t, "text", "Call {!Contact.Phone, none}", "{!Contact.Phone, none} {!Contact.LastName}", "")
	if got := f.mergeText(t, f.user, tpl, contact, ""); got != "555-0100 Shown" {
		t.Fatalf("admin: %q", got)
	}
	out, refused := f.merge(t, f.b, tpl, contact, "")
	if refused != nil || out.Text != "none Shown" || out.Subject != "Call none" {
		t.Fatalf("standard user: %+v %+v", out, refused)
	}
}

func TestMergeHiddenRecordRefused(t *testing.T) {
	f := newMergeFixture(t)
	own := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Own", "OwnerId": f.b})
	hidden := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Hidden"})
	hiddenDeal := mustCreate(t, f.writeFixture, f.user, "Opportunity", map[string]any{"Name": "Hidden", "StageName": "Prospecting", "CloseDate": "2026-12-31"})
	tpl := f.template(t, "text", "Hello", "Plain text", "")
	for name, ids := range map[string][2]string{
		"hidden recipient": {hidden, ""},
		"missing":          {testID("003"), ""},
		"malformed":        {"003xyz", ""},
		// 15 characters: Normalize refuses it for its characters. SOQL
		// would refuse the ID literal '003' as well; no 15- or 18-character
		// ID holds both a valid ID and a working injection.
		"quote in ID":    {"003' OR Id!='ab", ""},
		"unknown prefix": {testID("zzz"), ""},
		"hidden related": {own, hiddenDeal},
	} {
		_, refused := f.merge(t, f.b, tpl, ids[0], ids[1])
		if refused == nil || refused.StatusCode != "INVALID_CROSS_REFERENCE_KEY" || refused.Message != "invalid cross reference id" {
			t.Errorf("%s: %+v", name, refused)
		}
	}
	if got := f.mergeText(t, f.user, tpl, hidden, hiddenDeal); got != "Plain text" {
		t.Fatalf("admin: %q", got)
	}
}

// TestMergeHiddenParentBlank: a parent the sender can't read merges blank.
// Owning a Contact gives Read on its Account through the implicit parent
// rule (D34-21), so the hidden parent here is a Campaign named by an owned
// Opportunity; the Contact-to-Account case is TestMergeViewAllContactParentBlank.
func TestMergeHiddenParentBlank(t *testing.T) {
	f := newMergeFixture(t)
	hidden := mustCreate(t, f.writeFixture, f.user, "Campaign", map[string]any{"Name": "Hidden campaign"})
	shown := mustCreate(t, f.writeFixture, f.user, "Campaign", map[string]any{"Name": "Own campaign", "OwnerId": f.b})
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Own", "OwnerId": f.b})
	tpl := f.template(t, "text", "Hello", "[{!Campaign.Name, blank}]", "")
	for campaign, want := range map[string]string{hidden: "[blank]", shown: "[Own campaign]"} {
		deal := mustCreate(t, f.writeFixture, f.user, "Opportunity", map[string]any{"Name": "Deal", "StageName": "Prospecting", "CloseDate": "2026-12-31", "CampaignId": campaign, "OwnerId": f.b})
		if got := f.mergeText(t, f.b, tpl, contact, deal); got != want {
			t.Errorf("campaign %s: %q, want %q", campaign, got, want)
		}
	}
}

// TestMergeViewAllContactParentBlank is Review Focus 1's hidden parent:
// View All on Contact reads a Contact without implying its Account.
func TestMergeViewAllContactParentBlank(t *testing.T) {
	f := newMergeFixture(t)
	set := f.created("PermissionSet", `{"Name":"ViewContacts","Label":"View Contacts"}`)
	f.created("ObjectPermissions", `{"ParentId":"`+set+`","SobjectType":"Contact","PermissionsRead":true,"PermissionsViewAllRecords":true}`)
	f.created("PermissionSetAssignment", `{"AssigneeId":"`+f.b+`","PermissionSetId":"`+set+`"}`)
	account := mustCreate(t, f.writeFixture, f.user, "Account", map[string]any{"Name": "Private account"})
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Viewed", "AccountId": account})
	tpl := f.template(t, "text", "Hello", "{!Contact.LastName}[{!Contact.AccountId}][{!Account.Name}]", "")
	if got := f.mergeText(t, f.user, tpl, contact, ""); got != "Viewed["+account+"][Private account]" {
		t.Fatalf("admin: %q", got)
	}
	if got := f.mergeText(t, f.b, tpl, contact, ""); got != "Viewed["+account+"][]" {
		t.Fatalf("view all contacts: %q", got)
	}
}

func TestMergeLookupHiddenParentBlank(t *testing.T) {
	f := newMergeFixture(t)
	hideStandardField(t, f.writeFixture, "Contact.AccountId")
	account := mustCreate(t, f.writeFixture, f.user, "Account", map[string]any{"Name": "Own account", "OwnerId": f.b})
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Own", "AccountId": account, "OwnerId": f.b})
	tpl := f.template(t, "text", "Hello", "[{!Account.Name}]", "")
	if got := f.mergeText(t, f.user, tpl, contact, ""); got != "[Own account]" {
		t.Fatalf("admin: %q", got)
	}
	if got := f.mergeText(t, f.b, tpl, contact, ""); got != "[]" {
		t.Fatalf("standard user: %q", got)
	}
	// A hidden lookup on the recipient ends the search: the related
	// record's Account is not used instead (D79-03).
	other := mustCreate(t, f.writeFixture, f.user, "Account", map[string]any{"Name": "Other account", "OwnerId": f.b})
	deal := mustCreate(t, f.writeFixture, f.user, "Opportunity", map[string]any{"Name": "Deal", "StageName": "Prospecting", "CloseDate": "2026-12-31", "AccountId": other, "OwnerId": f.b})
	if got := f.mergeText(t, f.b, tpl, contact, deal); got != "[]" {
		t.Fatalf("standard user with related opportunity: %q", got)
	}
}

func TestMergeValuesFormatted(t *testing.T) {
	f := newMergeFixture(t)
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Values"})
	deal := mustCreate(t, f.writeFixture, f.user, "Opportunity", map[string]any{"Name": "Deal", "StageName": "Prospecting", "CloseDate": "2026-12-31", "Amount": "1250.5"})
	event := mustCreate(t, f.writeFixture, f.user, "Event", map[string]any{"Subject": "Visit", "StartDateTime": "2026-12-11T09:00:00Z", "EndDateTime": "2026-12-11T10:00:00Z", "WhoId": contact})
	tpl := f.template(t, "text", "Hello", "{!Opportunity.CloseDate}|{!Opportunity.Amount}|{!Opportunity.Description, null}|{!Event.StartDateTime}|{!Event.IsAllDayEvent}", "")
	got := f.mergeText(t, f.user, tpl, contact, deal)
	if want := "2026-12-31|1250.5|null|"; !strings.HasPrefix(got, want) {
		t.Fatalf("opportunity values: %q, want prefix %q", got, want)
	}
	got = f.mergeText(t, f.user, tpl, contact, event)
	if !regexp.MustCompile(`\|2026-12-11T09:00:00\.000\+0000\|false$`).MatchString(got) {
		t.Fatalf("event values: %q", got)
	}
}

func TestMergeTemplateNotFound(t *testing.T) {
	f := newMergeFixture(t)
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Own", "OwnerId": f.b})
	seeded, _ := seedEmailTemplates(t, f.readFixture)
	inactive := f.templateRow(t, "text", "", false, "Hello", "Body", "")
	other := newMergeFixture(t)
	foreign := other.template(t, "text", "Hello", "Body", "")
	for name, c := range map[string]struct{ user, id string }{
		"missing":       {f.user, testID("00X")},
		"malformed":     {f.user, "00Xbad"},
		"inactive":      {f.user, inactive},
		"other tenant":  {f.user, foreign},
		"shared folder": {f.b, seeded["Shared"]},
		"hidden folder": {f.b, seeded["Hidden"]},
	} {
		_, refused := f.merge(t, c.user, c.id, contact, "")
		if refused == nil || refused.StatusCode != "INVALID_INPUT" || refused.Message != "email template id not found: "+c.id {
			t.Errorf("%s: %+v", name, refused)
		}
	}
	if _, refused := f.merge(t, f.user, seeded["Shared"], contact, ""); refused != nil {
		t.Fatalf("admin reads the shared folder: %+v", refused)
	}
	for ui, msg := range map[string]string{"": "Visualforce email templates aren't supported.", "SFX": "Lightning email templates aren't supported yet."} {
		typ := "visualforce"
		if ui != "" {
			typ = "custom"
		}
		_, refused := f.merge(t, f.user, f.templateRow(t, typ, ui, true, "Hello", "", "<p>Hi</p>"), contact, "")
		if refused == nil || refused.StatusCode != "INVALID_INPUT" || refused.Message != msg {
			t.Errorf("%s %s: %+v", typ, ui, refused)
		}
	}
}

func TestMergeTenantIsolation(t *testing.T) {
	f := newMergeFixture(t)
	other := newMergeFixture(t)
	foreign := mustCreate(t, other.writeFixture, other.user, "Contact", map[string]any{"LastName": "Foreign"})
	tpl := f.template(t, "text", "Hello", "{!Contact.LastName}", "")
	_, refused := f.merge(t, f.user, tpl, foreign, "")
	if refused == nil || refused.StatusCode != "INVALID_CROSS_REFERENCE_KEY" {
		t.Fatalf("other tenant's contact: %+v", refused)
	}
}

func TestMergeHTMLParts(t *testing.T) {
	f := newMergeFixture(t)
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"FirstName": "<b>Tom & Jerry</b>", "LastName": "{!User.Email}"})
	tpl := f.template(t, "html", "Hi {!Contact.FirstName}", "", "<p>Hi {!Contact.FirstName} {!Contact.LastName}</p>")
	out, refused := f.merge(t, f.user, tpl, contact, "")
	if refused != nil {
		t.Fatal(refused)
	}
	if out.HTML != "<p>Hi &lt;b&gt;Tom &amp; Jerry&lt;/b&gt; {!User.Email}</p>" || out.Text != "Hi <b>Tom & Jerry</b> {!User.Email}" {
		t.Fatalf("parts: %+v", out)
	}
	withText := f.template(t, "custom", "Hello", "Text {!Contact.LastName}", "<p>Markup</p>")
	if out, _ := f.merge(t, f.user, withText, contact, ""); out.Text != "Text {!User.Email}" || out.HTML != "<p>Markup</p>" {
		t.Fatalf("custom with text: %+v", out)
	}
}

func TestMergeSubjectCut(t *testing.T) {
	f := newMergeFixture(t)
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"FirstName": "Line\r\nBcc: x@example.com", "LastName": strings.Repeat("é", 80)})
	tpl := f.template(t, "text", "{!Contact.FirstName} {!Contact.LastName}{!Contact.LastName}{!Contact.LastName}", "Body", "")
	out, _ := f.merge(t, f.user, tpl, contact, "")
	if strings.ContainsAny(out.Subject, "\r\n") || !strings.HasPrefix(out.Subject, "Line Bcc: x@example.com ") || len([]rune(out.Subject)) != mergedSubjectMax {
		t.Fatalf("subject %q (%d runes)", out.Subject, len([]rune(out.Subject)))
	}
}

func TestMergeSOQLFromCatalog(t *testing.T) {
	f := newMergeFixture(t)
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Safe"})
	tpl := f.template(t, "text", "Hello", "[{!Contact.Name) FROM User --}][{!Contact.LastName}][{!Contact.OwnerFullName, x}][{!Contact.Account.Name, two}]", "")
	if got := f.mergeText(t, f.user, tpl, contact, ""); got != "[][Safe][x][two]" {
		t.Fatalf("merged %q", got)
	}
}

// emailRow returns the single row q finds as the admin.
func (f mergeFixture) emailRow(t *testing.T, q string) map[string]any {
	t.Helper()
	res := queryAs(t, f.writeFixture, f.user, q)
	if len(res.Records) != 1 {
		t.Fatalf("%s: %d rows", q, len(res.Records))
	}
	return res.Records[0]
}

// The values of one email are bounded, whatever a template repeats.
func TestMergeTooLarge(t *testing.T) {
	f := newMergeFixture(t)
	contact := mustCreate(t, f.writeFixture, f.user, "Contact", map[string]any{"LastName": "Long", "Description": strings.Repeat("d", 32000)})
	fits := f.template(t, "text", "Fits", strings.Repeat("{!Contact.Description}", 100), "")
	if out := f.mergeText(t, f.user, fits, contact, ""); len(out) != 3200000 {
		t.Fatalf("merged %d bytes", len(out))
	}
	large := f.template(t, "html", "Large", strings.Repeat("{!Contact.Description}", 100), strings.Repeat("{!Contact.Description}", 100))
	if out, refused := f.merge(t, f.user, large, contact, ""); refused != errMergedTooLarge || out != (mergedEmail{}) {
		t.Fatalf("refused %+v", refused)
	}
}
