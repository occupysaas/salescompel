package records

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/files"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

// newFileDB is a bin test tenant with the Postgres blob store.
func newFileDB(t *testing.T) *binDB {
	b := newBinDB(t)
	SetBlobStore(files.NewPostgres(b.pool))
	t.Cleanup(func() { SetBlobStore(nil) })
	return b
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// query runs SOQL as p, with p's sharing.
func (b *binDB) query(p Principal, text string) []map[string]any {
	b.t.Helper()
	var out []map[string]any
	if err := b.attempt(func(db database) error {
		res, err := Bind(db.(pgx.Tx), policy.ExecutionContext{Principal: p}, *p.Catalog).Query(b.ctx, text, soql.Options{})
		out = res.Records
		return err
	}); err != nil {
		b.t.Fatal(text, err)
	}
	return out
}

func (b *binDB) version(id string) map[string]any {
	b.t.Helper()
	rows := b.query(b.p, "SELECT Id, ContentDocumentId, Title, FileType, FileExtension, ContentSize, Checksum, VersionNumber, IsLatest, FirstPublishLocationId, OwnerId FROM ContentVersion WHERE Id = '"+id+"'")
	if len(rows) != 1 {
		b.t.Fatal("version", id, rows)
	}
	return rows[0]
}

func TestFileObjectsSeededDescribe(t *testing.T) {
	b := newFileDB(t)
	for object, blob := range map[string]string{"Attachment": "Body", "ContentVersion": "VersionData"} {
		d, err := Describe(b.p, object)
		if err != nil {
			t.Fatal(object, err)
		}
		i := slices.IndexFunc(d.Fields, func(f Field) bool { return f.Name == blob })
		if i < 0 || d.Fields[i].Type != "base64" {
			t.Fatalf("%s describe lacks base64 %s", object, blob)
		}
		names, err := readColumns(b.p, d, nil)
		if err != nil || slices.Contains(names, blob) {
			t.Fatalf("%s record read selects the blob: %v %v", object, names, err)
		}
	}
	if d, err := Describe(b.p, "ContentDocument"); err != nil || d.Createable {
		t.Fatal("ContentDocument is created through its version", err)
	}
}

func TestCreateVersionCreatesDocumentAndLinks(t *testing.T) {
	b := newFileDB(t)
	account := b.create("Account", map[string]any{"Name": "Files"})
	v := b.create("ContentVersion", map[string]any{"Title": "Hello", "PathOnClient": "hello.txt", "VersionData": b64("hello world"), "FirstPublishLocationId": account})
	row := b.version(v)
	doc, _ := row["ContentDocumentId"].(string)
	if !strings.HasPrefix(doc, "069") || row["FileType"] != "TEXT" || row["FileExtension"] != "txt" || row["VersionNumber"] != "1" || row["IsLatest"] != true {
		t.Fatalf("version %v", row)
	}
	docs := b.query(b.p, "SELECT Id, Title, LatestPublishedVersionId, FileType, FileExtension, ContentSize, OwnerId FROM ContentDocument")
	if len(docs) != 1 || docs[0]["Id"] != doc || docs[0]["LatestPublishedVersionId"] != v || docs[0]["Title"] != "Hello" || docs[0]["OwnerId"] != b.p.User || docs[0]["FileType"] != "TEXT" {
		t.Fatalf("documents %v", docs)
	}
	links := b.query(b.p, "SELECT LinkedEntityId, ShareType, Visibility FROM ContentDocumentLink WHERE ContentDocumentId = '"+doc+"' ORDER BY Visibility")
	want := []map[string]any{{"LinkedEntityId": b.p.User, "ShareType": "I", "Visibility": "AllUsers"}, {"LinkedEntityId": account, "ShareType": "I", "Visibility": "InternalUsers"}}
	if len(links) != 2 {
		t.Fatalf("links %v", links)
	}
	for i, l := range links {
		for k, w := range want[i] {
			if l[k] != w {
				t.Fatalf("link %d %s = %v, want %v (%v)", i, k, l[k], w, links)
			}
		}
	}
	// Without FirstPublishLocationId: one owner link, and the field reads
	// back as the owner.
	solo := b.version(b.create("ContentVersion", map[string]any{"PathOnClient": "solo.txt", "VersionData": b64("x")}))
	if solo["FirstPublishLocationId"] != b.p.User || solo["Title"] != "solo" {
		t.Fatal("solo version", solo)
	}
	if n := b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2", solo["ContentDocumentId"]); n != 1 {
		t.Fatal("solo links", n)
	}
	// A link to a record that doesn't exist is refused.
	if _, err := b.createAs(b.p, "ContentDocumentLink", map[string]any{"ContentDocumentId": doc, "LinkedEntityId": "001000000000009AAA"}); err == nil {
		t.Fatal("link to a missing account")
	}
}

