package formula

const (
	CodeSyntax     = "syntax"
	CodeTooComplex = "too-complex"
)

type Problem struct {
	Code, Message string
	Pos           Pos
	Formula       string // Object.Field containing Pos, or empty for the root formula.
}

const (
	CodeUnknownField         = "unknown-field"
	CodeUnknownFunction      = "unknown-function"
	CodeUnsupportedFunction  = "unsupported-function"
	CodeUnsupportedFieldType = "unsupported-field-type"
	CodeWrongArgCount        = "wrong-arg-count"
	CodeWrongArgType         = "wrong-arg-type"
	CodeReturnType           = "return-type"
	CodePicklistUsage        = "picklist-usage"
	CodeCycle                = "cycle"
	CodeTooLong              = "too-long"
	CodeTooBig               = "too-big"
	CodeTooManyRelationships = "too-many-relationships"
	CodeCurrencyCrossObject  = "currency-cross-object"
)

func (p *Problem) Error() string { return p.Code + ": " + p.Message }
