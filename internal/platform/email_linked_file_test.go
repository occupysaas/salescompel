package platform

import (
	"context"
	"encoding/base64"
	"slices"
	"testing"
)

// signedIn gives a REST fixture for a user made by sharingUser under name.
func signedIn(f writeFixture, user, name string) readFixture {
	f.t.Helper()
	u, e := f.s.VerifyLogin(context.Background(), name+"."+f.tenant+"@example.com", "long-password", f.now)
	if e != nil {
		f.t.Fatal(e)
	}
	v := issueTest(f.t, f.s, TokenGrant{ClientID: f.app, User: u, Scope: "api"}, f.now)
	r := f.readFixture
	r.user, r.token = user, v.Access
	return r
}

// TestEmailLinkedFileFailsClosed (Review Focus 3, D79-13, G79-12): A's
// ContentDocument is linked to A's logged EmailMessage (besides the link to
// A that every new document gets). B, a peer in A's role (not above A, so
// not reading A's records as A's manager), reads the email through its
// Task's Account under a Public Read Only default, yet reads neither the
// document, its version nor the link. A and a View All Data user read all
// three.
//
// The depth limit: sharer.clause returns FALSE past depth 4. Following the
// link through the email (document, link, EmailMessage, Task, Account) is
// four steps from a ContentDocument query, so the limit alone would admit B
// there, and five from a ContentVersion or ContentDocumentLink query, where
// it would not. The document clause therefore never admits through a link to
// an EmailMessage, at any depth; this test checks the result, and leaves the
// depth limit as it is.
func TestEmailLinkedFileFailsClosed(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	_, _, a, b := hierarchy(t, f)
	setOWD(t, f, "Account", "Read")
	account := mustCreate(t, f, a, "Account", map[string]any{"Name": "Linked file account"})
	task := mustCreate(t, f, a, "Task", map[string]any{"Subject": "Email: Files", "WhatId": account})
	fx := activityAccessFixture{writeFixture: f, owner: a, peer: b, parent: account}
	email, _ := insertEmail(t, fx, a, task, "Files")
	version := mustCreate(t, f, a, "ContentVersion", map[string]any{"Title": "Brief", "PathOnClient": "brief.txt", "VersionData": base64.StdEncoding.EncodeToString([]byte("file bytes"))})
	rows := queryAs(t, f, a, "SELECT ContentDocumentId FROM ContentVersion WHERE Id = '"+version+"'").Records
	if len(rows) != 1 {
		t.Fatalf("version %s: %v", version, rows)
	}
	doc, _ := rows[0]["ContentDocumentId"].(string)
	link := mustCreate(t, f, a, "ContentDocumentLink", map[string]any{"ContentDocumentId": doc, "LinkedEntityId": email, "ShareType": "V", "Visibility": "AllUsers"})
	viewAll := flowViewUser(f, "linked-file-view-all", "Linked_File_View_All", "PermissionsViewAllData").user

	fx.visible(t, b, "Task", task, true)
	fx.visible(t, b, "EmailMessage", email, true)
	for _, c := range []struct{ object, id string }{{"ContentDocument", doc}, {"ContentVersion", version}, {"ContentDocumentLink", link}} {
		fx.visible(t, a, c.object, c.id, true)
		fx.visible(t, viewAll, c.object, c.id, true)
		fx.visible(t, b, c.object, c.id, false)
	}
	// The same over REST by ID and the download, as B and as A.
	peer, owner := signedIn(f, b, "peer"), signedIn(f, a, "rep")
	for _, path := range []string{"sobjects/ContentVersion/" + version, "sobjects/ContentDocument/" + doc, "sobjects/ContentDocumentLink/" + link} {
		if code, body := peer.do("GET", path, "", false); code != 404 {
			t.Errorf("B GET %s: %d %v", path, code, body)
		}
		if code, body := owner.do("GET", path, "", false); code != 200 {
			t.Errorf("A GET %s: %d %v", path, code, body)
		}
	}
	if w := peer.rawGet("sobjects/ContentVersion/"+version+"/VersionData", peer.token); w.Code != 404 {
		t.Errorf("B download: %d", w.Code)
	}
	if w := owner.rawGet("sobjects/ContentVersion/"+version+"/VersionData", owner.token); w.Code != 200 || w.Body.String() != "file bytes" {
		t.Errorf("A download: %d %q", w.Code, w.Body.String())
	}
	if n := queryAs(t, f, b, "SELECT Id FROM ContentDocumentLink WHERE LinkedEntityId = '"+email+"'").TotalSize; n != 0 {
		t.Errorf("B reads %d links of the email, want 0", n)
	}
	if n := queryAs(t, f, a, "SELECT Id FROM ContentDocumentLink WHERE LinkedEntityId = '"+email+"'").TotalSize; n != 1 {
		t.Errorf("A reads %d links of the email, want 1", n)
	}
}

