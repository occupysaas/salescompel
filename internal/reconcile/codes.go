package reconcile

const (
	CodeDeltaConflictKept        = "delta-conflict-kept"
	CodeDeleteNotLoaded          = "delete-not-loaded"
	CodeDeltaDeletionsIncomplete = "delta-deletions-incomplete"
	CodeIDRemapped               = "id-remapped"
	CodeReferenceUnresolved      = "reference-unresolved"
	CodeUserSkipped              = "user-skipped"
	CodeOwnerQueueMapped         = "owner-queue-mapped"
	CodeOwnerSubstituted         = "owner-substituted"
	CodeAuditUserSubstituted     = "audit-user-substituted"
	CodeDerivedChildMissing      = "derived-child-missing"
	CodeChangedAfterLoad         = "changed-after-load"
	CodeChangedAfterExport       = "changed-after-export"
	CodeDeletedAfterLoad         = "deleted-after-load"
	CodeDeletedAfterExport       = "deleted-after-export"
	CodeOtherInput               = "other-input"
	CodeLoadGap                  = "load-gap"
	CodeSourceDeleted            = "source-deleted"
	CodeValueDiffers             = "value-differs"
	CodeDerivedDiffers           = "derived-differs"
	CodeRecordMissing            = "record-missing"
	CodeRecordNotExported        = "record-not-exported"
	CodeObjectNotExported        = "object-not-exported"
	CodeObjectAbsent             = "object-absent"
	CodeUserUnmapped             = "user-unmapped"
	CodeFileDiffers              = "file-differs"
	CodeDeltaDeleteInvalidTarget = "delta-delete-invalid-target"
	CodeInputHashDiffers         = "input-hash-differs"
)

// Explained classifies reconcile codes. The caller identifies copied load outcomes separately.
func Explained(code string) bool {
	switch code {
	case CodeDeltaConflictKept,
		CodeDeleteNotLoaded,
		CodeDeltaDeletionsIncomplete,
		CodeIDRemapped,
		CodeReferenceUnresolved,
		CodeUserSkipped,
		CodeOwnerQueueMapped,
		CodeOwnerSubstituted,
		CodeAuditUserSubstituted,
		CodeDerivedChildMissing,
		CodeChangedAfterLoad,
		CodeChangedAfterExport,
		CodeDeletedAfterLoad,
		CodeDeletedAfterExport,
		CodeOtherInput,
		CodeLoadGap,
		CodeObjectAbsent,
		CodeSourceDeleted:
		return true
	}
	return false
}
