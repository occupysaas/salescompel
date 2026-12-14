// Package dryrun classifies a backup and optional metadata without writing
// to the database.
package dryrun

// Class is an item's classification.
type Class string

const (
	Supported         Class = "supported"
	StoredNotEnforced Class = "storedNotEnforced"
	Absent            Class = "absent"
	Inaccessible      Class = "inaccessible"
	Unsupported       Class = "unsupported"
	Invalid           Class = "invalid"
)

// Severity is an item's severity.
type Severity string

const (
	Blocker Severity = "blocker"
	Warning Severity = "warning"
	Info    Severity = "info"
)

// Item is one line of the report.
type Item struct {
	Area           string   `json:"area"` // bundle, metadata, data, file
	Type           string   `json:"type"`
	Name           string   `json:"name"`
	Path           string   `json:"path"`
	Classification Class    `json:"classification"`
	Severity       Severity `json:"severity"`
	Code           string   `json:"code"`
	Message        string   `json:"message"`
	Rows           *int     `json:"rows"`
	ExampleIDs     []string `json:"exampleIds"`   // validation-rule-rejects-rows: up to five source record IDs
	NotEvaluated   int      `json:"notEvaluated"` // validation rules: rows skipped for a value the field cannot take
	Lines          []int    `json:"lines"`
	Line           *int     `json:"line"`
	Column         *int     `json:"column"`
}
