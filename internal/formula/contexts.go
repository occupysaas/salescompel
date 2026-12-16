package formula

import "slices"

// funcContexts lists the contexts that accept a function. A function absent
// from it is accepted in every context.
var funcContexts = map[string][]Context{
	"REGEX":   {ContextValidation, ContextDefault},
	"IMAGE":   {ContextField},
	"VLOOKUP": {ContextValidation},
}

var contextNames = map[Context]string{
	ContextField:      "formula fields",
	ContextValidation: "validation rules",
	ContextDefault:    "default values",
}

// availableIn reports whether the function name may be called in ctx.
func availableIn(name string, ctx Context) bool {
	allowed, listed := funcContexts[name]
	return !listed || slices.Contains(allowed, ctx)
}

// contextMessage is the refusal of a function called outside its contexts.
func contextMessage(name string, ctx Context) string {
	return name + " is not available in " + contextNames[ctx]
}
