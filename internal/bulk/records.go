package bulk

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Records is the record service as the bulk code sees it.
type Records interface {
	// Within runs fn in one tenant transaction acting as p (rebuilt from the
	// job's creator by the platform: user id, or role). bind wraps any
	// transaction, including a savepoint, in record operations. A creator
	// who has been deactivated returns ErrInactiveCreator.
	Within(ctx context.Context, p policy.Principal, fn func(tx pgx.Tx, bind func(pgx.Tx) RecordOps) error) error
	// Snapshot is Within for reads: one transaction begun REPEATABLE READ
	// READ ONLY, so everything fn reads comes from one snapshot. Writes go
	// in separate transactions.
	Snapshot(ctx context.Context, p policy.Principal, fn func(ops RecordOps) error) error
	// Describe returns object as p may see it: the record service's describe,
	// with p's object and field access folded into the Createable,
	// Updateable and Deletable flags and the field list. An object that does
	// not exist, or that p may not see, returns an error wrapping
	// ErrUnknownObject; an inactive creator ErrInactiveCreator.
	Describe(ctx context.Context, p policy.Principal, object string) (metadata.Object, error)
}

// RecordOps are the record writes and reads one job row or query runs. An
// error the caller caused is a *contract.APIError below 500.
type RecordOps interface {
	EndChunk(ctx context.Context) error
	Create(ctx context.Context, object string, data map[string]any) (string, error)
	Update(ctx context.Context, object, id string, data map[string]any) error
	Delete(ctx context.Context, object, id string) error
	UpsertBy(ctx context.Context, object, field, value string, data map[string]any) (string, bool, error)
	HardDelete(ctx context.Context, object, id string) error // Delete then EmptyRecycleBin([id])
	// QueryEach runs soql as a Bulk query job does: the REST engine with no
	// locator cap, rows streamed to fn in batches of up to batch rows, in the
	// query's order, as export cells (QueryHeader, QueryCells). fn is called
	// once first with the header and no rows. all is queryAll.
	QueryEach(ctx context.Context, soql string, all bool, batch int, fn func(header []string, rows [][]string) error) error
}

// ErrUnknownObject marks a Describe of an object p cannot see.
var ErrUnknownObject = errors.New("bulk: unknown object")

// ErrInactiveCreator marks a job whose creating user is no longer active.
var ErrInactiveCreator = errors.New("bulk: the job's creator is inactive")

// creatorPrincipal rebuilds the principal a job was created under: the user
// for a user session, the role for a provisioned role token. Its access is
// resolved by the platform, as for a request.
func creatorPrincipal(j Job) policy.Principal {
	if j.CreatorRole != "" {
		return policy.Principal{Tenant: j.Tenant, Role: j.CreatorRole}
	}
	return policy.Principal{Tenant: j.Tenant, User: j.CreatedByID}
}
