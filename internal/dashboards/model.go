// Package dashboards owns saved viewer-executed dashboards.
package dashboards

import (
	"salescompel/internal/contract"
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
