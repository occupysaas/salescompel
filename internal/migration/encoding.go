package migration

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// adoptChecked is migration 1: the frozen adoption step, preceded by a check
// that the database stores UTF-8, which later migrations need. The check lives
// outside the files hashed into migration 1's checksum.
func adoptChecked(ctx context.Context, tx pgx.Tx) error {
	var encoding string
	if e := tx.QueryRow(ctx, "SELECT current_setting('server_encoding')").Scan(&encoding); e != nil {
		return e
	}
	if encoding != "UTF8" {
		return fmt.Errorf("the database's encoding is %s; create the database with ENCODING 'UTF8'; no upgrade was applied", encoding)
	}
	return adopt(ctx, tx)
}
