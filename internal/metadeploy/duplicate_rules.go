package metadeploy

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/duplicates"
	"salescompel/internal/mdapi"
)

// Duplicate rules and matching rules (Plan 77) stay in the component store,
// where retrieve reads them, and run from there: internal/duplicates loads
// them when a record is saved. A deploy checks them first.

func init() {
	RegisterApplier("DuplicateRule", validator(duplicateRule))
	RegisterApplier("MatchingRule", validator(matchingRules))
	RegisterApplier("MatchingRules", validator(matchingRules))
}

// storeLive stores the component without the "not applied" message.
func storeLive(s *Snapshot, c mdapi.Component, ms []mdapi.DeployMessage) ([]mdapi.DeployMessage, *Step) {
	raw := s.Files[c.FileName]
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		return storeBytes(ctx, tx, s.Tenant, s.User, c, raw)
	}}
}

func duplicateRule(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	r, err := duplicates.ParseDuplicateRule(c.FullName, c.Node)
	if err != nil {
		return failure(c, err.Error())
	}
	if _, err := s.Object(r.Object); err != nil {
		if missingStandard(s, r.Object) {
			return stored(ctx, s, c)
		}
		return failure(c, "In field: object - no CustomObject named "+r.Object+" found")
	}
	for _, m := range r.Matches {
		for _, in := range m.Mapping {
			// A parent path is checked when the rule runs.
			if _, err := s.Field(r.Object, in); err != nil && !strings.Contains(in, ".") {
				return failure(c, "objectMapping: no field named "+in+" on "+r.Object)
			}
		}
	}
	problem := r.Unsupported
	if problem == "" {
		missing, err := missingMatchingRule(ctx, s, r)
		if err != nil {
			return failure(c, err.Error())
		}
		if missing != "" {
			problem = "No matching rule named " + missing + " was found, so this rule doesn't compare with it."
		}
	}
	if problem != "" {
		// Kept and returned on retrieve, and the deploy says what it skips.
		m := message(c)
		m.ProblemType, m.Problem = "Info", storedText+" "+problem
		return storeLive(s, c, []mdapi.DeployMessage{m})
	}
	return storeLive(s, c, nil)
}

func matchingRules(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	o, err := s.Object(c.FullName)
	if err != nil {
		if missingStandard(s, c.FullName) {
			return stored(ctx, s, c)
		}
		return failure(c, "In field: object - no CustomObject named "+c.FullName+" found")
	}
	rules, err := duplicates.ParseMatchingRules(o.Name, c.Node)
	if err != nil {
		return failure(c, err.Error())
	}
	for _, r := range rules {
		if _, standard := duplicates.Build(nil).MatchingRule(o.Name, r.Name); standard {
			continue // only its status is used; its criteria are fixed
		}
		for _, item := range r.Items {
			if _, err := s.Field(o.Name, item.Field); err != nil {
				return failure(c, r.Name+": no field named "+item.Field+" on "+o.Name)
			}
		}
	}
	raw := s.Files[c.FileName]
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		// The stored file is read here, not at validation: an earlier step of
		// this deploy may have changed it.
		kind, stored, err := storedMatchingRules(ctx, tx, s.Tenant, c.FullName)
		if err != nil {
			return false, false, err
		}
		content := raw
		if stored != nil {
			if content, err = mergeMatchingRules(c.FullName, stored, raw); err != nil {
				return false, false, err
			}
			// An object has one matching rules file, whichever type name the
			// manifest used for it.
			if kind != c.Type {
				if _, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", s.Tenant, kind, c.FullName); err != nil {
					return false, false, err
				}
			}
		}
		return storeBytes(ctx, tx, s.Tenant, s.User, c, content)
	}}
}

