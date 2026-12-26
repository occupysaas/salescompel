package metadeploy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// Rows stored before Plan 104 (spec "Rows stored before this plan", D104-08,
// D104-30, Plan 104 Task 10). StoredApplier kept Named and External
// Credentials as raw bytes in metadata_components, a legacy one with its
// password, and permission set and profile remainders kept principal access
// entries. The metadata worker converts every tenant when it starts, and
// import load converts its own tenant before it deploys. The conversion is
// idempotent: a second run changes no row.
//
// Nothing here logs or returns a password: a component is named by its type
// and name only, never by the parser's text or its bytes, and an error is
// one of the database or of this code, never a value.

// ConvertStoredCredentials converts every tenant, one transaction each. A
// tenant that fails is tried once more after the others, then logged and
// left for the next start, so the worker still starts. It returns an error
// only when the tenants can't be listed or ctx ends. logf nil logs with the
// standard logger, as the worker does.
func ConvertStoredCredentials(ctx context.Context, pool *pgxpool.Pool, keys *credkeys.Ring, logf func(format string, args ...any)) error {
	if logf == nil {
		logf = log.Printf
	}
	rows, err := pool.Query(ctx, `select id from public.tenants order by id COLLATE "C"`)
	if err != nil {
		return err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var failed []string
	for _, tenant := range tenants {
		if err := convertIfNeeded(ctx, pool, keys, tenant, logf); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed = append(failed, tenant)
		}
	}
	for _, tenant := range failed {
		if err := convertIfNeeded(ctx, pool, keys, tenant, logf); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			logf("credential conversion of tenant %s failed, retried at the next start: %v", tenant, err)
		}
	}
	return nil
}

// ConvertTenantCredentials converts one tenant, when it holds anything to
// convert; import load converts the tenant it loads, and fails when this
// does.
func ConvertTenantCredentials(ctx context.Context, pool *pgxpool.Pool, keys *credkeys.Ring, tenant string, logf func(format string, args ...any)) error {
	if err := convertIfNeeded(ctx, pool, keys, tenant, logf); err != nil {
		return fmt.Errorf("credential conversion of tenant %s: %w", tenant, err)
	}
	return nil
}

func convertIfNeeded(ctx context.Context, pool *pgxpool.Pool, keys *credkeys.Ring, tenant string, logf func(format string, args ...any)) error {
	needed, zips, err := conversionNeeded(ctx, pool, tenant)
	if err != nil || !needed {
		return err
	}
	return convertTenant(ctx, pool, keys, tenant, zips, logf)
}

