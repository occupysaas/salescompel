package bulk

import (
	"context"
	"errors"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Records is the record service as the bulk code sees it. Task 3 needs only
// Describe, for job validation; Task 6 adds the write and query methods.
type Records interface {
	// Describe returns object as p may see it: the record service's describe,
	// with p's object and field access folded into the Createable,
	// Updateable and Deletable flags and the field list. An object that does
	// not exist, or that p may not see, returns an error wrapping
	// ErrUnknownObject.
	Describe(ctx context.Context, p policy.Principal, object string) (metadata.Object, error)
}

// ErrUnknownObject marks a Describe of an object p cannot see.
var ErrUnknownObject = errors.New("bulk: unknown object")
