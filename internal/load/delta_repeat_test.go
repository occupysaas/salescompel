package load

import "testing"

const contactRepeatHeader = "Id,LastName,Birthdate,AccountId\n"

func TestDeltaRepeatDateAndShortReference(t *testing.T) {
	tt := newTestTenant(t)
	acct := "Id,Name\n001000000000Dc1,Acme\n"
	// The base names the account by its 15-character ID, the repeat by 18.
	base := tt.loadedBase(map[string]string{"Account": acct,
		"Contact": contactRepeatHeader + "003000000000Dc1,Lee,2021-01-05,001000000000Dc1\n"})
	repeat := deltaInput(t, base, map[string]string{"Account": acct,
		"Contact": contactRepeatHeader + sfID("003000000000Dc1") + ",Lee,2021-01-05,001000000000Dc1AAA\n"}, nil, nil)
	l := tt.runDelta(repeat, Options{}, 0)
	if c := tt.stepCounts(l, "Contact"); c.Unchanged != 1 || c.Updated != 0 {
		t.Fatalf("date and 15/18-character reference repeat must be unchanged: %+v", c)
	}
}

func TestDeltaEmptyCheckboxSettles(t *testing.T) {
	tt := newTestTenant(t)
	row := "Id,Name,IsActive\n01s000000000Dc1,Book,"
	base := tt.loadedBase(map[string]string{"Pricebook2": row + "true\n"})
	first := deltaInput(t, base, map[string]string{"Pricebook2": row + "\n"}, nil, nil)
	if c := tt.stepCounts(tt.runDelta(first, Options{}, 0), "Pricebook2"); c.Updated != 1 {
		t.Fatalf("clearing the checkbox must update: %+v", c)
	}
	second := deltaInput(t, first, map[string]string{"Pricebook2": row + "\n"}, nil, nil)
	if c := tt.stepCounts(tt.runDelta(second, Options{}, 0), "Pricebook2"); c.Unchanged != 1 || c.Updated != 0 {
		t.Fatalf("an empty checkbox cell must settle to unchanged: %+v", c)
	}
}

func TestDeltaBadDeferredIDKeepsRunning(t *testing.T) {
	tt := newTestTenant(t)
	row := "Id,Name,ParentId\n001000000000Dc1,Child,"
	base := tt.loadedBase(map[string]string{"Account": row + "\n"})
	in := deltaInput(t, base, map[string]string{"Account": row + "not-an-id\n"}, nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if k, _, _ := tt.outcome(l, "Account", 1); k != "updated" {
		t.Fatalf("a bad deferred ID must count as a change, got %s", k)
	}
}

func TestDeltaRepeatBooleanUnchanged(t *testing.T) {
	tt := newTestTenant(t)
	row := "Id,Name,IsActive\n01s000000000Dc1,Book,"
	base := tt.loadedBase(map[string]string{"Pricebook2": row + "1\n"})
	repeat := deltaInput(t, base, map[string]string{"Pricebook2": row + "TRUE\n"}, nil, nil)
	if c := tt.stepCounts(tt.runDelta(repeat, Options{}, 0), "Pricebook2"); c.Unchanged != 1 || c.Updated != 0 {
		t.Fatalf("boolean repeat must be unchanged: %+v", c)
	}
}
