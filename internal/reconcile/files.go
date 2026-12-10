package reconcile

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/load"
	"salescompel/internal/records"
)

func (c *objectCheck) file(ctx context.Context, tx pgx.Tx, ops *records.Tx, r inputRow, live map[string]any) (bool, error) {
	entry, want, ok := load.SourceBinary(c.in, c.obj.Name, c.header, r.cells)
	if !ok {
		return !(c.obj.Name == "ContentVersion" && fieldCell(c.header, r.cells, "ContentUrl") != ""), nil
	}
	body, err := entry.Open()
	if err != nil {
		return false, err
	}
	sha, md := sha256.New(), md5.New()
	_, err = io.Copy(io.MultiWriter(sha, md), body)
	if err = errors.Join(err, body.Close()); err != nil {
		return false, err
	}
	ref, err := ops.BlobRef(ctx, c.obj.Name, r.expected.TargetID)
	if err != nil {
		var api *contract.APIError
		if errors.As(err, &api) && api.Status == 404 {
			return true, nil
		}
		return false, err
	}
	sum := hex.EncodeToString(sha.Sum(nil))
	if ref.SHA != sum || want != "" && want != sum {
		return true, nil
	}
	if c.obj.Name == "ContentVersion" {
		v, _ := live["Checksum"].(string)
		if !strings.EqualFold(v, hex.EncodeToString(md.Sum(nil))) {
			return true, nil
		}
	}
	// Verify the bytes under the content-addressed key as well as the key.
	chunks, err := tx.Query(ctx, "SELECT data FROM sc_files.blob_chunks WHERE tenant_id=$1 AND sha256=$2 ORDER BY n", c.o.Tenant, sum)
	if err != nil {
		return false, err
	}
	defer chunks.Close()
	sha.Reset()
	for chunks.Next() {
		var data []byte
		if err = chunks.Scan(&data); err != nil {
			return false, err
		}
		sha.Write(data)
	}
	return hex.EncodeToString(sha.Sum(nil)) != sum, chunks.Err()
}
