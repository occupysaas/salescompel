package metadeploy

import (
	"salescompel/internal/layout"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"slices"
	"strings"
)

func relationship(s metadata.Snapshot, obj, name string) (metadata.ChildRelationship, bool) {
	for _, r := range s.ChildRelationships(obj) {
		if r.RelationshipName == name || r.ChildSObject+"."+r.Field == name {
			return r, true
		}
	}
	return metadata.ChildRelationship{}, false
}
func readRelated(s metadata.Snapshot, obj string, n *mdapi.Node) (layout.RelatedList, bool, error) {
	name := n.Value("relatedList")
	rel, ok := relationship(s, obj, name)
	if !ok {
		return layout.RelatedList{}, true, nil
	}
	v := layout.RelatedList{Relationship: rel.RelationshipName, Limit: 5, Sort: "Name", SortDescending: n.Value("sortOrder") == "Desc"}
	if _, err := s.Field(rel.ChildSObject, v.Sort); err != nil {
		v.Sort = "Id"
	}
	if sort := n.Value("sortField"); sort != "" {
		if _, err := s.Field(rel.ChildSObject, sort); err == nil {
			v.Sort = sort
		}
	}
	kept := false
	for _, f := range named(n, "fields") {
		if _, err := s.Field(rel.ChildSObject, f.Text); err != nil {
			if strings.HasSuffix(f.Text, "__c") {
				return v, false, missing("field", "CustomField", rel.ChildSObject+"."+f.Text)
			}
			kept = true
			continue
		}
		v.Columns = append(v.Columns, f.Text)
	}
	return v, kept, nil
}
func writeRelated(s metadata.Snapshot, obj string, r *mdapi.Node, lists []layout.RelatedList) {
	old := map[string]*mdapi.Node{}
	r.Children = slices.DeleteFunc(r.Children, func(n *mdapi.Node) bool {
		if n.Name != "relatedLists" {
			return false
		}
		rel, ok := relationship(s, obj, n.Value("relatedList"))
		if ok {
			old[rel.RelationshipName] = n
		}
		return ok
	})
	for _, v := range lists {
		n := old[v.Relationship]
		if n == nil {
			n = node("relatedLists", "relatedList", v.Relationship)
		}
		rel, _ := relationship(s, obj, v.Relationship)
		n.Children = slices.DeleteFunc(n.Children, func(c *mdapi.Node) bool {
			if c.Name != "fields" {
				return c.Name == "sortField" || c.Name == "sortOrder"
			}
			_, err := s.Field(rel.ChildSObject, c.Text)
			return err == nil
		})
		for _, f := range v.Columns {
			n.Children = append(n.Children, &mdapi.Node{Name: "fields", Text: f})
		}
		order := "Asc"
		if v.SortDescending {
			order = "Desc"
		}
		n.Children = append(n.Children, node("relatedLists", "sortField", v.Sort, "sortOrder", order).Children...)
		r.Children = append(r.Children, n)
	}
}
