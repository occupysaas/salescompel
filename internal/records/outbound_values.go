package records

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"salescompel/internal/soql"
)

var recordIDPattern = regexp.MustCompile(`^[a-zA-Z0-9]{18}$`)

// OutboundValues reads what an outbound message sends of the records ids of
// object: those of fields that this transaction's user may read, by record id
// and then by field name. The user is the message's "User to send as". A record
// that is gone or that the user can't see is missing, and so is every record of
// an object the user can't read (D98-02).
//
// current is false, with nothing read, when the catalog isn't the one of
// revision anymore. The caller chose the user and the fields by that one.
func (t *Tx) OutboundValues(ctx context.Context, revision int64, object string, fields, ids []string) (values map[string]map[string]any, current bool, err error) {
	if t.catalog.Revision != revision {
		return nil, false, nil
	}
	values = map[string]map[string]any{}
	if !Readable(t.principal, object) {
		return values, true, nil
	}
	d, err := Describe(t.principal, object)
	if err != nil {
		return nil, false, err
	}
	names := []string{"Id"}
	for _, f := range d.Fields {
		if f.Name != "Id" && slices.ContainsFunc(fields, func(name string) bool { return strings.EqualFold(name, f.Name) }) {
			names = append(names, f.Name)
		}
	}
	var quoted []string
	for _, id := range ids {
		if !recordIDPattern.MatchString(id) {
			continue // Nothing here can have such an id, so it counts as gone.
		}
		if q := "'" + id + "'"; !slices.Contains(quoted, q) {
			quoted = append(quoted, q)
		}
	}
	if len(quoted) == 0 {
		return values, true, nil
	}
	res, err := t.Query(ctx, "SELECT "+strings.Join(names, ",")+" FROM "+d.Name+" WHERE Id IN ("+strings.Join(quoted, ",")+")", soql.Options{BatchSize: len(quoted)})
	if err != nil {
		return nil, false, err
	}
	for _, r := range res.Records {
		if id, ok := r["Id"].(string); ok {
			values[id] = r
		}
	}
	return values, true, nil
}
