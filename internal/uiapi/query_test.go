package uiapi

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// plainObject is a custom object without audit columns.
func plainObject() metadata.Object {
	return metadata.Object{Name: "Plain__c", Label: "Plain", PluralLabel: "Plains", Prefix: "a20", Fields: []metadata.Field{
		metadata.Complete(metadata.Field{Name: "Id", Column: "id", Options: metadata.Options{Kind: fieldtype.Id}}),
		metadata.Complete(metadata.Field{Name: "Name", Column: "name", Length: 80, Nillable: true, Options: metadata.Options{Kind: fieldtype.Text}}),
	}}
}

// typedObject is a custom object with record types and a SystemModstamp
// but no other audit column.
func typedObject() metadata.Object {
	rel := "RecordType"
	return metadata.Object{Name: "Typed__c", Label: "Typed", PluralLabel: "Typeds", Prefix: "a21", Fields: []metadata.Field{
		metadata.Complete(metadata.Field{Name: "Id", Column: "id", Options: metadata.Options{Kind: fieldtype.Id}}),
		metadata.Complete(metadata.Field{Name: "Name", Column: "name", Length: 80, Nillable: true, Options: metadata.Options{Kind: fieldtype.Text}}),
		metadata.Complete(metadata.Field{Name: "RecordTypeId", Column: "record_type_id", Nillable: true, ReferenceTo: []string{"RecordType"}, RelationshipName: &rel, Options: metadata.Options{Kind: fieldtype.Lookup}}),
		metadata.Complete(metadata.Field{Name: "SystemModstamp", Column: "system_modstamp", Options: metadata.Options{Kind: fieldtype.DateTime}}),
	}}
}

// boundNames binds q against the standard catalog and Plain__c as an admin
// and returns each column as its relationship names and key, sorted.
func boundNames(t *testing.T, q *soql.Query) []string {
	t.Helper()
	snap := metadata.Snapshot{Tenant: "t1", Objects: append(metadata.StandardObjects(), plainObject(), typedObject())}
	p := policy.Principal{Tenant: "t1", Role: "admin", Perms: policytest.Admin()}
	b, err := soql.Bind(q, snap, p, nil)
	if err != nil {
		t.Fatalf("Bind(%s): %v", soql.CanonicalQuery(q), err)
	}
	var out []string
	for _, c := range b.Columns {
		var parts []string
		for _, step := range c.Path {
			if step.Via.RelationshipName == nil {
				t.Fatalf("column %s: hop without a relationship name", c.Key)
			}
			parts = append(parts, *step.Via.RelationshipName)
		}
		out = append(out, strings.Join(append(parts, c.Key), "."))
	}
	slices.Sort(out)
	return out
}

// auditStamps are the record columns of Contact, Task and
// EmailMessageRelation in the standard catalog, written out so that the
// test does not repeat the code's list.
var auditStamps = []string{"SystemModstamp", "LastModifiedById", "LastModifiedDate"}

// audited adds auditStamps to names and sorts them.
func audited(names ...string) []string {
	out := append(append([]string(nil), names...), auditStamps...)
	slices.Sort(out)
	return out
}

// selected gives the select list of q in its dotted form.
func selected(q *soql.Query) []string {
	var out []string
	for _, item := range q.Select {
		out = append(out, strings.Join(item.(*soql.FieldRef).Path, "."))
	}
	return out
}

// describerWith is testDescriber with the given objects in place of (or
// beside) the standard ones.
func describerWith(objects ...records.Object) Describer {
	base := testDescriber(nil, nil)
	return func(name string) (records.Object, bool) {
		for _, o := range objects {
			if strings.EqualFold(o.Name, name) {
				return o, true
			}
		}
		return base(name)
	}
}

func mustDescribe(t *testing.T, object string) records.Object {
	t.Helper()
	d, ok := testDescriber(nil, nil)(object)
	if !ok {
		t.Fatalf("no describe of %s", object)
	}
	return d
}

