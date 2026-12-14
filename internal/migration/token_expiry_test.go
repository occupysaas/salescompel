package migration

import (
	"context"
	"strings"
	"testing"
)

// F48-07: token issue and the authorize page delete expired rows of every
// tenant, so each of those deletes must find its rows through an index. The
// upgrade from the schema before it keeps JWT ids and authorize requests.
func TestTokenExpiryIndexes(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	before := 0
	for i, c := range manifest() {
		if c.entry.Name == "token expiry indexes" {
			before = i
		}
	}
	if before == 0 {
		t.Fatal("migration not in the manifest")
	}
	if e := up(ctx, p, manifest()[:before]); e != nil {
		t.Fatal(e)
	}
	productExec(t, p,
		"INSERT INTO oauth_jwt_ids(client_id,jti,expires_at) VALUES('c','j1',now()-interval '1 day'),('c','j2',now()+interval '1 day')",
		"INSERT INTO oauth_requests(request_hash,client_id,redirect_uri,scope,cookie_hash,expires_at) VALUES('r1','c','u','s','h',now())")
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	var jwt, requests int
	if e := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM oauth_jwt_ids),(SELECT count(*) FROM oauth_requests)").Scan(&jwt, &requests); e != nil || jwt != 2 || requests != 1 {
		t.Fatalf("rows after the upgrade: %d JWT ids, %d requests, %v", jwt, requests, e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	// The tables are tiny here; without this the planner reads them whole.
	if _, e = tx.Exec(ctx, "SET LOCAL enable_seqscan=off"); e != nil {
		t.Fatal(e)
	}
	for index, statement := range map[string]string{
		"oauth_access_expires":   "DELETE FROM oauth_access_tokens WHERE expires_at<=now()",
		"oauth_jwt_ids_expires":  "DELETE FROM oauth_jwt_ids WHERE expires_at<now()",
		"oauth_requests_expires": "DELETE FROM oauth_requests WHERE expires_at<=now()",
	} {
		var plan string
		if e = tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+statement).Scan(&plan); e != nil {
			t.Fatal(e)
		}
		if !strings.Contains(plan, `"`+index+`"`) {
			t.Errorf("%s does not use %s: %s", statement, index, plan)
		}
	}
}
