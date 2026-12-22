package dryrun

import (
	"strings"
	"testing"

	"salescompel/internal/bundle"
)

func deltaInput() *bundle.Input {
	in := csvInput(map[string]string{
		"Account": "Id,Name,Tier__c\n001000000000001,A,1\n001000000000009,New,2\n",
		"Note__c": "Id\na00000000000001\n",
	})
	in.Kind = bundle.KindBundle
	in.Deleted = map[string]*bundle.ObjectFile{
		"Account": {Name: "Account", Parts: []bundle.Entry{csvEntry("deleted/Account.csv", "Id,DeletedDate\n001000000000002,2026-12-19T08:00:00.000Z\n001000000000007,2026-12-19T08:30:00.000Z\n")}},
		"Lead":    {Name: "Lead", Parts: []bundle.Entry{csvEntry("deleted/Lead.csv", "Id,DeletedDate\n00Q000000000001,2026-12-19T08:00:00.000Z\n")}},
	}
	in.Manifest = &bundle.Manifest{CreatedAt: "2026-12-19T10:00:30Z", CoveredUntil: "2026-12-19T10:00:00Z", Source: bundle.ManifestSource{OrgID: "00D000000000001AAA"},
		Delta: &bundle.ManifestDelta{Since: "2026-12-18T09:00:00Z", Base: &bundle.ManifestBase{CreatedAt: "2026-12-18T09:00:10Z", ManifestSHA256: "base-sum"},
			FullObjects: []string{"Note__c"},
			DeletionGaps: []bundle.DeletionGap{{Object: "Contact", Reason: "purged", AvailableFrom: "2026-12-19T00:00:00Z"}, {Object: "Case", Reason: "INVALID_REPLICATION_DATE"},
				{Object: "Zeta__c", Reason: "not-replicateable"}, {Object: "Alpha__c", Reason: "not-replicateable"}}}}
	return in
}

func baseInput() *bundle.Input {
	base := csvInput(map[string]string{"Account": "Id,Name,Old__c\n001000000000001,A,x\n001000000000002,B,y\n001000000000003,C,z\n"})
	base.Kind, base.ManifestSHA256 = bundle.KindBundle, "base-sum"
	base.Manifest = &bundle.Manifest{CreatedAt: "2026-12-18T09:00:10Z", CoveredUntil: "2026-12-18T09:00:00Z", Source: bundle.ManifestSource{OrgID: "00D000000000001AAA"}}
	return base
}

