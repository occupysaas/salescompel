package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func history(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}) ([]Entry, error) {
	var exists bool
	if e := db.QueryRow(ctx, "SELECT to_regclass('sc_control.schema_migrations') IS NOT NULL").Scan(&exists); e != nil {
		return nil, e
	}
	if !exists {
		return nil, nil
	}
	rows, e := db.Query(ctx, "SELECT version,name,checksum FROM sc_control.schema_migrations ORDER BY version")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var r Entry
		if e = rows.Scan(&r.Version, &r.Name, &r.Checksum); e != nil {
			return nil, e
		}
		r.Applied = true
		out = append(out, r)
	}
	return out, rows.Err()
}

// historicalChecksums lists pre-fix checksums for migrations whose SQL later
// gained a guard skipping tenants without a catalog (#47), for 40 the
// 'screen' source it had dropped, or for 1 a schema check that no longer
// depends on the database's text order (#43). Databases that already applied those
// versions keep passing CheckHead and Up without rewriting
// sc_control.schema_migrations.
var historicalChecksums = map[int64][]string{
	1:  {"96ec316f4a7a67c7c8707ada9ad93a0d3037a741aaa89fb332f2d7247ab8ecdb"},
	7:  {"bdcc4cb24b54a61b64ce77bc36ed521427ab7300c4a436b3d54c4362d417fa8d"},
	8:  {"0e3af41845e4f421a789ff34994c9bd44c6a88dfe84a13c12d9efb4302e8f935"},
	10: {"59f09ce71f373809f37fcd1608feabbe7d2a8bb9e38cdeed13fa7eb3a60b1b21"},
	11: {"f0dfabbe874322c22cededcb16abe13d62ce02e585141535aeb39408fafd0c1c"},
	15: {"df2d454fc051b96ead56599eb5676c003362a2a1f49ae8ff415428990d84dc82"},
	40: {"e9e2ead52272d92e3c4511c2d2246ed8dd0d3dabbeab038b71e2d7b3d9bb940c"},
}

func checksumMatches(version int64, recorded, current string) bool {
	if recorded == current {
		return true
	}
	for _, h := range historicalChecksums[version] {
		if recorded == h {
			return true
		}
	}
	return false
}

func checked(h []Entry) ([]change, error) {
	m := manifest()
	if len(h) > len(m) {
		return nil, errors.New("database migration version is newer than binary")
	}
	for i, r := range h {
		if r.Version != m[i].entry.Version || !checksumMatches(r.Version, r.Checksum, m[i].entry.Checksum) || r.Name != m[i].entry.Name {
			return nil, errors.New("database migration history gap or checksum mismatch")
		}
	}
	return m, nil
}
func Status(ctx context.Context, pool *pgxpool.Pool) ([]Entry, error) {
	h, e := history(ctx, pool)
	if e != nil {
		return nil, e
	}
	m, e := checked(h)
	if e != nil {
		return nil, e
	}
	out := []Entry{}
	for i, c := range m {
		r := c.entry
		r.Applied = i < len(h)
		out = append(out, r)
	}
	return out, nil
}
func CheckHead(ctx context.Context, pool *pgxpool.Pool) error {
	h, e := history(ctx, pool)
	if e != nil {
		return e
	}
	m, e := checked(h)
	if e != nil {
		return e
	}
	if len(h) != len(m) {
		return errors.New("database migration required: run salescompel migrate up with MIGRATION_DATABASE_URL")
	}
	return nil
}
func Up(ctx context.Context, pool *pgxpool.Pool) error { return up(ctx, pool, manifest()) }
func up(ctx context.Context, pool *pgxpool.Pool, changes []change) error {
	c, e := pool.Acquire(ctx)
	if e != nil {
		return e
	}
	defer c.Release()
	if _, e = c.Exec(ctx, "SELECT pg_advisory_lock($1)", LockID); e != nil {
		return e
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := c.Exec(cleanup, "SELECT pg_advisory_unlock($1)", LockID); err != nil {
			c.Conn().Close(cleanup)
		}
	}()
	h, e := history(ctx, c)
	if e != nil {
		return e
	}
	m, e := checked(h)
	if e != nil {
		return e
	}
	_ = m
	for _, v := range changes[len(h):] {
		tx, e := c.Begin(ctx)
		if e != nil {
			return e
		}
		e = func() error {
			defer tx.Rollback(context.Background())
			if _, e := tx.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS sc_control; CREATE TABLE IF NOT EXISTS sc_control.schema_migrations(version bigint PRIMARY KEY,name text NOT NULL,checksum text NOT NULL,applied_at timestamptz NOT NULL DEFAULT now())"); e != nil {
				return e
			}
			if e := v.run(ctx, tx); e != nil {
				return e
			}
			if _, e := tx.Exec(ctx, "INSERT INTO sc_control.schema_migrations(version,name,checksum) VALUES($1,$2,$3)", v.entry.Version, v.entry.Name, v.entry.Checksum); e != nil {
				return e
			}
			return tx.Commit(ctx)
		}()
		if e != nil {
			return fmt.Errorf("migration %d failed: %w", v.entry.Version, e)
		}
	}
	return nil
}

// sqlChange is migration version, which runs migrations/file as it is.
func sqlChange(version int64, name, file string) change {
	sql, err := sources.ReadFile("migrations/" + file)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(sql)
	return change{Entry{version, name, hex.EncodeToString(sum[:]), false}, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, string(sql))
		return err
	}}
}

// Quote permits generated identifiers only; user values are always parameters.
func Quote(parts ...string) string { return pgx.Identifier(parts).Sanitize() }
