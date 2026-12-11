package reconcile

import "testing"

func TestReverseOtherInput(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	tt.loadFixture(fixtureZip(t, "second-export"))
	r := tt.check(o, 0)
	if r.result("Account").Codes[CodeOtherInput] != 1 {
		t.Fatal(r)
	}
}

func TestReverseIgnoresUsersAndAliases(t *testing.T) {
	tt, o, _ := fixture(t, "clean")
	for _, obj := range tt.check(o, 0).Objects {
		if obj.Extras != 0 {
			t.Fatal(obj)
		}
	}
}
