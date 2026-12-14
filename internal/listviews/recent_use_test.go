package listviews

import (
	"context"
	"strings"
	"testing"

	"salescompel/internal/records"
)

// Only a user id fits recent_list_views.user_id (review of #82): a principal
// with a longer name, such as a provisioned token's, records nothing and
// never reaches the database (nil here).
func TestRecordUseSkipsLongUserNames(t *testing.T) {
	for _, user := range []string{"", strings.Repeat("u", 19)} {
		if err := RecordUse(context.Background(), nil, records.Principal{Tenant: "t", User: user}, View{Object: "Account"}); err != nil {
			t.Fatalf("%q: %v", user, err)
		}
	}
}
