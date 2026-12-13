package formula

const (
	CodeSyntax     = "syntax"
	CodeTooComplex = "too-complex"
)

type Problem struct {
	Code, Message string
	Pos           Pos
}
