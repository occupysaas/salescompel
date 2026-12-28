package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/credentials"
	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/openapi"
)

// Rows stored before Plan 105 (spec "Data", D105-13, D105-16, Plan 105 Task
// 14). StoredApplier kept External Service registrations as raw bytes in
// metadata_components. The metadata worker converts every tenant when it
// starts, after the credentials (a registration names a Named Credential),
// and import load converts its own tenant before it deploys.
//
// A stored registration becomes a row through extsvc.Store, and its stored
// row goes, when its file parses, its Named Credential is in the table, its
// schema converts and models with no blocker, no registration of its name is
// in the table, and the count limits hold with the rows in the table and
// those this run converted before it. No update rule applies: nothing in the
// table is replaced. Anything else stays stored, never dropped, and is named
// in the tenant's log line by its type, its name and its codes and JSON
// pointers alone, never a value of the document or of the file; the dry run
// of its file reports the same refusal. A second run changes nothing.

// maxLeftCodes is the most codes the log line lists for one registration.
const maxLeftCodes = 10

// ConvertStoredExternalServices converts every tenant, one transaction each.
// A tenant that fails is tried once more after the others, then logged and
// left for the next start, so the worker still starts. It returns an error
// only when the tenants can't be listed or ctx ends. logf nil logs with the
// standard logger, as the worker does.
func ConvertStoredExternalServices(ctx context.Context, pool *pgxpool.Pool, logf func(format string, args ...any)) error {
	rows, err := pool.Query(ctx, `select id from public.tenants order by id COLLATE "C"`)
	if err != nil {
		return err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	return convertStoredServices(ctx, pool, tenants, logf)
}

// convertStoredServices is ConvertStoredExternalServices on tenants.
func convertStoredServices(ctx context.Context, pool *pgxpool.Pool, tenants []string, logf func(format string, args ...any)) error {
	if logf == nil {
		logf = log.Printf
	}
	var failed []string
	for _, tenant := range tenants {
		if err := convertServicesIfNeeded(ctx, pool, tenant, logf); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed = append(failed, tenant)
		}
	}
	for _, tenant := range failed {
		if err := convertServicesIfNeeded(ctx, pool, tenant, logf); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			logf("external service conversion of tenant %s failed, retried at the next start: %s", tenant, serviceErrorText(err))
		}
	}
	return nil
}

// ConvertTenantExternalServices converts one tenant, when it holds a stored
// registration; import load converts the tenant it loads, and fails when
// this does.
func ConvertTenantExternalServices(ctx context.Context, pool *pgxpool.Pool, tenant string, logf func(format string, args ...any)) error {
	if err := convertServicesIfNeeded(ctx, pool, tenant, logf); err != nil {
		return fmt.Errorf("external service conversion of tenant %s: %w", tenant, err)
	}
	return nil
}

// serviceErrorText names a failed run's error: a database error by its
// SQLSTATE alone, anything else (a lock wait, ctx) by its text.
func serviceErrorText(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return "SQLSTATE " + pg.Code
	}
	return err.Error()
}

// errServicePanic is a run that panicked: its transaction is rolled back
// and the panic's value, which may hold a value of a document, is not logged.
var errServicePanic = errors.New("the conversion stopped on an internal error")

// convertServiceFn is convertService; tests replace it.
var convertServiceFn = convertService

// convertServicesIfNeeded converts tenant when it holds a stored
// registration. A panic fails the tenant's run, as a panic in a validator
// fails its job (worker.go), so one stored document can't stop the worker
// from starting.
func convertServicesIfNeeded(ctx context.Context, pool *pgxpool.Pool, tenant string, logf func(format string, args ...any)) (err error) {
	defer func() {
		if recover() != nil {
			err = errServicePanic
		}
	}()
	needed, err := servicesStored(ctx, pool, tenant)
	if err != nil || !needed {
		return err
	}
	return convertServicesTenant(ctx, pool, tenant, logf)
}

// servicesStored reports, without a lock, a tenant that holds a stored
// registration, so a tenant with none takes no owner lock. The conversion
// reads the stored rows again under its locks.
func servicesStored(ctx context.Context, pool *pgxpool.Pool, tenant string) (bool, error) {
	var needed bool
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "select exists(select from sc_setup.metadata_components where tenant_id=$1 and type=$2)", tenant, externalServiceType).Scan(&needed)
	})
	return needed, err
}

// serviceConversion is what one tenant's run found and did.
type serviceConversion struct {
	tenant string
	// slot is the run's YAML decode slot, taken before the owner lock.
	slot *openapi.Slot
	// inTable holds the folded names of the rows in the table, those this
	// run wrote included.
	inTable map[string]bool
	// usage is what those rows count toward the limits.
	usage extsvc.Usage
	// left are the registrations left as stored, each with its codes.
	left []string
	// changed is set once a row was written; both revisions are bumped once
	// at the end.
	changed bool
}