// TestLinkedEntityTargetsIncludeEmailMessage (D79-13): the file lookups
// describe EmailMessage as a target, so a file can be linked to a logged
// email; EmailMessageRelation is never one.
func TestLinkedEntityTargetsIncludeEmailMessage(t *testing.T) {
	f := newWriteFixture(t)
	for _, c := range [][2]string{{"ContentDocumentLink", "LinkedEntityId"}, {"ContentVersion", "FirstPublishLocationId"}, {"Attachment", "ParentId"}} {
		code, body := f.do("GET", "sobjects/"+c[0]+"/describe", "", false)
		d, _ := body.(map[string]any)
		if code != 200 {
			t.Fatalf("%s describe: %d %v", c[0], code, body)
		}
		var targets []string
		found := false
		for _, x := range d["fields"].([]any) {
			fd := x.(map[string]any)
			if fd["name"] != c[1] {
				continue
			}
			found = true
			refs, _ := fd["referenceTo"].([]any)
			for _, r := range refs {
				s, _ := r.(string)
				targets = append(targets, s)
			}
		}
		if !found || !slices.Contains(targets, "EmailMessage") || slices.Contains(targets, "EmailMessageRelation") || !slices.Contains(targets, "Account") {
			t.Errorf("%s.%s referenceTo %v (found %t)", c[0], c[1], targets, found)
		}
	}
}

// TestEmailAttachmentFollowsEmail (D79-13): an Attachment whose parent is a
// logged email follows the email, as every Attachment follows its parent
// (Plan 45): who reads the email reads it, and only who edits the email may
// change it. Unlike a ContentDocument linked to the email (G79-12), it is
// the email's own content, not a file shared through it.
func TestEmailAttachmentFollowsEmail(t *testing.T) {
	f := newWriteFixture(t)
	setTestBlobStore(t, f.s)
	_, _, a, b := hierarchy(t, f)
	setOWD(t, f, "Account", "Read")
	account := mustCreate(t, f, a, "Account", map[string]any{"Name": "Attachment account"})
	task := mustCreate(t, f, a, "Task", map[string]any{"Subject": "Email: Attached", "WhatId": account})
	fx := activityAccessFixture{writeFixture: f, owner: a, peer: b, parent: account}
	email, _ := insertEmail(t, fx, a, task, "Attached")
	att := mustCreate(t, f, a, "Attachment", map[string]any{"Name": "note.txt", "ParentId": email, "Body": base64.StdEncoding.EncodeToString([]byte("attached"))})
	fx.visible(t, a, "Attachment", att, true)
	fx.visible(t, b, "EmailMessage", email, true)
	fx.visible(t, b, "Attachment", att, true)
	wantCode(t, "B deletes the email's attachment", deleteAs(t, f, b, "Attachment", att), "INSUFFICIENT_ACCESS_OR_READONLY")
	fx.visible(t, a, "Attachment", att, true)
	setOWD(t, f, "Account", "None")
	fx.visible(t, b, "EmailMessage", email, false)
	fx.visible(t, b, "Attachment", att, false)
	fx.visible(t, a, "Attachment", att, true)
}
