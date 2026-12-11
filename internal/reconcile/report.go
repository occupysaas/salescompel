package reconcile

import (
	"slices"
	"time"
)

type Difference struct {
	Row      int64    `json:"row"`
	SourceID string   `json:"sourceId"`
	TargetID string   `json:"targetId"`
	Code     string   `json:"code"`
	Fields   []string `json:"fields"`
}

type ObjectResult struct {
	Object         string             `json:"object"`
	InputRows      int64              `json:"inputRows"`
	Matched        int64              `json:"matched"`
	Differs        int64              `json:"differs"`
	Absent         int64              `json:"absent"`
	NotCompared    int64              `json:"notCompared"`
	Extras         int64              `json:"extras"`
	Codes          map[string]int64   `json:"codes"`
	ExplainedCodes map[string]int64   `json:"explainedCodes"`
	FirstRows      map[string][]int64 `json:"firstRows"`
	Ignored        []string           `json:"ignored"`
	Digest         string             `json:"digest"`
}

type changedRecord struct {
	object, sourceID, targetID string
	row                        int64
}

type Report struct {
	Format        string         `json:"format"`
	Version       int            `json:"version"`
	Mode          string         `json:"mode"`
	Tenant        string         `json:"tenant"`
	SourceOrg     string         `json:"sourceOrg"`
	InputHash     string         `json:"inputHash"`
	Run           string         `json:"run"`
	ReferenceTime time.Time      `json:"referenceTime"`
	StartedAt     time.Time      `json:"startedAt"`
	FinishedAt    time.Time      `json:"finishedAt"`
	Notes         []string       `json:"notes,omitempty"`
	Objects       []ObjectResult `json:"objects"`
	Changed       []Difference   `json:"changed"`
	ChangedTotal  int64          `json:"changedTotal"`
	Explained     int64          `json:"explained"`
	Unexplained   int64          `json:"unexplained"`
	lastChanged   changedRecord
}

// Add records one difference. The comparison loop counts each input row once.
func (r *Report) Add(object string, d Difference)            { r.add(object, d, Explained(d.Code)) }
func (r *Report) AddLoadOutcome(object string, d Difference) { r.add(object, d, true) }
func (r *Report) result(object string) *ObjectResult {
	for i := range r.Objects {
		if r.Objects[i].Object == object {
			return &r.Objects[i]
		}
	}
	r.Objects = append(r.Objects, ObjectResult{Object: object})
	return &r.Objects[len(r.Objects)-1]
}
func (r *Report) add(object string, d Difference, explained bool) {
	r.count(object, d, explained)
	if changedCode(d.Code) {
		key := changedRecord{object, d.SourceID, d.TargetID, d.Row}
		position := r.ChangedTotal
		if position == 0 || key != r.lastChanged {
			position++
			r.lastChanged = key
		}
		r.changedAt(position, d)
	}
}

func changedCode(code string) bool {
	switch code {
	case CodeChangedAfterLoad, CodeChangedAfterExport, CodeDeletedAfterLoad, CodeDeletedAfterExport:
		return true
	}
	return false
}

func (r *Report) changedAt(position int64, d Difference) {
	if position > r.ChangedTotal {
		r.ChangedTotal = position
		if len(r.Changed) < 1000 {
			r.Changed = append(r.Changed, d)
		}
	} else if position <= int64(len(r.Changed)) {
		entry := &r.Changed[position-1]
		for _, field := range d.Fields {
			if !slices.Contains(entry.Fields, field) {
				entry.Fields = append(entry.Fields, field)
			}
		}
	}
}

func (r *Report) count(object string, d Difference, explained bool) {
	o := r.result(object)
	if o.Codes == nil {
		o.Codes = map[string]int64{}
	}
	o.Codes[d.Code]++
	if o.FirstRows == nil {
		o.FirstRows = map[string][]int64{}
	}
	if d.Row > 0 && len(o.FirstRows[d.Code]) < 5 {
		o.FirstRows[d.Code] = append(o.FirstRows[d.Code], d.Row)
	}
	if explained {
		if o.ExplainedCodes == nil {
			o.ExplainedCodes = map[string]int64{}
		}
		o.ExplainedCodes[d.Code]++
		r.Explained++
	} else {
		r.Unexplained++
	}
}
func (r Report) ExitCode() int {
	if r.Unexplained > 0 {
		return 4
	}
	return 0
}
