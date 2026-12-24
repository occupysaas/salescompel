package cutover

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// quote makes s one word of a POSIX shell command.
func quote(s string) string {
	if plainArg.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// commands are the commands of the real cutover: three for the full copy, then
// three during the freeze.
func commands(source []string, acceptBlockers bool) []string {
	if len(source) == 0 {
		source = []string{"--sf-org", "YOUR_ORG_ALIAS"}
	}
	var from strings.Builder
	for _, a := range source {
		from.WriteString(" " + quote(a))
	}
	accept := ""
	if acceptBlockers {
		accept = " --accept-blockers"
	}
	return []string{
		"salescompel extract" + from.String() + " --out ./full",
		"salescompel import dry-run --tenant YOUR_TENANT --out ./dry-run ./full",
		"salescompel import load --tenant YOUR_TENANT" + accept + " --out ./load ./full",
		"salescompel extract" + from.String() + " --since ./full --out ./delta",
		"salescompel import load --tenant YOUR_TENANT" + accept + " --out ./delta-load ./delta",
		"salescompel import reconcile --tenant YOUR_TENANT --base ./full --out ./reconcile ./delta",
	}
}

func duration(seconds float64) string {
	d := time.Duration(seconds * float64(time.Second))
	if d >= time.Second {
		return d.Round(time.Second).String()
	}
	return d.Round(time.Millisecond).String()
}

func table[N int | int64](b *strings.Builder, title, empty string, counts map[string]N) {
	fmt.Fprintf(b, "\n### %s\n\n", title)
	if len(counts) == 0 {
		b.WriteString(empty + "\n")
		return
	}
	b.WriteString("| Code | Count |\n| --- | ---: |\n")
	for _, code := range slices.Sorted(maps.Keys(counts)) {
		fmt.Fprintf(b, "| `%s` | %d |\n", code, counts[code])
	}
}

func (r Report) step(name string) Step {
	for _, s := range r.Steps {
		if s.Name == name {
			return s
		}
	}
	return Step{Name: name, State: NotRun}
}

// ran reports whether every named step finished.
func (r Report) ran(names ...string) bool {
	return !slices.ContainsFunc(names, func(n string) bool { return !r.step(n).finished() })
}

// WriteMarkdown writes the report with the cutover checklist.
func (r Report) WriteMarkdown(w io.Writer) error {
	var b strings.Builder
	result := map[int]string{0: "The rehearsal ran to the end without losses or differences.",
		1: "The rehearsal failed.", 2: "The rehearsal stopped at blockers.", 3: "The rehearsal stopped at invalid input.",
		4: "The rehearsal ran to the end, but lost rows or found differences."}[r.ExitCode()]
	if r.ExitCode() == 0 && !r.Window.Complete {
		result = "No step failed, but not every step ran."
	}
	fmt.Fprintf(&b, "# Cutover rehearsal\n\n%s\n\nStaging tenant: `%s`. Started: %s. SalesCompel %s.\n", result, r.Tenant, r.StartedAt, r.SalesCompelVersion)
	b.WriteString("\n## Freeze window\n\n")
	r.window(&b)
	b.WriteString("\n## Steps\n\n| Step | Result | Time |\n| --- | --- | ---: |\n")
	for _, s := range r.Steps {
		spent := ""
		if s.State != NotRun {
			spent = duration(s.Seconds)
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", s.Name, s.State, spent)
	}
	for _, s := range r.Steps {
		if s.Error != "" {
			fmt.Fprintf(&b, "\n`%s`: %s\n", s.Name, strings.Join(strings.Fields(s.Error), " "))
		}
	}
	for _, s := range r.Steps {
		if len(s.Objects) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n### Time per object: %s\n\n| Phase | Object | Time |\n| --- | --- | ---: |\n", s.Name)
		longest := slices.Clone(s.Objects)
		slices.SortStableFunc(longest, func(a, b ObjectTime) int { return cmp.Compare(b.Seconds, a.Seconds) })
		for _, o := range longest {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", o.Phase, o.Object, duration(o.Seconds))
		}
	}
	b.WriteString("\n## Problems\n\nEach step's own report, in the folder beside this one, has the details.\n")
	table(&b, "Blockers", "None found.", r.Blockers)
	table(&b, "Blockers in the delta", "None found.", r.DeltaBlockers)
	table(&b, "Failed rows", "None.", r.Failed)
	table(&b, "Skipped rows", "None.", r.Skipped)
	fmt.Fprintf(&b, "\nReconcile: %d unexplained and %d explained differences.\n", r.Unexplained, r.Explained)
	table(&b, "Differences", "None found.", r.Differences)
	r.checklist(&b)
	_, err := io.WriteString(w, b.String())
	return err
}

func (r Report) window(b *strings.Builder) {
	atLeast := ""
	if !r.Window.Complete {
		atLeast = "At least "
	}
	fmt.Fprintf(b, "**%s%s**, measured on this run: the delta extract, the delta load and reconcile. It is not a promise. It depends on the machine, the org and how much changed.\n", atLeast, duration(r.Window.Seconds))
	if !r.Window.Complete {
		missing := make([]string, len(r.Window.Missing))
		for i, name := range r.Window.Missing {
			missing[i] = "`" + name + "`"
		}
		fmt.Fprintf(b, "\nThis sum is incomplete: %s did not run to the end.\n", strings.Join(missing, ", "))
	}
	if r.Window.ShortDelta {
		fmt.Fprintf(b, "\nThe delta covers only %s of changes. The real one covers the time since your full copy, so expect it to take longer. For a better estimate, rehearse again with a bundle and a delta that lie days apart.\n", duration(r.Window.DeltaSpanSeconds))
	}
}

func (r Report) checklist(b *strings.Builder) {
	box := func(done bool) string {
		if done {
			return "[x]"
		}
		return "[ ]"
	}
	fmt.Fprintf(b, "\n# Cutover checklist\n\nA ticked box was shown by this rehearsal. The rest is for the real cutover.\n")
	fmt.Fprintf(b, "\n## Before the weekend\n\n- %s No blockers in the dry run\n- %s The full load finished without losses\n- [ ] The staging tenant is deleted, which frees its usernames for the real load:\n\n```sh\nsalescompel cutover cleanup --tenant %s --confirm %s\n```\n",
		box(r.ran(StepDryRun) && len(r.Blockers)+len(r.DeltaBlockers) == 0), box(r.step(StepLoad).State == Done), quote(r.Tenant), quote(r.Tenant))
	fmt.Fprintf(b, "\n- [ ] The full copy is loaded into the real tenant:\n\n```sh\n%s\n```\n", strings.Join(r.Commands[:3], "\n"))
	b.WriteString("\n## Freeze\n\n- [ ] Users know when it starts and ends\n- [ ] Integrations that write to Salesforce are stopped\n- [ ] Users can no longer change records in Salesforce\n")
	fmt.Fprintf(b, "\n## Final delta\n\n- %s The delta load was rehearsed without losses\n- %s Reconcile was rehearsed without unexplained differences\n- [ ] The delta is extracted, loaded and reconciled:\n\n```sh\n%s\n```\n",
		box(r.step(StepDeltaLoad).State == Done), box(r.ran(StepReconcile) && r.Unexplained == 0), strings.Join(r.Commands[3:], "\n"))
	b.WriteString("\n## Users\n\n- [ ] Created users are reviewed and activated\n- [ ] Users have a way to sign in\n- [ ] Email access is set, so flows can send mail\n")
	b.WriteString("\n## Clients\n\n- [ ] Integrations use the new URL and new credentials\n- [ ] One read and one write per integration are checked\n")
	b.WriteString("\n## Rollback point\n\n- [ ] The database is backed up before the full load and again before the delta load\n- [ ] Someone is named to decide, and by when, whether to go back to Salesforce\n- [ ] Salesforce stays unchanged until that time has passed\n")
}
