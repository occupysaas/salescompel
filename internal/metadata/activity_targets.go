package metadata

import "strings"

// WhoTargets lists the person records accepted by Task and Event.
var WhoTargets = []string{"Contact", "Lead"}

// IsActivityObject reports whether the object uses WhoId and WhatId.
func IsActivityObject(name string) bool {
	return strings.EqualFold(name, "Task") || strings.EqualFold(name, "Event")
}

// NameTraversable reports whether the polymorphic lookup exposes a Name relationship.
func NameTraversable(object, field string) bool {
	return (IsActivityObject(object) && (strings.EqualFold(field, "WhoId") || strings.EqualFold(field, "WhatId"))) ||
		(strings.EqualFold(object, "Note") && strings.EqualFold(field, "ParentId")) || emailPolymorphic(object, field)
}

// ActivityTarget reports whether a record can be the What of an activity.
func ActivityTarget(o Object) bool {
	switch o.Name {
	case "Account", "Opportunity", "Campaign", "Product2", "Quote", "Order":
		return true
	}
	return !o.Standard && strings.HasSuffix(o.Name, "__c") && NoteParent(o)
}

// NoteParent reports whether a record can own a classic Note.
func NoteParent(o Object) bool {
	return Recyclable(o) && o.Prefix != "" && !IsSetupObject(o.Name) && !IsFileObject(o.Name) && !IsShareObject(o.Name) && !IsActivityObject(o.Name) && !IsEmailObject(o.Name) && o.Name != "Note" && o.Name != "OpportunityHistory"
}