// conversionNeeded reports, without a lock, a tenant that may hold
// something to convert, so a tenant with nothing takes no owner lock, and
// lists the retrieve jobs whose zip holds a secret (secretZips). Zips are
// read here only, never under the locks; a finished job's zip doesn't
// change. The conversion reads the stored rows again under its locks.
func conversionNeeded(ctx context.Context, pool *pgxpool.Pool, tenant string) (bool, []string, error) {
	var needed bool
	var zips []string
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select exists(select from sc_setup.metadata_components where tenant_id=$1 and type in ('NamedCredential','ExternalCredential'))
 or exists(select from sc_setup.metadata_remainders where tenant_id=$1 and type in ('PermissionSet','Profile') and strpos(xml,$2)>0)`,
			tenant, accessTag).Scan(&needed); err != nil {
			return err
		}
		var err error
		zips, err = secretZips(ctx, tx, tenant)
		return err
	})
	if err != nil {
		return false, nil, err
	}
	return needed || len(zips) > 0, zips, nil
}

// conversion is what one tenant's run found and did.
type conversion struct {
	tenant string
	keys   *credkeys.Ring
	// kept are components left as stored, with their secrets emptied:
	// refused, or naming an External Credential that isn't in the table.
	kept []string
	// unreadable are components whose bytes don't parse; they are dropped.
	unreadable []string
	// unkeepable are components that emptying their secrets would make
	// convert to something else (keepOrDrop); they are dropped.
	unkeepable []string
	// failed are components whose conversion was refused for their row (a
	// refusal or a data error, rowRefused); it was rolled back, and the
	// component is kept as a refused one is.
	failed []string
	// left are permission set and profile remainders that failed or can't
	// be read; they stay as they are and hold no credential secret.
	left []string
	// noKey are legacy credentials written to the tables without their
	// password, which stays in the stored bytes until a key is set.
	noKey []string
	// skipped are stored rows not converted because a row of the same name
	// in another case was; without a key one may still hold a password.
	skipped []string
	// dropped are access entries without an External Credential in the
	// table, a principal or a permission set.
	dropped []string
	// applied are access entries that changed an access row, with the
	// value written.
	applied []string
	// changed is set by a change finishCredential doesn't count: the setup
	// revision is bumped once at the end.
	changed bool
}

// convertTenant converts one tenant in one transaction. It takes the locks
// of metadata.OwnerTx (739102, then the revision row) and then the
// credential lock (35104), the order a deploy takes them in, and no other
// lock before these. zips are the retrieve jobs conversionNeeded found. The
// warning is logged after the commit.
func convertTenant(ctx context.Context, pool *pgxpool.Pool, keys *credkeys.Ring, tenant string, zips []string, logf func(format string, args ...any)) error {
	if logf == nil {
		logf = log.Printf
	}
	var cv *conversion
	err := metadata.OwnerTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		cv = &conversion{tenant: tenant, keys: keys}
		if err := credentials.Lock(ctx, tx, tenant); err != nil {
			return err
		}
		// External Credentials first: a SecuredEndpoint Named Credential
		// needs its row.
		for _, kind := range []string{"ExternalCredential", "NamedCredential"} {
			if err := cv.components(ctx, tx, kind); err != nil {
				return err
			}
		}
		if err := cv.remainders(ctx, tx); err != nil {
			return err
		}
		if err := cv.clearZips(ctx, tx, zips); err != nil {
			return err
		}
		if cv.changed {
			return bumpSetupRevision(ctx, tx, tenant)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if line := cv.warning(); line != "" {
		logf("%s", line)
	}
	return nil
}

// warning is the tenant's one log line, or "". It names components and
// entries only.
func (cv *conversion) warning() string {
	var parts []string
	for _, p := range []struct {
		text  string
		names []string
	}{
		{"kept as stored without its secrets, not converted (enter them again)", cv.kept},
		{"dropped, could not be read", cv.unreadable},
		{"dropped, emptying its secrets would change what it converts to (deploy it again)", cv.unkeepable},
		{"not converted, kept without its secrets (enter them again)", cv.failed},
		{"not converted, left as it is", cv.left},
		{"converted without the stored password, which stays until " + credkeys.EnvKeys + " is set and the conversion runs again", cv.noKey},
		{"skipped, same name in another case, its stored password stays until a run with a key drops it", cv.skipped},
		{"principal access entries dropped", cv.dropped},
		{"principal access applied", cv.applied},
	} {
		if len(p.names) > 0 {
			parts = append(parts, p.text+": "+strings.Join(p.names, ", "))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("credential conversion: tenant %s: %s", cv.tenant, strings.Join(parts, "; "))
}

// attempt runs fn in a savepoint of tx. When fn is refused for its row
// (rowRefused), the savepoint and what fn noted in cv are rolled back and
// attempt returns false with no error, so the run goes on without that row
// and the caller keeps it without its secrets. Any other error (a lock
// wait, a key or seal error, a database error that isn't about the data,
// ctx) says nothing about the row: it fails the run, which empties nothing,
// and the tenant is tried again.
func (cv *conversion) attempt(ctx context.Context, tx pgx.Tx, fn func(tx pgx.Tx) error) (bool, error) {
	saved := *cv
	err := pgx.BeginFunc(ctx, tx, fn)
	if err == nil {
		return true, nil
	}
	if ctx.Err() != nil || !rowRefused(err) {
		return false, err
	}
	*cv = saved
	return false, nil
}

// rowRefused reports an error about the row itself: a refusal of the
// credentials package (a *credentials.Refusal or ErrSecretOwner), or a
// database error of SQLSTATE class 22 (data exception) or 23 (integrity
// constraint violation).
func rowRefused(err error) bool {
	var refusal *credentials.Refusal
	if errors.As(err, &refusal) || errors.Is(err, credentials.ErrSecretOwner) {
		return true
	}
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return false
	}
	return strings.HasPrefix(pg.Code, "22") || strings.HasPrefix(pg.Code, "23")
}

// storedRow is a metadata_components row.
type storedRow struct {
	name, path, user string
	content          []byte
}

func (cv *conversion) components(ctx context.Context, tx pgx.Tx, kind string) error {
	rows, err := tx.Query(ctx, `select full_name,path,content,modified_by from sc_setup.metadata_components where tenant_id=$1 and type=$2 order by full_name COLLATE "C"`, cv.tenant, kind)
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
	// converted holds the lower-cased names written to the tables in this
	// run. A later row stored under the same name in another case is
	// skipped: with a key the first one's conversion dropped it
	// (dropStoredCredential); without one it would rename the table row on
	// every run. The value is set when the first one was written without its
	// password: the stored rows stay, and a skipped one is named.
	converted := map[string]bool{}
	for _, s := range stored {
		key := strings.ToLower(s.name)
		label := kind + " " + strconv.Quote(s.name)
		if stays, ok := converted[key]; ok {
			if stays {
				cv.skipped = append(cv.skipped, label)
			}
			continue
		}
		noKey := len(cv.noKey)
		var done bool
		ok, err := cv.attempt(ctx, tx, func(tx pgx.Tx) (err error) {
			done, err = cv.component(ctx, tx, kind, s, label)
			return err
		})
		if err != nil {
			return err
		}
		if !ok {
			// Refused for its row and rolled back: kept with its secrets
			// emptied, or dropped (keepOrDrop), decided as the first attempt
			// did for a file the parser refuses.
			n, err := mdapi.ParseTree(s.path, s.content)
			if err != nil {
				return fmt.Errorf("%s could not be converted or read", label)
			}
			if err := cv.keepOrDrop(ctx, tx, kind, s, n, label, refusedFile(kind, s.name, n), &cv.failed); err != nil {
				return err
			}
			continue
		}
		if done {
			converted[key] = len(cv.noKey) > noKey
		}
	}
	return nil
}

// component converts one stored row as the deploy steps write a deployed
// file (namedCredential, externalCredential). done reports a row written
// to the tables.
func (cv *conversion) component(ctx context.Context, tx pgx.Tx, kind string, s storedRow, label string) (done bool, err error) {
	n, err := mdapi.ParseTree(s.path, s.content)
	if err != nil {
		// Bytes that can't be read can be neither converted nor stripped,
		// and may hold a password: the row goes.
		tag, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", cv.tenant, kind, s.name)
		if err != nil {
			return false, err
		}
		cv.changed = cv.changed || tag.RowsAffected() > 0
		cv.unreadable = append(cv.unreadable, label)
		return false, nil
	}
	c := mdapi.Component{Type: kind, FullName: s.name, FileName: s.path, Node: n}
	if kind == "ExternalCredential" {
		ec, stripped, err := credentials.ParseExternalCredential(s.name, n)
		if err != nil {
			return false, cv.keepOrDrop(ctx, tx, kind, s, n, label, true, &cv.kept)
		}
		r, err := credentials.SaveExternal(ctx, tx, cv.tenant, ec)
		if err != nil {
			return false, err
		}
		_, _, err = finishCredential(ctx, tx, cv.tenant, c, remainderText(stripped), r)
		return err == nil, err
	}
	nc, secrets, stripped, err := credentials.ParseNamedCredential(s.name, n)
	if err != nil {
		return false, cv.keepOrDrop(ctx, tx, kind, s, n, label, true, &cv.kept)
	}
	external := ""
	if nc.Kind == credentials.SecuredEndpoint {
		e, err := credentials.LoadExternal(ctx, tx, cv.tenant, nc.ExternalCredential)
		if err != nil {
			return false, err
		}
		if e == nil {
			return false, cv.keepOrDrop(ctx, tx, kind, s, n, label, false, &cv.kept)
		}
		external = e.ID
	}
	xml := remainderText(stripped)
	if len(secrets) > 0 && cv.keys == nil {
		// No key: the tables fill without the password (an existing secret
		// is kept) and the stored row keeps it until a run with a key.
		r, err := credentials.SaveNamed(ctx, tx, credentials.NamedInput{Tenant: cv.tenant, User: s.user, Credential: nc, ExternalID: external})
		if err != nil {
			return false, err
		}
		written, err := writeRemainder(ctx, tx, cv.tenant, c, xml)
		if err != nil {
			return false, err
		}
		cv.changed = cv.changed || r.Changed || written
		cv.noKey = append(cv.noKey, label)
		return true, nil
	}
	r, err := credentials.SaveNamed(ctx, tx, credentials.NamedInput{Tenant: cv.tenant, User: s.user, Credential: nc, ExternalID: external, Secrets: secrets, Keys: cv.keys})
	if err != nil {
		return false, err
	}
	_, _, err = finishCredential(ctx, tx, cv.tenant, c, xml, r)
	return err == nil, err
}

// keepOrDrop keeps a component that is not converted with its secrets
// emptied (blank) and names it in list, unless a later run would convert
// the emptied file into something it was not: the parser accepts it and
// either it was refused (emptying took away what refused it) or emptying
// changed a value that is not a secret element, such as a URL in a header
// (credentials.BlanksValues). Such a row is dropped and named instead, as
// an unreadable one is.
func (cv *conversion) keepOrDrop(ctx context.Context, tx pgx.Tx, kind string, s storedRow, n *mdapi.Node, label string, refused bool, list *[]string) error {
	blanked, err := mdapi.ParseTree(s.path, credentials.BlankSecrets(n).Marshal())
	unreadable := err != nil
	if unreadable || (!refusedFile(kind, s.name, blanked) && (refused || credentials.BlanksValues(n))) {
		// An emptied copy that can't be read would be dropped as unreadable
		// by the next run: it goes now, named so.
		tag, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and full_name=$3", cv.tenant, kind, s.name)
		if err != nil {
			return err
		}
		cv.changed = cv.changed || tag.RowsAffected() > 0
		if unreadable {
			cv.unreadable = append(cv.unreadable, label)
		} else {
			cv.unkeepable = append(cv.unkeepable, label)
		}
		return nil
	}
	*list = append(*list, label)
	return cv.blank(ctx, tx, kind, s, n)
}

// refusedFile reports a parsed file that the parser of its type refuses.
func refusedFile(kind, name string, n *mdapi.Node) bool {
	if kind == "ExternalCredential" {
		_, _, err := credentials.ParseExternalCredential(name, n)
		return err != nil
	}
	_, _, _, err := credentials.ParseNamedCredential(name, n)
	return err != nil
}

// blank stores n with its secret elements and URL secrets emptied
// (credentials.BlankSecrets) when that differs from the stored bytes, so an
// XML comment goes as well. The elements are emptied, not removed, so a
// refused file mostly stays refused by the same element; keepOrDrop drops
// one that would not. A second run finds the same bytes and changes nothing.
func (cv *conversion) blank(ctx context.Context, tx pgx.Tx, kind string, s storedRow, n *mdapi.Node) error {
	raw := credentials.BlankSecrets(n).Marshal()
	if bytes.Equal(raw, s.content) {
		return nil
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	tag, err := tx.Exec(ctx, "update sc_setup.metadata_components set content=$4,sha256=$5 where tenant_id=$1 and type=$2 and full_name=$3",
		cv.tenant, kind, s.name, raw, digest)
	if err != nil {
		return err
	}
	cv.changed = cv.changed || tag.RowsAffected() > 0
	return nil
}

// writeRemainder stores the stripped remainder as finishCredential does,
// without dropping the stored component.
func writeRemainder(ctx context.Context, tx pgx.Tx, tenant string, c mdapi.Component, xml string) (bool, error) {
	var tag pgconn.CommandTag
	var err error
	if xml == "" {
		tag, err = tx.Exec(ctx, "delete from sc_setup.metadata_remainders where tenant_id=$1 and type=$2 and full_name=$3", tenant, c.Type, c.FullName)
	} else {
		tag, err = tx.Exec(ctx, `insert into sc_setup.metadata_remainders values($1,$2,$3,$4) on conflict(tenant_id,type,full_name) do update set xml=excluded.xml where metadata_remainders.xml<>excluded.xml`, tenant, c.Type, c.FullName, xml)
	}
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
