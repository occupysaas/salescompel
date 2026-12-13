package validation

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

func Check(snap *metadata.Snapshot, r Rule) (*formula.Checked, []formula.Problem) {
	return formula.Compile(snap, r.Object, r.Formula, formula.Options{Type: formula.TBool, Blanks: formula.BlankAsBlank, Context: formula.ContextValidation})
}

var identifier = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

func references(snap *metadata.Snapshot, r Rule, field string) bool {
	c, p := Check(snap, r)
	if len(p) > 0 {
		for _, token := range identifier.FindAllString(r.Formula, -1) {
			if strings.EqualFold(token, field) {
				return true
			}
		}
		return false
	}
	for _, read := range c.Reads {
		if strings.EqualFold(read.Field.Name, field) {
			return true
		}
		for _, f := range read.Path {
			if strings.EqualFold(f.Name, field) {
				return true
			}
		}
	}
	for _, f := range c.Prior {
		if strings.EqualFold(f.Name, field) {
			return true
		}
	}
	return false
}
func Referencing(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, object, field string) ([]string, error) {
	rules, err := List(ctx, tx, snap.Tenant, object)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range rules {
		if references(snap, r, field) {
			names = append(names, r.FullName())
		}
	}
	return names, nil
}