func TestSecondVersionMovesLatest(t *testing.T) {
	b := newFileDB(t)
	first := b.create("ContentVersion", map[string]any{"Title": "One", "PathOnClient": "a.txt", "VersionData": b64("one")})
	doc := b.version(first)["ContentDocumentId"].(string)
	second := b.create("ContentVersion", map[string]any{"Title": "Two", "PathOnClient": "a.txt", "VersionData": b64("second"), "ContentDocumentId": doc})
	if r := b.version(second); r["VersionNumber"] != "2" || r["IsLatest"] != true || r["ContentDocumentId"] != doc {
		t.Fatal("second", r)
	}
	if r := b.version(first); r["IsLatest"] != false {
		t.Fatal("first still latest", r)
	}
	d := b.query(b.p, "SELECT LatestPublishedVersionId, Title, ContentSize FROM ContentDocument WHERE Id = '"+doc+"'")
	if len(d) != 1 || d[0]["LatestPublishedVersionId"] != second || d[0]["Title"] != "Two" {
		t.Fatal("document", d)
	}
	if n := b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2", doc); n != 1 {
		t.Fatal("a new version adds no links", n)
	}
}

func TestChecksumIsMD5(t *testing.T) {
	b := newFileDB(t)
	r := b.version(b.create("ContentVersion", map[string]any{"PathOnClient": "hello.txt", "VersionData": b64("hello world")}))
	if r["Checksum"] != "5eb63bbbe01eeed093cb22bb8f5acdc3" || fmt.Sprint(r["ContentSize"]) != "11" {
		t.Fatal(r)
	}
	att := b.create("Attachment", map[string]any{"Name": "a.txt", "ParentId": b.create("Account", map[string]any{"Name": "P"}), "Body": b64("hello world"), "ContentType": "text/plain"})
	if n := b.count("SELECT body_length FROM public.attachments WHERE tenant_id=$1 AND id=$2", att); n != 11 {
		t.Fatal("body length", n)
	}
	sum := md5.Sum([]byte("hello world"))
	if hex.EncodeToString(sum[:]) != "5eb63bbbe01eeed093cb22bb8f5acdc3" {
		t.Fatal("fixture")
	}
	// Both bodies are one blob.
	if n := b.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1"); n != 1 {
		t.Fatal("blobs", n)
	}
}

func TestSNOTEVersion(t *testing.T) {
	b := newFileDB(t)
	v := b.create("ContentVersion", map[string]any{"Title": "Note", "PathOnClient": "x.snote", "VersionData": b64("<p>Hi</p>")})
	rows := b.query(b.p, "SELECT Id, FileExtension FROM ContentVersion WHERE FileType = 'SNOTE'")
	if len(rows) != 1 || rows[0]["Id"] != v || rows[0]["FileExtension"] != "snote" {
		t.Fatal(rows)
	}
}