// storedMatchingRules reads an object's matching rules file. content is nil
// when it has none.
func storedMatchingRules(ctx context.Context, tx pgx.Tx, tenant, object string) (kind string, content []byte, err error) {
	err = tx.QueryRow(ctx, "select type,content from sc_setup.metadata_components where tenant_id=$1 and type=any($2) and full_name=$3 order by modified_at desc limit 1", tenant, matchingTypes, object).Scan(&kind, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	return kind, content, err
}

// mergeMatchingRules adds a deployed file's rules to the stored file: a file
// that holds some of an object's rules leaves the others alone.
func mergeMatchingRules(object string, stored, deployed []byte) ([]byte, error) {
	old, err := mdapi.ParseTree(object, stored)
	if err != nil {
		return deployed, nil // the stored file can't be read: nothing to keep
	}
	next, err := mdapi.ParseTree(object, deployed)
	if err != nil {
		return nil, err
	}
	name := func(n *mdapi.Node) string { return strings.ToLower(n.Value("fullName")) }
	replaced := map[string]bool{}
	for _, n := range next.Children {
		replaced[name(n)] = true
	}
	var kept []*mdapi.Node
	for _, n := range old.Children {
		if n.Name == "matchingRules" && !replaced[name(n)] {
			kept = append(kept, n)
		}
	}
	if len(kept) == 0 {
		return deployed, nil
	}
	next.Children = append(kept, next.Children...)
	return next.Marshal(), nil
}

// missingMatchingRule names the first matching rule of r that is neither
// standard, nor stored, nor part of this deploy.
func missingMatchingRule(ctx context.Context, s *Snapshot, r duplicates.DuplicateRule) (string, error) {
	named := func(content []byte, object, rule string) bool {
		tree, err := mdapi.ParseTree(object, content)
		return err == nil && slices.ContainsFunc(tree.Children, func(n *mdapi.Node) bool {
			return n.Name == "matchingRules" && strings.EqualFold(n.Value("fullName"), rule)
		})
	}
	for _, m := range r.Matches {
		if _, standard := duplicates.Build(nil).MatchingRule(m.Object, m.Rule); standard {
			continue
		}
		found := false
		for path, content := range s.Files {
			if strings.EqualFold(path, "matchingRules/"+m.Object+".matchingRule") {
				found = named(content, m.Object, m.Rule)
			}
		}
		if !found {
			object := m.Object
			if o, err := s.Object(object); err == nil {
				object = o.Name
			}
			_, content, err := storedMatchingRules(ctx, s.Tx, s.Tenant, object)
			if err != nil {
				return "", err
			}
			found = content != nil && named(content, object, m.Rule)
		}
		if !found {
			return m.Object + "." + m.Rule, nil
		}
	}
	return "", nil
}

func standardDuplicateRule(fullName string) (duplicates.DuplicateRule, bool) {
	for _, r := range duplicates.StandardDuplicateRules() {
		if strings.EqualFold(r.FullName(), fullName) {
			return r, true
		}
	}
	return duplicates.DuplicateRule{}, false
}

// standardRuleProperties adds the standard rules a tenant has not replaced
// to a listMetadata answer for kind.
func standardRuleProperties(kind string, byName map[string]mdapi.FileProperties) {
	add := func(fullName, file string) {
		for name := range byName {
			if strings.EqualFold(name, fullName) {
				return
			}
		}
		const epoch = "1970-01-01T00:00:00Z"
		byName[fullName] = mdapi.FileProperties{Type: kind, FullName: fullName, FileName: file, CreatedDate: epoch, LastModifiedDate: epoch}
	}
	switch kind {
	case "DuplicateRule":
		for _, r := range duplicates.StandardDuplicateRules() {
			add(r.FullName(), "duplicateRules/"+r.FullName()+".duplicateRule")
		}
	case "MatchingRule", "MatchingRules":
		for _, r := range duplicates.StandardMatchingRules() {
			add(r.Object, "matchingRules/"+r.Object+".matchingRule")
		}
	}
}

// ruleContent is the file retrieve returns for a duplicate or matching rule
// component. stored is the deployed file, or nil. ok is false for any other
// component.
func ruleContent(kind, fullName string, stored []byte) (content []byte, ok bool, err error) {
	switch kind {
	case "DuplicateRule":
		if stored != nil {
			return stored, true, nil
		}
		r, found := standardDuplicateRule(fullName)
		if !found {
			return nil, false, nil
		}
		return r.Node().Marshal(), true, nil
	case "MatchingRule", "MatchingRules":
		// The object's deployed rules, then its standard rules. A deployed
		// rule with a standard rule's name only sets whether it is active.
		file := &mdapi.Node{Name: "MatchingRules"}
		active := map[string]bool{}
		if stored != nil {
			tree, err := mdapi.ParseTree(fullName, stored)
			if err != nil {
				return stored, true, nil // kept as it was deployed
			}
			deployed, _ := duplicates.ParseMatchingRules(fullName, tree)
			for _, r := range deployed {
				active[strings.ToLower(r.Name)] = r.Active
			}
			file.Children = slices.Clone(tree.Children)
		}
		standard := 0
		for _, r := range duplicates.StandardMatchingRules() {
			if !strings.EqualFold(r.Object, fullName) {
				continue
			}
			standard++
			file.Children = slices.DeleteFunc(file.Children, func(c *mdapi.Node) bool {
				return c.Name == "matchingRules" && strings.EqualFold(c.Value("fullName"), r.Name)
			})
			if on, replaced := active[strings.ToLower(r.Name)]; replaced {
				r.Active = on
			}
			file.Children = append(file.Children, r.Node())
		}
		if stored == nil && standard == 0 {
			return nil, false, nil
		}
		return file.Marshal(), true, nil
	}
	return nil, false, nil
}

// matchingRuleMember reports whether a manifest member such as
// "Account.My_Rule" names a rule in the matching rules file of object.
func matchingRuleMember(kind, member, object string) bool {
	owner, _, named := strings.Cut(member, ".")
	return named && owner == object && (kind == "MatchingRule" || kind == "MatchingRules")
}

var matchingTypes = []string{"MatchingRule", "MatchingRules"}

// destroyMatchingRules deletes an object's matching rules file (member
// "Account"), or one deployed rule from it (member "Account.My_Rule").
func destroyMatchingRules(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	object, rule, named := strings.Cut(c.FullName, ".")
	_, raw, err := storedMatchingRules(ctx, s.Tx, s.Tenant, object)
	if err == nil && raw == nil {
		return missingComponent(c)
	}
	if err != nil {
		return failure(c, err.Error())
	}
	without := func(raw []byte) (rest []byte, held bool, err error) {
		tree, err := mdapi.ParseTree(object, raw)
		if err != nil {
			return nil, false, err
		}
		kept := slices.DeleteFunc(slices.Clone(tree.Children), func(n *mdapi.Node) bool {
			return n.Name == "matchingRules" && strings.EqualFold(n.Value("fullName"), rule)
		})
		if slices.ContainsFunc(kept, func(n *mdapi.Node) bool { return n.Name == "matchingRules" }) {
			rest = (&mdapi.Node{Name: "MatchingRules", Children: kept}).Marshal()
		}
		return rest, len(kept) != len(tree.Children), nil
	}
	if named {
		_, held, err := without(raw)
		if err != nil {
			return failure(c, err.Error())
		}
		if !held {
			return missingComponent(c)
		}
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		// The file is read again: deleting two rules of it in one deploy, or
		// deploying it and then deleting one, must keep what the other did.
		kind, stored, err := storedMatchingRules(ctx, tx, s.Tenant, object)
		if err != nil || stored == nil {
			return false, false, err
		}
		var rest []byte
		if named {
			var held bool
			if rest, held, err = without(stored); err != nil || !held {
				return false, false, err
			}
		}
		if _, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=any($2) and full_name=$3", s.Tenant, matchingTypes, object); err != nil {
			return false, false, err
		}
		if rest == nil {
			return true, false, nil
		}
		file := mdapi.Component{Type: kind, FullName: object, FileName: "matchingRules/" + object + ".matchingRule"}
		_, _, err = storeBytes(ctx, tx, s.Tenant, s.User, file, rest)
		return err == nil, false, err
	}}
}
