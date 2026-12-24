package load

import (
	"fmt"
	"sort"
	"strings"
)

// codeMessages is the message the reports give for each code. Messages
// come only from this table, never from an error the record service
// returned: those can quote the rejected value.
var codeMessages = map[string]string{
	// Load codes.
	codeDeleteNotLoaded:      "No loaded record matched the deletion.",
	codeDeleteAlreadyDeleted: "The record is already absent or in the recycle bin.",
	codeDeleteInvalidTarget:  "The mapped record does not belong to this object or cannot go to the recycle bin.",
	codeUserNotUpdated:       "The mapped user differs from the source and was left unchanged. Review the user in Setup.",
	codeMaybeDeleted:         "The record is missing from a full copy. Check it before deleting it.",
	codeDeletionsIncomplete:  "The source could not list all deletions for this object.",
	codeConflictKept:         "The record changed in SalesCompel. The local edit was kept.",
	codeConflictOverwritten:  "The delta overwrote a SalesCompel edit.",
	codeIDRemapped:           "The record got a new ID because the source ID could not be kept.",
	codePrefixNotAdopted:     "The object kept its own key prefix, so source IDs could not be kept.",
	codeUnresolved:           "A reference names a record that was not loaded.",
	codeIDColumnMissing:      "The file has no Id column, so its rows cannot be loaded once only.",
	codeSourceDeleted:        "The row was deleted in the source.",
	"forecast-type-unmapped": "A forecast type has no match (only opportunity revenue is forecast); its quotas and adjustments are not loaded.",
	codeMerged:               "The source Contact maps to the Contact created with its person account.",
	codeDiffers:              "The listed Contact values differ from the Account or have no Account mirror. The Account values were kept.",
	codeMissingAccount:       "AccountId does not map to a loaded person account.",
	"user-placeholder":       "An owner or audit column names a user missing from User.csv; an inactive placeholder user was created.",
	"user-skipped":           "The users file skips this user; its records belong to the acting user.",
	"profile-mapped":         "A source profile has no match; users get the Minimum Access profile.",
	"territory-unmapped":     "A territory's model or type is not in the input; the territory and its assignments are not loaded.",
	codeSetManaged:           "The permission set belongs to Salesforce or a package and is not in the loaded metadata. It and its assignments are not loaded.",
	codeSetGroup:             "SalesCompel has no permission set groups. Assign the group's permission sets to its users instead.",
	codeSetOfProfile:         "The assignment belongs to a profile. SalesCompel makes it with the user.",
	codeSetUnmatched:         "A permission set is not in the loaded metadata, so its assignments cannot load.",
	codeGroupType:            "SalesCompel has no groups of this type, so their members are not loaded.",
	"owner-queue-mapped":     "A queue owner was replaced by the acting user.",
	codeFileMissing:          "The row's file is missing from the input.",
	codeFileCorrupt:          "The row's file is damaged or does not match its size or hash.",
	"already-loaded":         "An earlier run loaded the row.",
	codeOwnerNoRead:          "The owner cannot read this object; load mode kept the owner.",
	"computed-value-dropped": "The column holds a value the load cannot write, so it is dropped.",
	codeNotLoaded:            "Pass 1 did not load the row, so pass 2 has nothing to set.",
	// Record service codes.
	"MALFORMED_ID":                                  "The Id is not a valid record ID.",
	"INVALID_CROSS_REFERENCE_KEY":                   "A required reference names a record that does not exist.",
	"REQUIRED_FIELD_MISSING":                        "A required field has no value.",
	"INVALID_FIELD":                                 "A value is not valid for its field.",
	"INVALID_TYPE":                                  "A value does not have the field's type.",
	"INVALID_FIELD_FOR_INSERT_UPDATE":               "A field cannot be written.",
	"FIELD_INTEGRITY_EXCEPTION":                     "A value breaks a rule of its field.",
	"FIELD_NOT_UPDATABLE":                           "A field cannot be updated.",
	"NUMBER_OUTSIDE_VALID_RANGE":                    "A number is outside its field's range.",
	"STRING_TOO_LONG":                               "A value is longer than its field allows.",
	"INVALID_EMAIL_ADDRESS":                         "A value is not a valid email address.",
	"INVALID_OR_NULL_FOR_RESTRICTED_PICKLIST":       "A value is not in the field's restricted picklist.",
	"DUPLICATE_VALUE":                               "A value must be unique and another record has it.",
	"ENTITY_IS_DELETED":                             "A referenced record is deleted.",
	"INSUFFICIENT_ACCESS_OR_READONLY":               "The acting user cannot write this record.",
	"INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY": "The acting user cannot reach a referenced record.",
	"INACTIVE_OWNER_OR_USER":                        "The owner or a referenced user is inactive.",
	"CANNOT_INSERT_UPDATE_ACTIVATE_ENTITY":          "A rule on the object rejected the record.",
	"FIELD_CUSTOM_VALIDATION_EXCEPTION":             "A validation rule rejected the record.",
	"STANDARD_PRICE_NOT_DEFINED":                    "The product has no standard price.",
}

