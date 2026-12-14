package metadeploy

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
)

// A stored rule has a discovery row and lives in the opaque object document.
func writeStoredRule(ctx context.Context, tx pgx.Tx, j job, c mdapi.Component, deletion bool) (bool, bool, error) {
	obj, name, _ := strings.Cut(c.FullName, ".")
	parent := mdapi.Component{Type: "CustomObject", FullName: obj, FileName: "objects/" + obj + ".object"}
	var raw []byte
	err := tx.QueryRow(ctx, "select content from sc_setup.metadata_components where tenant_id=$1 and type='CustomObject' and full_name=$2 for update", j.tenant, obj).Scan(&raw)
	doc := node("CustomObject")
	if err == nil {
		doc, err = mdapi.ParseTree(parent.FileName, raw)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, false, err
	}
	matches := func(n *mdapi.Node) bool { return n.Name == "validationRules" && n.Value("fullName") == name }
	i := slices.IndexFunc(doc.Children, matches)
	var changed, created bool
	if deletion {
		if i >= 0 {
			doc.Children = slices.Delete(doc.Children, i, i+1)
		}
		tag, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", j.tenant, c.Type, c.FullName)
		if err != nil {
			return false, false, err
		}
		changed = tag.RowsAffected() > 0
	} else {
		if i < 0 {
			doc.Children = append(doc.Children, c.Node)
		} else {
			doc.Children[i] = c.Node
		}
		changed, created, err = storeBytes(ctx, tx, j.tenant, j.user, c, c.Node.Marshal())
		if err != nil {
			return false, false, err
		}
	}
	if !deletion || i >= 0 {
		_, _, err = storeBytes(ctx, tx, j.tenant, j.user, parent, doc.Marshal())
		if err != nil {
			return false, false, err
		}
	}
	return changed, created, nil
}

// A whole-object deploy replaces the stored document but omitted rules survive.
// Restore those children before indexing the final document.
func storeObjectRules(ctx context.Context, tx pgx.Tx, j job, c mdapi.Component, raw []byte) (bool, bool, error) {
	present := map[string]bool{}
	for _, r := range named(c.Node, "validationRules") {
		present[r.Value("fullName")] = true
	}
	rows, err := tx.Query(ctx, "select split_part(full_name,'.',2),content from sc_setup.metadata_components where tenant_id=$1 and type='ValidationRule' and split_part(full_name,'.',1)=$2 order by full_name", j.tenant, c.FullName)
	if err != nil {
		return false, false, err
	}
	defer rows.Close()
	restored := false
	for rows.Next() {
		var name string
		var content []byte
		if err := rows.Scan(&name, &content); err != nil {
			return false, false, err
		}
		if present[name] {
			continue
		}
		rule, err := mdapi.ParseTree(c.FileName, content)
		if err != nil {
			return false, false, err
		}
		c.Node.Children = append(c.Node.Children, rule)
		restored = true
	}
	if err := rows.Err(); err != nil {
		return false, false, err
	}
	if restored {
		raw = c.Node.Marshal()
	}
	return storeBytes(ctx, tx, j.tenant, j.user, c, raw)
}

// Retrieve the selected children in a single wire-format object, including
// legacy discovery rows that have no stored parent document.
func storedRuleMembers(ctx context.Context, tx pgx.Tx, tenant, object string, scope selection) ([]byte, error) {
	rows, err := tx.Query(ctx, `select type,full_name,content from sc_setup.metadata_components
 where tenant_id=$1 and split_part(full_name,'.',1)=$2 order by type,full_name`, tenant, object)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	parent := node("CustomObject")
	for rows.Next() {
		var kind, fullName string
		var raw []byte
		if err := rows.Scan(&kind, &fullName, &raw); err != nil {
			return nil, err
		}
		if childTags[kind] == "" || !scope[kind][fullName] {
			continue
		}
		child, err := mdapi.ParseTree(fullName, raw)
		if err != nil {
			return nil, err
		}
		parent.Children = append(parent.Children, child)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return parent.Marshal(), nil
}
