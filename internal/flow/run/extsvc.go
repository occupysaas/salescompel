package run

// serviceUnavailable faults an External Service action. Only the segment
// driver may send a callout; until it runs these actions (Plan 105), every
// path that reaches one is outside it.
func (r *runner) serviceUnavailable(g group) {
	for _, i := range g.members {
		if i.done() {
			continue
		}
		r.fault(g.node, i, "CALLOUT_NOT_AVAILABLE_HERE", "An External Service action can't run here.")
	}
}
