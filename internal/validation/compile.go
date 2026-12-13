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

// Uncompiled rules have no bound reads. As a best effort, scan same-object
// identifiers and qualified names whose relationship can reach the target.
func textReferences(snap *metadata.Snapshot, r Rule, object, field string) bool {
	tokens := identifier.FindAllStringIndex(r.Formula, -1)
	for i, token := range tokens {
		if !strings.EqualFold(r.Formula[token[0]:token[1]], field) {
			continue
		}
		if strings.EqualFold(r.Object, object) {
			return true
		}
		if i == 0 {
			continue
		}
		prev := tokens[i-1]
		if strings.TrimSpace(r.Formula[prev[1]:token[0]]) != "." {
			continue
		}
		rel := r.Formula[prev[0]:prev[1]]
		for _, obj := range snap.Objects {
			for _, f := range obj.Fields {
				if f.RelationshipName == nil || !strings.EqualFold(*f.RelationshipName, rel) {
					continue
				}
				for _, target := range f.ReferenceTo {
					if strings.EqualFold(target, object) {
						return true
					}
				}
			}
		}
	}
	return false
}

func references(snap *metadata.Snapshot, r Rule, object, field string) bool {
	c, p := Check(snap, r)
	if len(p) > 0 {
		return textReferences(snap, r, object, field)
	}
	matches := func(owner, name string) bool {
		return strings.EqualFold(owner, object) && strings.EqualFold(name, field)
	}
	for _, read := range c.Reads {
		owner := r.Object
		for _, hop := range read.Path {
			if matches(owner, hop.Name) {
				return true
			}
			owner = hop.ReferenceTo[0]
		}
		if matches(owner, read.Field.Name) {
			return true
		}
	}
	for _, f := range c.Prior {
		if matches(r.Object, f.Name) {
			return true
		}
	}
	return false
}
func Referencing(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, object, field string) ([]string, error) {
	rules, err := List(ctx, tx, snap.Tenant, "")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range rules {
		if references(snap, r, object, field) {
			names = append(names, r.FullName())
		}
	}
	return names, nil
}
