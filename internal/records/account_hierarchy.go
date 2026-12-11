package records

// accountTree is the account hierarchy (Plan 57): Account.ParentId must stay
// acyclic, at any depth (D57-02). An account that names itself or one of its
// descendants as its parent is refused with CIRCULAR_DEPENDENCY (D57-03).
var accountTree = hierarchy{object: "Account", table: "public.accounts", lock: "account hierarchy",
	cycle: func() error {
		return fieldProblem("CIRCULAR_DEPENDENCY", "An account can't be its own parent or the child of an account below it in the hierarchy", "ParentId")
	}}