// message is code's message, or a generic one for a code the table lacks.
func message(code string) string {
	if m, ok := codeMessages[code]; ok {
		return m
	}
	return "The record service rejected the row with this code."
}

// auditFieldsSubstituted are user lookups an unresolved cell leaves to the
// record service's default, the acting user.
var auditFieldsSubstituted = map[string]bool{"OwnerId": true, "CreatedById": true, "LastModifiedById": true}

// renderMarkdown is load-report.md: failures, warnings, created users to
// review, then counts.
func renderMarkdown(r Report) string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	p("# Load report\n\n")
	p("- Run: %s (%s)\n- Tenant: %s\n- Source org: %s\n- Acting user: %s\n- Input hash: %s\n", r.Run, r.State, r.Tenant, r.SourceOrg, r.ActingUser, r.InputHash)
	p("- Started: %s\n", r.StartedAt)
	if r.FinishedAt != "" {
		p("- Finished: %s\n", r.FinishedAt)
	}
	if r.DryRun.Verdict != "" {
		p("- Dry run: %s (%s)\n", r.DryRun.Verdict, r.DryRun.Report)
	}
	var phases []string
	for _, ph := range r.Phases {
		phases = append(phases, ph.Name+" "+ph.State)
	}
	p("- Phases: %s\n", strings.Join(phases, ", "))
	if len(r.AcceptedBlockers) > 0 {
		p("- Accepted blockers: %s\n", joinCounts(r.AcceptedBlockers))
	}
	if r.Delta != nil {
		renderDelta(&b, r.Delta)
	}

	p("\n## Failures\n\n")
	failures := 0
	for _, o := range r.Objects {
		for _, code := range sortedKeys(o.Failed) {
			failures++
			p("- %s (%s): %d rows failed with %s: %s See errors/%s.csv.\n", o.Object, passName(o), o.Failed[code], code, message(code), o.Object)
		}
		for _, code := range sortedKeys(o.Skipped) {
			if blockerSkips[code] {
				failures++
				p("- %s (%s): %d rows skipped, %s: %s See errors/%s.csv.\n", o.Object, passName(o), o.Skipped[code], code, message(code), o.Object)
			}
		}
	}
	if failures == 0 {
		p("None.\n")
	}

	if len(r.MetadataLeftOut) > 0 {
		p("\n## Metadata left out\n\nThe deploy refused these components, so the load went on without them.\n\n| Type | Component | Reason |\n| --- | --- | --- |\n")
		cell := strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ")
		for _, c := range r.MetadataLeftOut {
			name := c.Name
			if name == "" {
				name = c.File
			}
			p("| %s | %s | %s |\n", cell.Replace(c.Type), cell.Replace(name), cell.Replace(c.Problem))
		}
	}

	p("\n## Warnings\n\n")
	n := renderWarnings(&b, r)
	if n == 0 {
		p("None.\n")
	}

	p("\n## Created users to review\n\n")
	if len(r.Users.CreatedUsers) == 0 {
		p("None.\n")
	} else {
		p("These users were created inactive. Activate the ones who should sign in (Setup, Users).\n\n| User ID | Source ID |\n| --- | --- |\n")
		for _, u := range r.Users.CreatedUsers {
			p("| %s | %s |\n", u.ID, u.SourceID)
		}
	}

	p("\n## Counts\n\n| Object | Phase | Input rows | Loaded | Already loaded | Skipped | Failed |")
	if r.Delta != nil {
		p(" Updated | Restored | Unchanged | Deleted | Pending cascades |")
	}
	p("\n| --- | --- | --- | --- | --- | --- | --- |")
	if r.Delta != nil {
		p(" --- | --- | --- | --- | --- |")
	}
	p("\n")
	for _, o := range r.Objects {
		p("| %s | %s | %d | %d | %d | %s | %s |", o.Object, passName(o), o.InputRows, o.Loaded, o.Already, countCell(o.Skipped), countCell(o.Failed))
		if r.Delta != nil {
			p(" %d | %d | %d | %d | %d |", o.Updated, o.Restored, o.Unchanged, o.Deleted, o.PendingCascades)
		}
		p("\n")
	}
	p("\nUsers: %d created, %d placeholders, %d matched, %d already loaded, %d skipped.\n",
		r.Users.Created, r.Users.Placeholders, r.Users.Matched, r.Users.Already, r.Users.Skipped)
	p("Files: %d stored, %d bytes, %d reused a stored file.\n", r.Files.Stored, r.Files.Bytes, r.Files.Deduped)
	p("Derived values: %d parents deferred, %d recomputed.\n", r.Derived.Deferred, r.Derived.Recomputed)
	for _, o := range r.Objects {
		for _, f := range sortedKeys(o.Deferred) {
			p("%s.%s: %d values deferred to pass 2.\n", o.Object, f, o.Deferred[f])
		}
	}
	return b.String()
}