func TestAttachmentDeletedWithParent(t *testing.T) {
	b := newFileDB(t)
	account := b.create("Account", map[string]any{"Name": "Parent"})
	att := b.create("Attachment", map[string]any{"Name": "a.txt", "ParentId": account, "Body": b64("body")})
	v := b.create("ContentVersion", map[string]any{"PathOnClient": "f.txt", "VersionData": b64("f"), "FirstPublishLocationId": account})
	doc := b.version(v)["ContentDocumentId"].(string)
	b.mustRemove("Account", account)
	if b.live("Attachment", att) || b.binRow("Attachment", att).root != account {
		t.Fatal("attachment did not go to the bin with its account")
	}
	if n := b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND linked_entity_id=$2", account); n != 0 {
		t.Fatal("account link left", n)
	}
	if !b.live("ContentDocument", doc) {
		t.Fatal("the document stays: its owner link holds it")
	}
	if r := b.undeleteAs(b.p, account); !r[0].Success {
		t.Fatal("undelete", r[0].Err)
	}
	if !b.live("Attachment", att) || b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND linked_entity_id=$2", account) != 1 {
		t.Fatal("undelete did not restore the attachment and link")
	}
	// Deleting the document takes its versions and links.
	b.mustRemove("ContentDocument", doc)
	if b.live("ContentVersion", v) || b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2", doc) != 0 {
		t.Fatal("document children left")
	}
	if b.binCount(doc, "ContentDocument", "ContentVersion", "ContentDocumentLink") != 4 {
		t.Fatal("document bin rows", b.binCount(doc, "ContentDocument", "ContentVersion", "ContentDocumentLink"))
	}
}

func TestAttachmentReadFollowsParent(t *testing.T) {
	b := newFileDB(t)
	hidden := b.create("Account", map[string]any{"Name": "Hidden"})
	att := b.create("Attachment", map[string]any{"Name": "secret.txt", "ParentId": hidden, "Body": b64("s")})
	v := b.create("ContentVersion", map[string]any{"PathOnClient": "s.txt", "VersionData": b64("s"), "FirstPublishLocationId": hidden})
	user := b.standardUser(testUserID("005000000000FL1"), map[string]string{"Account": metadata.AccessNone})
	if rows := b.query(user, "SELECT Id FROM Attachment"); len(rows) != 0 {
		t.Fatal("attachment of a hidden account", rows)
	}
	if rows := b.query(user, "SELECT Id FROM ContentVersion"); len(rows) != 0 {
		t.Fatal("version linked only to a hidden account", rows)
	}
	if rows := b.query(b.p, "SELECT Id FROM Attachment WHERE ParentId = '"+hidden+"'"); len(rows) != 1 || rows[0]["Id"] != att {
		t.Fatal("admin", rows)
	}
	// Sharing the account opens both.
	public := b.standardUser(testUserID("005000000000FL2"), map[string]string{"Account": metadata.AccessRead})
	if rows := b.query(public, "SELECT Id FROM Attachment"); len(rows) != 1 {
		t.Fatal("readable account's attachment", rows)
	}
	if rows := b.query(public, "SELECT Id FROM ContentVersion WHERE Id = '"+v+"'"); len(rows) != 1 {
		t.Fatal("version linked to a readable account", rows)
	}
	// Reading a document through a link doesn't let a user change its links.
	link := b.text("SELECT id FROM public.content_document_links WHERE tenant_id=$1 AND linked_entity_id=$2", hidden)
	if err := b.attempt(func(db database) error { return deleteRecord(b.ctx, db, public, "ContentDocumentLink", link) }); err == nil || !strings.Contains(err.Error(), "INSUFFICIENT_ACCESS") {
		t.Fatal("reader deleted a link", err)
	}
	if err := b.attempt(func(db database) error { return deleteRecord(b.ctx, db, user, "ContentDocumentLink", link) }); err == nil || !strings.Contains(err.Error(), "NOT_FOUND") {
		t.Fatal("hidden link", err)
	}
	// The user's own file is theirs alone.
	own := b.mustCreateAs(user, "ContentVersion", map[string]any{"PathOnClient": "mine.txt", "VersionData": b64("m")})
	if rows := b.query(user, "SELECT Id FROM ContentVersion"); len(rows) != 1 || rows[0]["Id"] != own {
		t.Fatal("own version", rows)
	}
	if rows := b.query(public, "SELECT Id FROM ContentVersion WHERE Id = '"+own+"'"); len(rows) != 0 {
		t.Fatal("another user's private file", rows)
	}
	// A hidden parent can't take an attachment, and answers exactly as a
	// missing one (shr-11).
	_, hiddenErr := b.createAs(user, "Attachment", map[string]any{"Name": "x", "ParentId": hidden, "Body": b64("x")})
	_, missingErr := b.createAs(user, "Attachment", map[string]any{"Name": "x", "ParentId": testUserID("001000000000FL9"), "Body": b64("x")})
	if hiddenErr == nil || missingErr == nil || hiddenErr.Error() != missingErr.Error() {
		t.Fatalf("hidden %v, missing %v", hiddenErr, missingErr)
	}
	// Reading a document through a link doesn't let a user add a version.
	doc := b.version(v)["ContentDocumentId"].(string)
	if _, err := b.createAs(public, "ContentVersion", map[string]any{"PathOnClient": "n.txt", "VersionData": b64("n"), "ContentDocumentId": doc}); err == nil || !strings.Contains(err.Error(), "INSUFFICIENT_ACCESS") {
		t.Fatal("reader added a version", err)
	}
}