func TestRecordQueryTree(t *testing.T) {
	t.Parallel()
	contactIDs := []string{"003000000000001AAA", "003000000000002AAA"}

	t.Run("contact paths", func(t *testing.T) {
		t.Parallel()
		paths := []Path{
			{Object: "Contact", Hops: []string{"Name"}},
			{Object: "Contact", Hops: []string{"Account", "Name"}},
			{Object: "Contact", Hops: []string{"Account", "Owner", "Email"}},
		}
		q := RecordQuery("Contact", contactIDs, paths, testDescriber(nil, nil), true)
		want := audited("Id", "Name", "Account.Name", "Account.Owner.Email", "Account.Id", "Account.Owner.Id")
		if got := boundNames(t, q); !slices.Equal(got, want) {
			t.Fatalf("columns %v, want %v", got, want)
		}
		if q.From != "Contact" || !q.ForView {
			t.Fatalf("from %q, forView %v", q.From, q.ForView)
		}
		in, ok := q.Where.(*soql.In)
		if !ok || in.Not || in.Sub != nil || len(in.Values) != len(contactIDs) {
			t.Fatalf("where %#v", q.Where)
		}
		for i, v := range in.Values {
			if v.Kind != soql.LitString || v.Text != contactIDs[i] {
				t.Fatalf("value %d: %#v", i, v)
			}
		}
		text := soql.CanonicalQuery(q)
		for _, id := range contactIDs {
			if !strings.Contains(text, "'"+id+"'") {
				t.Fatalf("%s lacks the literal %s", text, id)
			}
		}
	})

	t.Run("not for view", func(t *testing.T) {
		t.Parallel()
		q := RecordQuery("Contact", contactIDs, nil, testDescriber(nil, nil), false)
		if q.ForView || strings.Contains(soql.CanonicalQuery(q), "FOR VIEW") {
			t.Fatalf("query %s is for view", soql.CanonicalQuery(q))
		}
	})

	t.Run("name-traversable hop", func(t *testing.T) {
		t.Parallel()
		d := mustDescribe(t, "Task")
		// A 15-character id, so that no checksum suffix has to be computed.
		q := RecordQuery("Task", []string{d.Prefix + "000000000001"}, []Path{{Object: "Task", Hops: []string{"What", "Name"}}}, testDescriber(nil, nil), false)
		want := audited("Id", "What.Name", "What.Id", "What.Type")
		if got := boundNames(t, q); !slices.Equal(got, want) {
			t.Fatalf("columns %v, want %v", got, want)
		}
	})

	t.Run("object without audit columns", func(t *testing.T) {
		t.Parallel()
		d := plainObject()
		q := RecordQuery("Plain__c", []string{"a20000000000001AAA"}, []Path{{Object: "Plain__c", Hops: []string{"Name"}}}, describerWith(d), false)
		if got := boundNames(t, q); !slices.Equal(got, []string{"Id", "Name"}) {
			t.Fatalf("columns %v, want Id and Name", got)
		}
	})

	t.Run("a stamp missing from the describe", func(t *testing.T) {
		t.Parallel()
		d := mustDescribe(t, "Contact")
		if _, ok := fieldOf(d, "SystemModstamp"); !ok {
			t.Fatal("Contact has no SystemModstamp to remove")
		}
		d.Fields = slices.DeleteFunc(slices.Clone(d.Fields), func(f metadata.Field) bool { return f.Name == "SystemModstamp" })
		q := RecordQuery("Contact", contactIDs, []Path{{Object: "Contact", Hops: []string{"SystemModstamp"}}}, describerWith(d), false)
		got := boundNames(t, q)
		if slices.Contains(got, "SystemModstamp") {
			t.Fatalf("columns %v select SystemModstamp", got)
		}
		if want := []string{"Id", "LastModifiedById", "LastModifiedDate"}; !slices.Equal(got, want) {
			t.Fatalf("columns %v, want %v", got, want)
		}
	})

	t.Run("an id with a quote stays a literal", func(t *testing.T) {
		t.Parallel()
		q := RecordQuery("Contact", []string{"003000000000001AAA", `it's\`}, nil, testDescriber(nil, nil), false)
		in := q.Where.(*soql.In)
		if in.Values[1].Text != `it's\` || in.Values[1].Pattern != `it's\\` {
			t.Fatalf("literal %#v", in.Values[1])
		}
		if text := soql.CanonicalQuery(q); !strings.Contains(text, `IN ('003000000000001AAA', 'it\'s\\')`) {
			t.Fatalf("canonical text %s", text)
		}
	})

	t.Run("unchecked paths are never selected", func(t *testing.T) {
		t.Parallel()
		bad := []Path{
			{Object: "Contact", Hops: []string{"Na'me"}},
			{Object: "Contact", Hops: []string{"Account", "Na'me"}},
			{Object: "Contact", Hops: []string{"Na'me", "Name"}},
			{Object: "Contact", Hops: []string{"Nickname__c"}},
			{Object: "Contact", Hops: []string{"Acount", "Name"}},
			{Object: "Contact", Hops: []string{"Email", "Name"}},
			{Object: "Contact", Hops: []string{"AccountId", "Name"}},
			{Object: "Contact", Hops: nil},
			{Object: "Account", Hops: []string{"Industry"}},
		}
		q := RecordQuery("Contact", contactIDs, bad, testDescriber(nil, nil), false)
		if got, want := boundNames(t, q), audited("Id"); !slices.Equal(got, want) {
			t.Fatalf("columns %v, want %v", got, want)
		}
		text := soql.CanonicalQuery(q)
		if n := strings.Count(text, "'"); n != 2*len(contactIDs) {
			t.Fatalf("%s holds %d quotes, want only the id literals", text, n)
		}
		for _, name := range []string{"Na", "Nickname", "Acount", "Email", "Industry"} {
			if strings.Contains(text, name) {
				t.Fatalf("%s holds %q", text, name)
			}
		}
	})

	t.Run("duplicates selected once", func(t *testing.T) {
		t.Parallel()
		paths := []Path{
			{Object: "Contact", Hops: []string{"Id"}},
			{Object: "Contact", Hops: []string{"SystemModstamp"}},
			{Object: "Contact", Hops: []string{"id"}},
			{Object: "Contact", Hops: []string{"systemmodstamp"}},
			{Object: "Contact", Hops: []string{"Account", "Id"}},
			{Object: "Contact", Hops: []string{"Account", "Name"}},
		}
		q := RecordQuery("Contact", contactIDs, paths, testDescriber(nil, nil), false)
		names := selected(q)
		seen := map[string]bool{}
		for _, name := range names {
			key := strings.ToLower(name)
			if seen[key] {
				t.Fatalf("select %v holds %s twice", names, name)
			}
			seen[key] = true
		}
		if names[0] != "Id" || names[1] != "SystemModstamp" || names[2] != "Account.Id" || names[3] != "Account.Name" {
			t.Fatalf("select %v: first spelling and order not kept", names)
		}
		want := audited("Id", "Account.Id", "Account.Name")
		if got := boundNames(t, q); !slices.Equal(got, want) {
			t.Fatalf("columns %v, want %v", got, want)
		}
	})

	t.Run("a name-traversable hop after the first", func(t *testing.T) {
		t.Parallel()
		d := mustDescribe(t, "EmailMessageRelation")
		path := Path{Object: "EmailMessageRelation", Hops: []string{"EmailMessage", "RelatedTo", "Name"}}
		q := RecordQuery("EmailMessageRelation", []string{d.Prefix + "000000000001"}, []Path{path}, testDescriber(nil, nil), false)
		want := audited("Id", "EmailMessage.RelatedTo.Name", "EmailMessage.Id", "EmailMessage.RelatedTo.Id", "EmailMessage.RelatedTo.Type")
		if got := boundNames(t, q); !slices.Equal(got, want) {
			t.Fatalf("columns %v, want %v", got, want)
		}
	})

	t.Run("a hidden hop target is never selected", func(t *testing.T) {
		t.Parallel()
		hidden := testDescriber([]string{"Account"}, []string{"User.Email"})
		paths := []Path{
			{Object: "Contact", Hops: []string{"Account", "Name"}},
			{Object: "Contact", Hops: []string{"Owner", "Email"}},
			{Object: "Contact", Hops: []string{"owner", "name"}},
		}
		q := RecordQuery("Contact", contactIDs, paths, hidden, false)
		if got, want := selected(q), append([]string{"Id", "Owner.Name", "Owner.Id"}, auditStamps...); !slices.Equal(got[:3], want[:3]) || len(got) != len(want) {
			t.Fatalf("select %v, want %v", got, want)
		}
	})

	t.Run("an object the describe lacks gives no query", func(t *testing.T) {
		t.Parallel()
		if q := RecordQuery("Contact", contactIDs, []Path{{Object: "Contact", Hops: []string{"Name"}}}, testDescriber([]string{"Contact"}, nil), false); q != nil {
			t.Fatalf("query %s for a hidden object", soql.CanonicalQuery(q))
		}
	})

	t.Run("record type and one stamp", func(t *testing.T) {
		t.Parallel()
		q := RecordQuery("Typed__c", []string{"a21000000000001"}, []Path{{Object: "Typed__c", Hops: []string{"Name"}}}, describerWith(typedObject()), false)
		if got := boundNames(t, q); !slices.Equal(got, []string{"Id", "Name", "RecordTypeId", "SystemModstamp"}) {
			t.Fatalf("columns %v, want Id, Name, RecordTypeId and SystemModstamp", got)
		}
	})

	t.Run("a parent Id missing from its describe", func(t *testing.T) {
		t.Parallel()
		account := mustDescribe(t, "Account")
		account.Fields = slices.DeleteFunc(slices.Clone(account.Fields), func(f metadata.Field) bool { return f.Name == "Id" })
		q := RecordQuery("Contact", contactIDs, []Path{{Object: "Contact", Hops: []string{"Account", "Name"}}}, describerWith(account), false)
		if got := selected(q); slices.Contains(got, "Account.Id") || !slices.Contains(got, "Account.Name") {
			t.Fatalf("select %v: want Account.Name without Account.Id", got)
		}
	})
}
