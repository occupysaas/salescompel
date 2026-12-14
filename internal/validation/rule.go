// Package validation stores and compiles tenant validation rules.
package validation

import (
	"salescompel/internal/formula"
	"time"
)

type Rule struct {
	Object, Name, Description, Formula, Message, DisplayField string
	Active                                                    bool
	ModifiedBy                                                string
	ModifiedAt                                                time.Time
}

func (r Rule) FullName() string { return r.Object + "." + r.Name }

type Compiled struct {
	Rule    Rule
	Checked *formula.Checked
}
