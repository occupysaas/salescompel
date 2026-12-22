package reconcile

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"salescompel/internal/contract"
	"salescompel/internal/files"
	"salescompel/internal/load"
	"salescompel/internal/records"
)

func (c *objectCheck) file(ctx context.Context, ops *records.Tx, r inputRow, live map[string]any) (bool, error) {
	entry, want, ok := load.SourceBinary(c.source.Input, c.obj.Name, c.header, r.cells)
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
	stored, _, err := records.OpenBlob(ctx, c.o.Tenant, ref.SHA)
	if err != nil {
		var api *contract.APIError
		if errors.As(err, &api) && api.Status == 404 {
			return true, nil
		}
		return false, err
	}
	sha.Reset()
	_, readErr := io.Copy(sha, stored)
	if err := stored.Close(); err != nil {
		return false, errors.Join(readErr, err)
	}
	if errors.Is(readErr, files.ErrNotFound) {
		return true, nil
	}
	return hex.EncodeToString(sha.Sum(nil)) != sum, readErr
}
