package main

import "testing"

func TestPersonAccountsCommandUsage(t *testing.T) {
	for _, args := range [][]string{{"person-accounts"}, {"person-accounts", "disable"}, {"person-accounts", "enable"}, {"person-accounts", "enable", "--bad"}, {"person-accounts", "enable", "--tenant", "t", "extra"}} {
		if err := personAccountsCommand(t.Context(), nil, args); err == nil || err.Error() != "usage: salescompel person-accounts enable --tenant TENANT" {
			t.Errorf("%v: %v", args, err)
		}
	}
}
