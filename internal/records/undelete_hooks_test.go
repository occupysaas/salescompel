package records

import (
	"testing"

	"salescompel/internal/policy"
)

// D30-34: every object with a delete hook, and every object whose cascaded
// rows have delete effects, declares its undelete behavior.
func TestEveryDeleteHookHasUndelete(t *testing.T) {
	for name, h := range hooks {
		if h.BeforeDelete == nil && h.AfterDelete == nil && h.PrepareDelete == nil {
			continue
		}
		if undeletes[name] == nil {
			t.Errorf("%s has a delete hook and no undelete", name)
		}
	}
	for name := range cascadeDeletes {
		if undeletes[name] == nil {
			t.Errorf("%s has a CascadeDelete and no undelete", name)
		}
	}
}

// Describe reports undeletable only to a caller who may delete the object.
func TestDescribeUndeletable(t *testing.T) {
	b := newBinDB(t)
	if d, err := Describe(b.p, "Account"); err != nil || !d.Undeletable {
		t.Fatal("admin", d.Undeletable, err)
	}
	s := policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true}, Objects: map[string]policy.ObjectAccess{"Account": {Read: true, Create: true, Edit: true}}}
	p := b.p
	p.Perms = policy.Union(s)
	if d, err := Describe(p, "Account"); err != nil || d.Undeletable || d.Deletable {
		t.Fatal("no delete permission", d.Undeletable, err)
	}
}