func one(t *testing.T, items []Item, code, name string) Item {
	t.Helper()
	var found []Item
	for _, it := range withCode(items, code) {
		if it.Name == name {
			found = append(found, it)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s %s: %d items in %+v", code, name, len(found), items)
	}
	return found[0]
}

func TestClassifyDelta(t *testing.T) {
	if got := ClassifyDelta(csvInput(map[string]string{"Account": "Id\n1\n"}), nil); got != nil {
		t.Fatal(got)
	}
	items := ClassifyDelta(deltaInput(), nil)
	if it := one(t, items, "delta-bundle", ""); it.Severity != Info || !strings.HasSuffix(it.Message, "It covers 2026-12-18T09:00:00Z to 2026-12-19T10:00:00Z. It continues the bundle created 2026-12-18T09:00:10Z.") {
		t.Fatal(it)
	}
	if it := one(t, items, "delta-deletions-incomplete", "Contact"); it.Severity != Warning || it.Classification != Inaccessible || !strings.HasSuffix(it.Message, "Deletions before 2026-12-19T00:00:00Z are not listed.") {
		t.Fatal(it)
	}
	if it := one(t, items, "delta-deletions-incomplete", "Case"); !strings.HasSuffix(it.Message, "The source answered INVALID_REPLICATION_DATE.") {
		t.Fatal(it)
	}
	if it := one(t, items, "delta-deletions-unlisted", ""); it.Severity != Info || *it.Rows != 2 || !strings.HasSuffix(it.Message, ": Alpha__c, Zeta__c.") {
		t.Fatal(it)
	}
	if it := one(t, items, "delta-object-full", "Note__c"); it.Severity != Info {
		t.Fatal(it)
	}
	one(t, items, "delta-base-not-given", "")
	if it := one(t, items, "delta-object", "Account"); *it.Rows != 2 || !strings.HasSuffix(it.Message, " 2 changed or new records, 2 deleted.") {
		t.Fatal(it)
	}
	if it := one(t, items, "delta-object", "Lead"); *it.Rows != 0 || !strings.HasSuffix(it.Message, " 0 changed or new records, 1 deleted.") {
		t.Fatal(it)
	}
	for _, it := range items {
		if it.Severity == Blocker || Codes[it.Code] == "" || !strings.HasPrefix(it.Message, Codes[it.Code]) {
			t.Errorf("%+v", it)
		}
	}
}

func TestClassifyDeltaAgainstBase(t *testing.T) {
	items := ClassifyDelta(deltaInput(), baseInput())
	if len(withCode(items, "delta-base-not-given"))+len(withCode(items, "delta-base-mismatch"))+len(withCode(items, "delta-base-gap")) != 0 {
		t.Fatal(items)
	}
	it := one(t, items, "delta-object", "Account")
	if !strings.HasSuffix(it.Message, " 1 changed and 1 new records, 2 deleted. The base holds 3 records. 1 of the deleted records are not in the base.") {
		t.Fatal(it.Message)
	}
	if it := one(t, items, "delta-columns-changed", "Account"); it.Severity != Warning || !strings.HasSuffix(it.Message, " Added: Tier__c. Removed: Old__c.") {
		t.Fatal(it)
	}
	// An object the base never held: everything in it is new.
	if it := one(t, items, "delta-object", "Note__c"); !strings.Contains(it.Message, " 0 changed and 1 new records, 0 deleted. The base holds 0 records.") {
		t.Fatal(it.Message)
	}

	other := baseInput()
	other.ManifestSHA256 = "another"
	other.Manifest.CreatedAt = "2026-12-01T00:00:00Z"
	items = ClassifyDelta(deltaInput(), other)
	if it := one(t, items, "delta-base-mismatch", ""); it.Severity != Blocker || it.Classification != Invalid || !strings.Contains(it.Message, "created 2026-12-18T09:00:10Z; the one given was created 2026-12-01T00:00:00Z") {
		t.Fatal(it)
	}
	if it := one(t, items, "delta-object", "Account"); !strings.HasSuffix(it.Message, " 2 changed or new records, 2 deleted.") {
		t.Fatal(it)
	}

	// A delta taken with a time names no base: the org and the window decide.
	timed := deltaInput()
	timed.Manifest.Delta.Base = nil
	early := baseInput()
	early.Manifest.CoveredUntil = "2026-12-17T00:00:00Z"
	items = ClassifyDelta(timed, early)
	if it := one(t, items, "delta-base-gap", ""); it.Severity != Warning || !strings.HasSuffix(it.Message, "The base covers the source up to 2026-12-17T00:00:00Z; the delta begins at 2026-12-18T09:00:00Z.") {
		t.Fatal(it)
	}
	early.Manifest.Source.OrgID = "00D000000000002AAA"
	if it := one(t, ClassifyDelta(timed, early), "delta-base-mismatch", ""); !strings.HasSuffix(it.Message, "The two bundles come from different orgs.") {
		t.Fatal(it)
	}
	broken := baseInput()
	broken.Problems = []bundle.Problem{{Code: "hash-mismatch"}}
	if it := one(t, ClassifyDelta(deltaInput(), broken), "delta-base-mismatch", ""); !strings.HasSuffix(it.Message, "It is not a valid bundle.") {
		t.Fatal(it)
	}
}

func TestClassifyDeltaChainAndBadDeletions(t *testing.T) {
	// The base of the second delta in a chain is a delta: no counting.
	base := baseInput()
	base.Manifest.Delta = &bundle.ManifestDelta{Since: "2026-12-17T00:00:00Z"}
	items := ClassifyDelta(deltaInput(), base)
	one(t, items, "delta-base-is-delta", "")
	if it := one(t, items, "delta-object", "Account"); !strings.HasSuffix(it.Message, " 2 changed or new records, 2 deleted.") || len(withCode(items, "delta-columns-changed")) != 0 {
		t.Fatal(it, items)
	}
	in := deltaInput()
	in.Deleted["Lead"].Parts = []bundle.Entry{csvEntry("deleted/Lead.csv", "Name\nx\n")}
	in.Deleted["Account"].Parts = []bundle.Entry{csvEntry("deleted/Account.csv", "Id,DeletedDate\n001,2026,extra\n")}
	bad := withCode(ClassifyDelta(in, nil), "csv-malformed")
	if len(bad) != 2 || bad[0].Severity != Blocker || bad[0].Classification != Invalid {
		t.Fatalf("%+v", bad)
	}
}

// A warning in the base, such as a folder the format does not know, does not
// make it invalid; a blocker does.
func TestClassifyDeltaBaseWarningsOnly(t *testing.T) {
	base := baseInput()
	base.Problems = []bundle.Problem{{Code: "folder-unknown", Path: ".DS_Store"}}
	items := ClassifyDelta(deltaInput(), base)
	if len(withCode(items, "delta-base-mismatch")) != 0 {
		t.Fatal(items)
	}
	one(t, items, "delta-columns-changed", "Account")
}

// A gap between a delta and a base that is itself a delta is reported too.
func TestClassifyDeltaGapAgainstDeltaBase(t *testing.T) {
	timed := deltaInput()
	timed.Manifest.Delta.Base = nil
	base := baseInput()
	base.Manifest.CoveredUntil = "2026-12-17T00:00:00Z"
	base.Manifest.Delta = &bundle.ManifestDelta{Since: "2026-12-16T00:00:00Z"}
	items := ClassifyDelta(timed, base)
	one(t, items, "delta-base-is-delta", "")
	if it := one(t, items, "delta-base-gap", ""); it.Severity != Warning {
		t.Fatal(it)
	}
}

// Objects read from earlier than the delta's start are named.
func TestClassifyDeltaObjectSince(t *testing.T) {
	in := deltaInput()
	in.Manifest.Delta.ObjectSince = map[string]string{"Note__c": "", "Account": "2026-12-10T00:00:00Z"}
	it := one(t, ClassifyDelta(in, nil), "delta-bundle", "")
	if !strings.HasSuffix(it.Message, " read from earlier: Account from 2026-12-10T00:00:00Z, Note__c whole.") {
		t.Fatal(it.Message)
	}
}
