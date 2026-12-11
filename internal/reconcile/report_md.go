package reconcile

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

func markdown(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Reconciliation report\n\n## Unexplained differences (%d)\n", r.Unexplained)
	writeCodes(&b, r.Objects, false)
	b.WriteString("\n## Changed records\n")
	if int64(len(r.Changed)) < r.ChangedTotal {
		fmt.Fprintf(&b, "Showing the first %d of %d changed records.\n", len(r.Changed), r.ChangedTotal)
	}
	for _, d := range r.Changed {
		fmt.Fprintf(&b, "- Row %d, source %s, target %s, %s, fields %s\n", d.Row, d.SourceID, d.TargetID, d.Code, strings.Join(d.Fields, ", "))
	}
	fmt.Fprintf(&b, "\n## Explained differences by code (%d)\n", r.Explained)
	writeCodes(&b, r.Objects, true)
	b.WriteString("\n## Counts\n\n| Object | Input rows | Matched | Differs | Absent | Not compared | Extras |\n|---|---:|---:|---:|---:|---:|---:|\n")
	for _, o := range r.Objects {
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d |\n", o.Object, o.InputRows, o.Matched, o.Differs, o.Absent, o.NotCompared, o.Extras)
	}
	for _, o := range r.Objects {
		fmt.Fprintf(&b, "\n- %s digest: %s; ignored columns: %s\n", o.Object, o.Digest, strings.Join(o.Ignored, ", "))
	}
	fmt.Fprintf(&b, "\nMode: %s\n\nTenant: %s\n\nSource org: %s\n\nInput hash: %s\n\nRun: %s\n\nReference time: %s\n\nStarted: %s\n\nFinished: %s\n", r.Mode, r.Tenant, r.SourceOrg, r.InputHash, r.Run, r.ReferenceTime.Format(time.RFC3339Nano), r.StartedAt.Format(time.RFC3339Nano), r.FinishedAt.Format(time.RFC3339Nano))
	for _, note := range r.Notes {
		fmt.Fprintf(&b, "\nNote: %s\n", note)
	}
	return b.String()
}
func writeCodes(b *strings.Builder, objects []ObjectResult, explained bool) {
	for _, o := range objects {
		for _, code := range slices.Sorted(maps.Keys(o.Codes)) {
			count := o.ExplainedCodes[code]
			if !explained {
				count = o.Codes[code] - count
			}
			if count > 0 {
				fmt.Fprintf(b, "- %s: %s (%d); first rows for code: %v\n", o.Object, code, count, o.FirstRows[code])
			}
		}
	}
}
