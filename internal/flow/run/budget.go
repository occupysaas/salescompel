package run

// All active frames share the call's step count and retained bytes.
type budget struct {
	steps int64
	bytes int
}

func (r *runner) ensureBudget() {
	if r.budget == nil {
		r.budget = &budget{}
	}
}
