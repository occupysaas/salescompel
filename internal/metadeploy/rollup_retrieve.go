package metadeploy

import (
	"slices"
	"strings"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// summaryMembers are the roll-up members the live definition owns on
// retrieve, so a stale remainder cannot bring old values back.
var summaryMembers = []string{"summaryForeignKey", "summarizedField", "summaryOperation", "summaryFilterItems"}

// summaryOwned is mdapi.Merge's liveOwned callback for a roll-up's field node.
func summaryOwned(p []string) bool {
	return len(p) > 0 && slices.Contains(summaryMembers, p[0])
}

// rollupNode writes the live roll-up f as a CustomField node: type Summary
// (not its result's kind), the foreign key, summarized field and filter
// fields qualified with the detail object, and the operation in lower case.
// A count has no summarized field. The caller merges the remainder.
func rollupNode(f metadata.Field) *mdapi.Node {
	def := f.Options.Summary
	n := node("fields", "fullName", f.Name, "label", f.Label, "type", "Summary", "summaryForeignKey", def.Detail+"."+def.ForeignKey)
	if def.Field != "" {
		n.Children = append(n.Children, &mdapi.Node{Name: "summarizedField", Text: def.Detail + "." + def.Field})
	}
	n.Children = append(n.Children, &mdapi.Node{Name: "summaryOperation", Text: strings.ToLower(def.Operation)})
	for _, item := range def.Filters {
		c := node("summaryFilterItems", "field", def.Detail+"."+item.Field, "operation", item.Operation)
		if item.Value != "" {
			c.Children = append(c.Children, &mdapi.Node{Name: "value", Text: item.Value})
		}
		n.Children = append(n.Children, c)
	}
	return n
}