func renderDelta(b *strings.Builder, d *DeltaSummary) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Delta\n\n- Since: %s\n- Covered until: %s\n- Base run: %s\n", d.Since, d.CoveredUntil, d.BaseRun)
	if d.RetryOf != "" {
		p("- Retry of: %s\n", d.RetryOf)
	}
	p("- Updated: %d, inserted: %d, restored: %d, unchanged: %d, deleted: %d\n", d.Updated, d.Inserted, d.Restored, d.Unchanged, d.Deleted)
	p("- %s: %d, %s: %d\n", codeDeleteNotLoaded, d.DeleteNotLoaded, codeDeleteAlreadyDeleted, d.DeleteAlreadyDeleted)
	p("- Conflicts kept: %d, overwritten: %d (included in updates and deletions)\n", d.ConflictsKept, d.ConflictsOverwritten)
	p("- %s: %d, deletion gaps: %d\n", codeMaybeDeleted, d.MaybeDeleted, len(d.DeletionGaps))
	for _, gap := range d.DeletionGaps {
		p("  - %s: %s (%s)", gap.Object, codeDeletionsIncomplete, gap.Reason)
		if gap.AvailableFrom != "" {
			p(", available from %s", gap.AvailableFrom)
		}
		p("\n")
	}
	if len(d.Conflicts) > 0 {
		p("\n| Object | Source ID | Target ID | Edited at | Fields | Outcome | File |\n| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, c := range d.Conflicts {
			p("| %s | %s | %s | %s | %s | %s | %s |\n", c.Object, c.SourceID, c.TargetID, c.EditedAt, strings.Join(c.Fields, ", "), c.Code, c.File)
		}
	}
}

// renderWarnings writes the warning lines and returns how many it wrote.
func renderWarnings(b *strings.Builder, r Report) int {
	n := 0
	p := func(format string, a ...any) { n++; fmt.Fprintf(b, format, a...) }
	if r.SourceOrg == "unknown" {
		p("- The source org is unknown, so loaded IDs are mapped under \"unknown\". Give --source-org to name it.\n")
	}
	for _, code := range sortedKeys(r.Users.Codes) {
		p("- Users: %d × %s: %s\n", r.Users.Codes[code], code, message(code))
	}
	for _, o := range r.Objects {
		name := o.Object + " (" + passName(o) + ")"
		if len(o.IgnoredColumns) > 0 {
			p("- %s: computed-value-dropped: %s Columns: %s.\n", name, message("computed-value-dropped"), strings.Join(o.IgnoredColumns, ", "))
		}
		if o.PrefixNotAdopted != "" {
			p("- %s: prefix-not-adopted (%s): %s\n", name, o.PrefixNotAdopted, message(codePrefixNotAdopted))
		}
		for _, reason := range sortedKeys(o.Remapped) {
			p("- %s: %d × id-remapped (%s): %s%s\n", name, o.Remapped[reason], reason, message(codeIDRemapped), rowsNote(o.FirstRows[codeIDRemapped+":"+reason]))
		}
		for _, f := range sortedKeys(o.Unresolved) {
			effect := "The field was left empty."
			if auditFieldsSubstituted[f] {
				effect = "The value was substituted with the acting user; the acting user did not create or change the record."
			}
			p("- %s: %d × reference-unresolved on %s: %s %s%s\n", name, o.Unresolved[f], f, message(codeUnresolved), effect, rowsNote(o.FirstRows[codeUnresolved+":"+f]))
		}
		for _, code := range sortedKeys(o.Warnings) {
			if code == codePrefixNotAdopted {
				continue
			}
			p("- %s: %d × %s: %s%s\n", name, o.Warnings[code], code, message(code), rowsNote(o.FirstRows[code]))
			if code == codeDiffers {
				for _, key := range sortedKeys(o.FirstRows) {
					if field, ok := strings.CutPrefix(key, code+":"); ok {
						p("  - %s.%s%s\n", o.Object, field, rowsNote(o.FirstRows[key]))
					}
				}
			}
		}
		for _, code := range sortedKeys(o.Skipped) {
			if !blockerSkips[code] && code != codeNotLoaded {
				p("- %s: %d rows skipped, %s: %s\n", name, o.Skipped[code], code, message(code))
			}
		}
	}
	return n
}

func passName(o ObjectCounts) string { return fmt.Sprintf("%s, pass %d", o.Phase, o.Pass) }

func rowsNote(rows []int64) string {
	if len(rows) == 0 {
		return ""
	}
	s := make([]string, len(rows))
	for i, r := range rows {
		s[i] = fmt.Sprint(r)
	}
	return " First rows: " + strings.Join(s, ", ") + "."
}

func countCell(m map[string]int64) string {
	var parts []string
	for _, k := range sortedKeys(m) {
		parts = append(parts, fmt.Sprintf("%d %s", m[k], k))
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, ", ")
}

func joinCounts(m map[string]int) string {
	keys := sortedKeys(m)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%d %s", m[k], k)
	}
	return strings.Join(parts, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
