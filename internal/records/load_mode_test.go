package records

import (
	"strings"
	"testing"
	"time"

	"salescompel/internal/recordid"
)

// Load-mode fixtures. Users are synthetic; IDs are fixed so failures read
// clearly.
var (
	inactiveUser = testUserID("005000000000LD1")
	minimumUser  = testUserID("005000000000LD2")
)

func testUserID(base string) string { return base + recordid.Checksum(base) }

// loader is b's principal with load mode on, as internal/load sets it.
func (b *binDB) loader() Principal {
	p := b.p
	p.Load = true
	return p
}

func (b *binDB) createAs(p Principal, object string, data map[string]any) (string, error) {
	b.t.Helper()
	var id string
	err := b.attempt(func(db database) error {
		var e error
		id, e = create(b.ctx, db, p, object, data)
		return e
	})
	return id, err
}

func (b *binDB) mustCreateAs(p Principal, object string, data map[string]any) string {
	b.t.Helper()
	id, err := b.createAs(p, object, data)
	if err != nil {
		b.t.Fatal(object, err)
	}
	return id
}

// profileUser adds a user with the seeded profile; an inactive one is
// deactivated after it is created, as Setup would.
func (b *binDB) profileUser(id, profile string, active bool) {
	b.t.Helper()
	b.do(func(db database) {
		name := strings.ToLower(id) + "@example.invalid"
		if _, err := db.Exec(b.ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", id, b.p.Tenant, name); err != nil {
			b.t.Fatal(err)
		}
		if _, err := db.Exec(b.ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3,$3,'User','ld',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$4`, id, b.p.Tenant, name, profile); err != nil {
			b.t.Fatal(err)
		}
		if !active {
			if _, err := db.Exec(b.ctx, "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", b.p.Tenant, id); err != nil {
				b.t.Fatal(err)
			}
		}
	})
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if api := apiError(t, err); api.Code != code {
		t.Fatalf("got %s %q, want %s", api.Code, api.Message, code)
	}
}

func auditBody(name string) map[string]any {
	return map[string]any{"Name": name, "CreatedDate": "2019-03-04T05:06:07.000Z", "CreatedById": inactiveUser,
		"LastModifiedById": inactiveUser, "LastModifiedDate": "2020-01-02T00:00:00.000Z"}
}

type storedAudit struct {
	created, modified time.Time
	createdBy         string
	modifiedBy        string
	stamp, now        time.Time
}

func readStoredAudit(b *binDB, db database, table, id string) (r storedAudit) {
	b.t.Helper()
	err := db.QueryRow(b.ctx, "SELECT created_date,created_by_id,last_modified_date,last_modified_by_id,system_modstamp,now() FROM "+table+" WHERE tenant_id=$1 AND id=$2", b.p.Tenant, id).
		Scan(&r.created, &r.createdBy, &r.modified, &r.modifiedBy, &r.stamp, &r.now)
	if err != nil {
		b.t.Fatal(err)
	}
	return r
}

func TestLoadModeAcceptsIdAndAuditFields(t *testing.T) {
	b := newBinDB(t)
	b.profileUser(inactiveUser, "Standard User", false)
	source := "001LOAD00000001"
	data := auditBody("Loaded")
	data["Id"] = source
	if err := b.attempt(func(db database) error {
		id, err := create(b.ctx, db, b.loader(), "Account", data)
		if err != nil {
			return err
		}
		want, _ := recordid.Normalize("001", source)
		if id != want {
			t.Fatalf("id %s, want %s", id, want)
		}
		r := readStoredAudit(b, db, "public.accounts", id)
		if !r.created.Equal(time.Date(2019, 3, 4, 5, 6, 7, 0, time.UTC)) || !r.modified.Equal(time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)) {
			t.Fatal("dates", r.created, r.modified)
		}
		if r.createdBy != inactiveUser || r.modifiedBy != inactiveUser {
			t.Fatal("users", r.createdBy, r.modifiedBy)
		}
		if !r.stamp.Equal(r.now) {
			t.Fatal("SystemModstamp is not the load time", r.stamp, r.now)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestNormalModeStillRefusesAuditFields(t *testing.T) {
	b := newBinDB(t)
	b.profileUser(inactiveUser, "Standard User", false)
	_, err := b.createAs(b.p, "Account", auditBody("Normal"))
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")
	if got := strings.Join(apiError(t, err).Fields, ","); got != "CreatedById,CreatedDate,LastModifiedById,LastModifiedDate" {
		t.Fatal(got)
	}
	_, err = b.createAs(b.p, "Account", map[string]any{"Name": "Normal", "Id": "001LOAD00000002"})
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")
	// Load mode still refuses SystemModstamp, and every audit field on update.
	_, err = b.createAs(b.loader(), "Account", map[string]any{"Name": "Stamp", "SystemModstamp": "2020-01-02T00:00:00.000Z"})
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")
	id := b.mustCreateAs(b.loader(), "Account", map[string]any{"Name": "Base"})
	err = b.attempt(func(db database) error {
		return update(b.ctx, db, b.loader(), "Account", id, map[string]any{"CreatedDate": "2019-03-04T05:06:07.000Z"})
	})
	wantCode(t, err, "INVALID_FIELD_FOR_INSERT_UPDATE")
}

func TestLoadModeInactiveOwner(t *testing.T) {
	b := newBinDB(t)
	b.profileUser(inactiveUser, "Standard User", false)
	data := map[string]any{"Name": "Owned", "OwnerId": inactiveUser}
	_, err := b.createAs(b.p, "Account", data)
	wantCode(t, err, "INVALID_CROSS_REFERENCE_KEY")
	id := b.mustCreateAs(b.loader(), "Account", data)
	if got := b.text("SELECT owner_id FROM public.accounts WHERE tenant_id=$1 AND id=$2", id); got != inactiveUser {
		t.Fatal(got)
	}
}

func TestLoadModeOwnerWithoutRead(t *testing.T) {
	b := newBinDB(t)
	b.profileUser(minimumUser, "Minimum Access", true)
	data := map[string]any{"Name": "Unreadable owner", "OwnerId": minimumUser}
	_, err := b.createAs(b.p, "Account", data)
	wantCode(t, err, "INVALID_CROSS_REFERENCE_KEY")
	b.mustCreateAs(b.loader(), "Account", data)
	// A user who doesn't exist is still refused.
	_, err = b.createAs(b.loader(), "Account", map[string]any{"Name": "Nobody", "OwnerId": testUserID("005000000000LD9")})
	wantCode(t, err, "INVALID_CROSS_REFERENCE_KEY")
}

func TestLoadModeIdWrongPrefix(t *testing.T) {
	b := newBinDB(t)
	_, err := b.createAs(b.loader(), "Account", map[string]any{"Name": "Wrong", "Id": "003LOAD00000003"})
	wantCode(t, err, "MALFORMED_ID")
	_, err = b.createAs(b.loader(), "Account", map[string]any{"Name": "Bad checksum", "Id": "001LOAD00000003XXX"})
	wantCode(t, err, "MALFORMED_ID")
}

func TestLoadModeSystemWrittenHistory(t *testing.T) {
	b := newBinDB(t)
	b.profileUser(inactiveUser, "Standard User", false)
	opp := b.create("Opportunity", map[string]any{"Name": "History", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	row := map[string]any{"OpportunityId": opp, "StageName": "Closed Won", "Amount": "500", "Probability": "100",
		"CloseDate": "2018-05-01", "ForecastCategory": "Closed", "CreatedById": inactiveUser, "CreatedDate": "2018-05-01T10:00:00.000Z"}
	_, err := b.createAs(b.p, "OpportunityHistory", row)
	wantCode(t, err, "CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY")
	id := b.mustCreateAs(b.loader(), "OpportunityHistory", row)
	got := b.text(`SELECT concat_ws('|',stage_name,amount,probability,close_date,forecast_category,created_by_id,to_char(created_date AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS'))
 FROM public.opportunity_history WHERE tenant_id=$1 AND id=$2`, id)
	if got != "Closed Won|500.00|100|2018-05-01|Closed|"+inactiveUser+"|2018-05-01T10:00:00" {
		t.Fatal(got)
	}
	if !strings.HasPrefix(id, "008") {
		t.Fatal(id)
	}
}

func TestLoadModeUpdateKeepsLastModified(t *testing.T) {
	b := newBinDB(t)
	b.profileUser(inactiveUser, "Standard User", false)
	parent := b.mustCreateAs(b.loader(), "Campaign", auditBody("Parent"))
	child := b.mustCreateAs(b.loader(), "Campaign", auditBody("Child"))
	var before storedAudit
	b.do(func(db database) { before = readStoredAudit(b, db, "public.campaigns", child) })
	if err := b.attempt(func(db database) error {
		return update(b.ctx, db, b.loader(), "Campaign", child, map[string]any{"ParentId": parent})
	}); err != nil {
		t.Fatal(err)
	}
	var after storedAudit
	b.do(func(db database) { after = readStoredAudit(b, db, "public.campaigns", child) })
	if !after.modified.Equal(before.modified) || after.modifiedBy != inactiveUser {
		t.Fatal("last modified changed", before.modified, after.modified, after.modifiedBy)
	}
	if !after.stamp.After(before.stamp) {
		t.Fatal("SystemModstamp did not move", before.stamp, after.stamp)
	}
	if got := b.text("SELECT parent_id FROM public.campaigns WHERE tenant_id=$1 AND id=$2", child); got != parent {
		t.Fatal(got)
	}
}
