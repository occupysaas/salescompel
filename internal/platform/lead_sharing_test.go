package platform

import (
	"context"
	"testing"
)

func leadOwnedBy(t *testing.T, f writeFixture, owner string) string {
	t.Helper()
	data := leadData()
	data["OwnerId"] = owner
	return mustCreate(t, f, f.user, "Lead", data)
}

func leadVisible(t *testing.T, f writeFixture, user, id string, want bool) {
	t.Helper()
	if got := queryAs(t, f, user, "SELECT Id FROM Lead WHERE Id = '"+id+"'").TotalSize == 1; got != want {
		t.Errorf("visible=%v want %v", got, want)
	}
}

// Every org-wide default at Read, Edit, Transfer and Delete for a user who
// neither owns the lead nor stands above its owner.
func TestLeadDefaultAccess(t *testing.T) {
	f := newWriteFixture(t)
	owner, peer := sharingUser(t, f, "lead-owner", "Standard User"), sharingUser(t, f, "lead-peer", "Standard User")
	const denied = "INSUFFICIENT_ACCESS_OR_READONLY"
	// A new tenant starts at Public Read/Write/Transfer.
	id := leadOwnedBy(t, f, owner)
	leadVisible(t, f, peer, id, true)
	for _, c := range []struct {
		access               string
		read, edit, transfer bool
	}{
		{"None", false, false, false},
		{"Read", true, false, false},
		{"Edit", true, true, false},
		{"ReadEditTransfer", true, true, true},
	} {
		t.Run(c.access, func(t *testing.T) {
			setOWD(t, f, "Lead", c.access)
			id := leadOwnedBy(t, f, owner)
			leadVisible(t, f, owner, id, true)
			leadVisible(t, f, peer, id, c.read)
			hidden := denied
			if !c.read {
				hidden = "NOT_FOUND"
			}
			check := func(what string, e error, allowed bool) {
				t.Helper()
				if allowed {
					if e != nil {
						t.Errorf("%s: %v", what, e)
					}
					return
				}
				wantCode(t, what, e, hidden)
			}
			check("edit", updateAs(t, f, peer, "Lead", id, map[string]any{"Title": "CEO"}), c.edit)
			wantCode(t, "delete", deleteAs(t, f, peer, "Lead", id), hidden)
			check("transfer", updateAs(t, f, peer, "Lead", id, map[string]any{"OwnerId": peer}), c.transfer)
			want := owner
			if c.transfer {
				want = peer
			}
			if got := ownerOf(t, f, "Lead", id); got != want {
				t.Errorf("owner %s, want %s", got, want)
			}
			// The owner can always delete.
			if e := deleteAs(t, f, want, "Lead", id); e != nil {
				t.Error("owner delete:", e)
			}
		})
	}
}

// Public Read/Write/Transfer still needs the object permission.
func TestLeadTransferNeedsObjectEdit(t *testing.T) {
	f := newWriteFixture(t)
	owner, reader := sharingUser(t, f, "lead-owner", "Standard User"), sharingUser(t, f, "lead-reader", "Read Only")
	id := leadOwnedBy(t, f, owner)
	leadVisible(t, f, reader, id, true)
	wantCode(t, "read only transfer", updateAs(t, f, reader, "Lead", id, map[string]any{"OwnerId": reader}), "INSUFFICIENT_ACCESS_OR_READONLY")
	if got := ownerOf(t, f, "Lead", id); got != owner {
		t.Fatal(got)
	}
}

