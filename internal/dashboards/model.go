// Package dashboards owns saved viewer-executed dashboards.
package dashboards

import (
	"encoding/json"
	"salescompel/internal/contract"
	"salescompel/internal/jsonstrict"
	"time"
)

// spec: dsh-01
type Component struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	ReportID string `json:"reportId"`
	Measure  int    `json:"measure"`
	SortDir  string `json:"sortDir"`
}
type Dashboard struct {
	ID               string      `json:"id"`
	DeveloperName    string      `json:"developerName"`
	Label            string      `json:"label"`
	Description      string      `json:"description"`
	Folder           string      `json:"folder"`
	OwnerID          string      `json:"ownerId"`
	OwnedByMe        bool        `json:"ownedByMe"`
	CanEdit          bool        `json:"canEdit"`
	Components       []Component `json:"components"`
	LastModifiedDate time.Time   `json:"lastModifiedDate"`
}
type ComponentRow struct {
	Label string  `json:"label"`
	Value *string `json:"value"`
}
type ComponentResult struct {
	Status string             `json:"status"`
	Error  *contract.APIError `json:"error,omitempty"`
	Value  *string            `json:"value"`
	Rows   []ComponentRow     `json:"rows"`
	More   int                `json:"more"`
}
type RunResult struct {
	RanAt      time.Time         `json:"ranAt"`
	Components []ComponentResult `json:"components"`
}

// UnmarshalJSON defaults an omitted measure to record count, retaining index 0.
// spec: dsh-01
func (c *Component) UnmarshalJSON(raw []byte) error {
	type wire Component
	v := wire{Measure: -1}
	if e := jsonstrict.Decode(raw, &v); e != nil {
		return e
	}
	*c = Component(v)
	return nil
}

// Stored rows tolerate properties introduced by other server versions.
func decodeStoredComponents(raw []byte) ([]Component, error) {
	var items []json.RawMessage
	if e := json.Unmarshal(raw, &items); e != nil {
		return nil, e
	}
	var out []Component
	for _, item := range items {
		type wire Component
		v := wire{Measure: -1}
		if e := json.Unmarshal(item, &v); e != nil {
			return nil, e
		}
		out = append(out, Component(v))
	}
	return out, nil
}
