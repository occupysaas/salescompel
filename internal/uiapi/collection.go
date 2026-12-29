package uiapi

import (
	"net/url"
	"strconv"
	"strings"
)

// The paths of the two record collections' page URLs (D100-16).
const (
	listRecordsBase    = "/services/data/v65.0/ui-api/list-records/"
	relatedRecordsBase = "/services/data/v65.0/ui-api/related-list-records/"
)

// ListRef is a list's listReference: the list view's id (empty for none)
// and API name, its object, and its type, "listView" or "mru".
type ListRef struct{ ID, APIName, Object, Type string }

// RelatedRef is a related list's listReference: the parent record, its
// object and record type (empty for none), the related list as asked, and
// the child object.
type RelatedRef struct{ ParentRecordID, ParentObject, RecordTypeID, RelatedListID, Child string }

// ListCollection is a List Record Collection (D100-14, D100-16): the page p
// of a list, pg its paging, recs its rows, more whether another row follows.
// lp.SortBy is the sort that applied; infoETag is the list's List Info eTag.
func ListCollection(ref ListRef, lp ListParams, p Page, pg Paging, recs []Record, more bool, infoETag string) map[string]any {
	base := listRecordsBase + url.PathEscape(ref.Object) + "/" + url.PathEscape(ref.APIName)
	out := pageKeys(base, lp, p, pg, recs, more)
	out["listInfoETag"] = infoETag
	out["listReference"] = listReferenceMap(ref)
	out["searchTerm"] = nil
	out["sortBy"] = nil
	if len(lp.SortBy) > 0 {
		out["sortBy"] = strings.Join(sortStrings(lp.SortBy), ",")
	}
	return out
}

// RelatedCollection is a Related List Record Collection (D100-15, D100-16),
// paged as ListCollection is. columnLabels is labels (empty when nil) when
// lp.ColumnLabels asks for it (D100-35), else null; sortBy is an array of the
// keys that applied.
func RelatedCollection(ref RelatedRef, lp ListParams, p Page, pg Paging, recs []Record, more bool, labels map[string]string, infoETag string) map[string]any {
	base := relatedRecordsBase + url.PathEscape(ref.ParentRecordID) + "/" + url.PathEscape(ref.RelatedListID)
	out := pageKeys(base, lp, p, pg, recs, more)
	out["columnLabels"] = nil
	if lp.ColumnLabels {
		if labels == nil {
			labels = map[string]string{}
		}
		out["columnLabels"] = labels
	}
	out["listInfoETag"] = infoETag
	out["listReference"] = relatedReferenceMap(ref)
	out["sortBy"] = sortStrings(lp.SortBy)
	return out
}

// relatedReferenceMap is the listReference of a related list, shared by the
// Related List Record Collection and Related List Info (D100-15, D100-31).
// inContextOfRecordId is the parent record, null where there is none (the
// info of a related list names no record).
func relatedReferenceMap(ref RelatedRef) map[string]any {
	return map[string]any{
		"id":                  nil,
		"inContextOfRecordId": nullable(ref.ParentRecordID),
		"listViewApiName":     nil,
		"objectApiName":       ref.Child,
		"parentObjectApiName": ref.ParentObject,
		"recordTypeId":        nullable(ref.RecordTypeID),
		"relatedListId":       ref.RelatedListID,
		"type":                "relatedList",
	}
}

// pageKeys are the keys both collections share: the names asked for, the
// rows, and the three page tokens and their URLs. nextPageToken is set only
// when another row follows and its offset is within pg.MaxOffset;
// previousPageToken is null on the first page. A URL is null where its token
// is.
func pageKeys(base string, lp ListParams, p Page, pg Paging, recs []Record, more bool) map[string]any {
	if recs == nil {
		recs = []Record{}
	}
	out := map[string]any{
		"count":             len(recs),
		"currentPageToken":  strconv.Itoa(p.Offset),
		"currentPageUrl":    pageURL(base, lp, p.Size, p.Offset),
		"fields":            nonNil(lp.Fields),
		"nextPageToken":     nil,
		"nextPageUrl":       nil,
		"optionalFields":    nonNil(lp.Optional),
		"pageSize":          p.Size,
		"previousPageToken": nil,
		"previousPageUrl":   nil,
		"records":           recs,
		"where":             nil,
	}
	if next := p.Offset + p.Size; more && next <= pg.MaxOffset {
		out["nextPageToken"] = strconv.Itoa(next)
		out["nextPageUrl"] = pageURL(base, lp, p.Size, next)
	}
	if p.Offset > 0 {
		previous := max(0, p.Offset-p.Size)
		out["previousPageToken"] = strconv.Itoa(previous)
		out["previousPageUrl"] = pageURL(base, lp, p.Size, previous)
	}
	return out
}

// pageURL is the path of one page: base, then the request's names, sort,
// page size and the page's token as query parameters.
func pageURL(base string, lp ListParams, size, offset int) string {
	q := url.Values{}
	if len(lp.Fields) > 0 {
		q.Set("fields", strings.Join(lp.Fields, ","))
	}
	if len(lp.Optional) > 0 {
		q.Set("optionalFields", strings.Join(lp.Optional, ","))
	}
	if len(lp.SortBy) > 0 {
		q.Set("sortBy", strings.Join(sortStrings(lp.SortBy), ","))
	}
	q.Set("pageSize", strconv.Itoa(size))
	q.Set("pageToken", strconv.Itoa(offset))
	return base + "?" + q.Encode()
}

// sortStrings are the keys as a client writes them, never nil.
func sortStrings(keys []SortKey) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k.String()
	}
	return out
}

// nonNil is names, or an empty slice for none, so JSON shows [] not null.
func nonNil(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}

// nullable is s, or nil (JSON null) when s is empty.
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