// convertServicesTenant converts one tenant in one transaction. It takes the
// locks of metadata.OwnerTx (739102, then the revision row) and then the
// credential lock (35104), the order a deploy and the credential conversion
// take them in, so the Named Credential it finds stays while it writes. The
// log line is written after the commit.
//
// Every records transaction of every tenant waits for the catalog lock
// 739102 while this run holds it, so the run takes its YAML decode slot
// before the lock and holds it to the end (openapi.Slot): no decode under
// the lock waits for a slot that Setup requests or deploys hold.
func convertServicesTenant(ctx context.Context, pool *pgxpool.Pool, tenant string, logf func(format string, args ...any)) error {
	if logf == nil {
		logf = log.Printf
	}
	slot, err := openapi.TakeSlot(ctx)
	if err != nil {
		return err
	}
	defer slot.Release()
	var sv *serviceConversion
	err = metadata.OwnerTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		sv = &serviceConversion{tenant: tenant, slot: slot, inTable: map[string]bool{}}
		if err := credentials.Lock(ctx, tx, tenant); err != nil {
			return err
		}
		usages, err := extsvc.Usages(ctx, tx, tenant)
		if err != nil {
			return err
		}
		for key, u := range usages {
			sv.inTable[key] = true
			sv.usage = sv.usage.Plus(u)
		}
		rows, err := tx.Query(ctx, `select full_name,path,content,modified_by from sc_setup.metadata_components where tenant_id=$1 and type=$2 order by full_name COLLATE "C"`,
			tenant, externalServiceType)
		if err != nil {
			return err
		}
		stored, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (storedRow, error) {
			var s storedRow
			err := r.Scan(&s.name, &s.path, &s.content, &s.user)
			return s, err
		})
		if err != nil {
			return err
		}
		for _, s := range stored {
			if err := sv.component(ctx, tx, s); err != nil {
				return err
			}
		}
		if !sv.changed {
			return nil
		}
		if err := metadata.BumpRevisionTx(ctx, tx, tenant); err != nil {
			return err
		}
		return bumpSetupRevision(ctx, tx, tenant)
	})
	if err != nil {
		return err
	}
	if len(sv.left) > 0 {
		logf("external service conversion: tenant %s: not converted, left as stored: %s", tenant, strings.Join(sv.left, ", "))
	}
	return nil
}

// leave names s as left stored, with codes.
func (sv *serviceConversion) leave(s storedRow, codes ...string) {
	text := strings.Join(codes[:min(len(codes), maxLeftCodes)], "; ")
	if n := len(codes) - maxLeftCodes; n > 0 {
		text += fmt.Sprintf("; and %d more", n)
	}
	sv.left = append(sv.left, externalServiceType+" "+strconv.Quote(s.name)+" ("+text+")")
}

// component converts one stored registration, or leaves it stored and names
// it. An error is one that is not about the row; it fails the run.
func (sv *serviceConversion) component(ctx context.Context, tx pgx.Tx, s storedRow) error {
	n, err := mdapi.ParseTree(s.path, s.content)
	if err != nil {
		sv.leave(s, "the file could not be read")
		return nil
	}
	md, err := extsvc.ParseMetadata(s.name, n)
	if err != nil {
		var me *extsvc.MetadataError
		if errors.As(err, &me) && me.Field != "" {
			sv.leave(s, "field "+me.Field)
		} else {
			sv.leave(s, "the file is refused")
		}
		return nil
	}
	key := extsvc.FoldName(md.Name)
	if sv.inTable[key] {
		sv.leave(s, "a registration of this name is in the table")
		return nil
	}
	// As the credential conversion keeps a Named Credential whose External
	// Credential is not in the table, a registration whose Named Credential
	// is not stays stored, and a later run converts it once it is.
	known, err := credentials.NamedExists(ctx, tx, sv.tenant, md.NamedCredential)
	if err != nil {
		return err
	}
	if !known {
		sv.leave(s, "field namedCredential: not found")
		return nil
	}
	sc, fault := convertServiceFn(md, sv.slot)
	if fault != nil {
		sv.leave(s, fault.codes...)
		return nil
	}
	usage := sc.model.Usage()
	if err := externalServiceLimits.Check(sv.usage.Plus(usage)); err != nil {
		// A *extsvc.LimitError: numbers only.
		sv.leave(s, "limit: "+err.Error())
		return nil
	}
	w := serviceWrite(sv.tenant, storedUser(s.user), md, sc)
	err = pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		if _, err := extsvc.Store(ctx, tx, w); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", sv.tenant, externalServiceType, s.name)
		return err
	})
	if err != nil {
		// A data error of the row is rolled back to the savepoint and the
		// row stays stored; any other error fails the run.
		var pg *pgconn.PgError
		if ctx.Err() == nil && rowRefused(err) && errors.As(err, &pg) {
			sv.leave(s, "SQLSTATE "+pg.Code)
			return nil
		}
		return err
	}
	sv.changed = true
	sv.inTable[key] = true
	sv.usage = sv.usage.Plus(usage)
	return nil
}

// maxUserID is the width of the registration's created_by and changed_by.
const maxUserID = 18

// storedUser is the stored row's modified_by as the registration's author
// when the column holds it, else "" (NULL).
func storedUser(user string) string {
	if len(user) > maxUserID {
		return ""
	}
	return user
}