// A user may give a new file to another owner: the links the version makes
// are the system's, not checked against the writer's access.
func TestVersionForAnotherOwner(t *testing.T) {
	b := newFileDB(t)
	owner := b.standardUser(testUserID("005000000000FL4"), nil).User
	b.do(func(db database) { // the owner holds their profile's permissions
		if _, err := db.Exec(b.ctx, `INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 SELECT $3,u.tenant_id,u.id,p.permission_set_id FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id WHERE u.tenant_id=$1 AND u.id=$2`,
			b.p.Tenant, owner, testUserID("0Pa000000000FL4")); err != nil {
			b.t.Fatal(err)
		}
	})
	user := b.standardUser(testUserID("005000000000FL3"), map[string]string{"Account": metadata.AccessNone})
	v := b.mustCreateAs(user, "ContentVersion", map[string]any{"PathOnClient": "g.txt", "VersionData": b64("g"), "OwnerId": owner})
	doc := b.version(v)["ContentDocumentId"].(string)
	if n := b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2 AND linked_entity_id=$3", doc, owner); n != 1 {
		t.Fatal("owner link", n)
	}
}

func TestLoadVersionKeepsDocumentID(t *testing.T) {
	b := newFileDB(t)
	doc := testUserID("069000000000LD1")
	v := b.mustCreateAs(b.loader(), "ContentVersion", map[string]any{"PathOnClient": "l.txt", "VersionData": strings.NewReader("loaded"), "ContentDocumentId": doc})
	if r := b.version(v); r["ContentDocumentId"] != doc || r["VersionNumber"] != "1" {
		t.Fatal(r)
	}
	if !b.live("ContentDocument", doc) {
		t.Fatal("document not created with its source id")
	}
	if n := b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2", doc); n != 0 {
		t.Fatal("load mode created links", n)
	}
	// A body whose hash differs from the one expected is refused.
	_, err := b.createAs(b.loader(), "Attachment", map[string]any{"Name": "c", "ParentId": b.create("Account", map[string]any{"Name": "P"}),
		"Body": Blob{Reader: strings.NewReader("abc"), SHA256: strings.Repeat("0", 64)}})
	if err == nil || !strings.Contains(err.Error(), files.ErrHashMismatch.Error()) {
		t.Fatal("hash mismatch", err)
	}
}

func TestBlobWithoutStoreFails(t *testing.T) {
	b := newFileDB(t)
	SetBlobStore(nil)
	if _, err := b.createAs(b.p, "ContentVersion", map[string]any{"PathOnClient": "n.txt", "VersionData": b64("n")}); err == nil {
		t.Fatal("blob stored without a store")
	}
}
