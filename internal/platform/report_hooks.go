package platform

import (
	"salescompel/internal/metadata"
	"salescompel/internal/reports"
)

func init() {
	metadata.ReportRepairField = reports.RepairField
	metadata.ReportRepairObject = reports.RepairObject
}
