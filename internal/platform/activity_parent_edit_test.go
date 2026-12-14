package platform

import "testing"

const noEdit = "permissions_create=false,permissions_edit=false,permissions_delete=false"

// Changing or deleting a record that follows its parent needs object Edit on
// the parent, not only a sharing clause that admits it: an ownerless parent
// (a product) and a Public Read/Write one admit every reader there.
func TestParentEditNeedsObjectEdit(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "parent-owner", "Standard User")
	peer := sharingUser(t, f, "parent-peer", "Standard User")
	setOWD(t, f, "Account", "Edit")
	parents := map[string]string{
		"Product2": mustCreate(t, f, f.user, "Product2", map[string]any{"Name": "Widget"}),
		"Account":  mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Public account"}),
	}
	setProfileObject(t, f, "Account", noEdit) // Product2 is seeded without Edit
	children := map[string]struct {
		lookup  string
		fields  map[string]any
		change  map[string]any
		ownerOK bool // the owner keeps access without the parent
	}{
		"Task":       {"WhatId", map[string]any{"Subject": "Call"}, map[string]any{"Subject": "Called"}, true},
		"Event":      {"WhatId", map[string]any{"Subject": "Visit", "StartDateTime": "2026-12-11T09:00:00Z", "EndDateTime": "2026-12-11T10:00:00Z"}, map[string]any{"Subject": "Visited"}, true},
		"Note":       {"ParentId", map[string]any{"Title": "Plan"}, map[string]any{"Title": "Planned"}, false},
		"Attachment": {"ParentId", map[string]any{"Name": "a.txt", "Body": "YQ=="}, map[string]any{"Name": "b.txt"}, false},
	}
	for parent, parentID := range parents {
		for object, c := range children {
			t.Run(object+" on "+parent, func(t *testing.T) {
				data := map[string]any{c.lookup: parentID}
				for k, v := range c.fields {
					data[k] = v
				}
				id := mustCreate(t, f, owner, object, data)
				if n := queryAs(t, f, peer, "SELECT Id FROM "+object+" WHERE Id = '"+id+"'").TotalSize; n != 1 {
					t.Fatalf("the peer reads %d rows, want 1", n)
				}
				wantCode(t, "peer update", updateAs(t, f, peer, object, id, c.change), "INSUFFICIENT_ACCESS_OR_READONLY")
				wantCode(t, "peer delete", deleteAs(t, f, peer, object, id), "INSUFFICIENT_ACCESS_OR_READONLY")
				user := f.user // Modify All Data
				if c.ownerOK {
					user = owner
				}
				if err := updateAs(t, f, user, object, id, c.change); err != nil {
					t.Fatalf("allowed update: %v", err)
				}
				if err := deleteAs(t, f, user, object, id); err != nil {
					t.Fatalf("allowed delete: %v", err)
				}
			})
		}
	}
}