func TestLeadPrivateHierarchySharesAndRules(t *testing.T) {
	f := newWriteFixture(t)
	_, mid, rep, peer := hierarchy(t, f)
	setOWD(t, f, "Lead", "None")
	id := leadOwnedBy(t, f, rep)
	leadVisible(t, f, mid, id, true)
	leadVisible(t, f, peer, id, false)

	share := mustCreate(t, f, rep, "LeadShare", map[string]any{"LeadId": id, "UserOrGroupId": peer, "LeadAccessLevel": "Read"})
	leadVisible(t, f, peer, id, true)
	wantCode(t, "edit with a Read share", updateAs(t, f, peer, "Lead", id, map[string]any{"Title": "CEO"}), "INSUFFICIENT_ACCESS_OR_READONLY")
	if e := updateAs(t, f, rep, "LeadShare", share, map[string]any{"LeadAccessLevel": "Edit"}); e != nil {
		t.Fatal(e)
	}
	if e := updateAs(t, f, peer, "Lead", id, map[string]any{"Title": "CEO"}); e != nil {
		t.Fatal(e)
	}
	// An Edit share neither transfers nor deletes.
	wantCode(t, "transfer with an Edit share", updateAs(t, f, peer, "Lead", id, map[string]any{"OwnerId": peer}), "INSUFFICIENT_ACCESS_OR_READONLY")
	wantCode(t, "delete with an Edit share", deleteAs(t, f, peer, "Lead", id), "INSUFFICIENT_ACCESS_OR_READONLY")
	if e := deleteAs(t, f, rep, "LeadShare", share); e != nil {
		t.Fatal(e)
	}
	leadVisible(t, f, peer, id, false)

	source := f.created("Group", `{"Name":"Lead source","DeveloperName":"Lead_Source"}`)
	target := f.created("Group", `{"Name":"Lead target","DeveloperName":"Lead_Target"}`)
	f.created("GroupMember", `{"GroupId":"`+source+`","UserOrGroupId":"`+rep+`"}`)
	f.created("GroupMember", `{"GroupId":"`+target+`","UserOrGroupId":"`+peer+`"}`)
	if _, e := f.s.AddSharingRule(context.Background(), f.tenant, SharingRule{Object: "Lead", Name: "Leads", Source: source, Target: target, Access: "Read"}); e != nil {
		t.Fatal(e)
	}
	leadVisible(t, f, peer, id, true)
	wantCode(t, "edit with a Read rule", updateAs(t, f, peer, "Lead", id, map[string]any{"Title": "CFO"}), "INSUFFICIENT_ACCESS_OR_READONLY")
}

// LeadShare exists only while the default leaves something to share.
func TestLeadShareAvailability(t *testing.T) {
	f := newWriteFixture(t)
	for access, want := range map[string]int{"None": 200, "Read": 200, "Edit": 404, "ReadEditTransfer": 404} {
		setOWD(t, f, "Lead", access)
		if code, body := f.do("GET", "sobjects/LeadShare/describe", "", false); code != want {
			t.Errorf("%s: %d %.120v", access, code, body)
		}
	}
}

// The owner's share is computed from the lead: it can be read, not written.
func TestLeadShareOwnerRow(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Lead", "None")
	lead := mustCreate(t, f, f.user, "Lead", leadData())
	f.h = runtimeHandler(t)
	code, body := f.query("SELECT Id, UserOrGroupId, LeadAccessLevel, RowCause FROM LeadShare WHERE LeadId = '" + lead + "'")
	if code != 200 || body.(map[string]any)["totalSize"] != float64(1) {
		t.Fatal(code, body)
	}
	row := body.(map[string]any)["records"].([]any)[0].(map[string]any)
	if row["UserOrGroupId"] != f.user || row["LeadAccessLevel"] != "All" || row["RowCause"] != "Owner" {
		t.Fatal(row)
	}
	path := "sobjects/LeadShare/" + row["Id"].(string)
	code, body = f.do("PATCH", path, `{"LeadAccessLevel":"Read"}`, false)
	wantFailure(t, "update the owner's share", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	code, body = f.do("DELETE", path, "", false)
	wantFailure(t, "delete the owner's share", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
}

// Another object never gets the transfer rule, even if its stored default says
// so: the value grants nothing there.
func TestTransferDefaultIsLeadOnly(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	peer := sharingUser(t, f, "transfer-peer", "Standard User")
	for _, object := range []string{"Account", "Contact", "Opportunity"} {
		if e := f.s.SetDefaultAccess(ctx, f.tenant, object, "ReadEditTransfer"); e == nil {
			t.Errorf("%s accepted ReadEditTransfer", object)
		}
	}
	if e := f.s.SetDefaultAccess(ctx, f.tenant, "Lead", "ReadEditTransfer"); e != nil {
		t.Error("Lead:", e)
	}
	if _, e := f.s.pool.Exec(ctx, "INSERT INTO sc_sharing.object_settings(tenant_id,object_id,internal_access) SELECT tenant_id,id,'ReadEditTransfer' FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account' ON CONFLICT(tenant_id,object_id) DO UPDATE SET internal_access=excluded.internal_access", f.tenant); e != nil {
		t.Fatal(e)
	}
	if r := queryAs(t, f, peer, "SELECT Id FROM Account"); r.TotalSize != 0 {
		t.Fatal("an unsupported default opened Account:", r.TotalSize)
	}
	wantCode(t, "transfer", updateAs(t, f, peer, "Account", f.account, map[string]any{"OwnerId": peer}), "NOT_FOUND")
}
