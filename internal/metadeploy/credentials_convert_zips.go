package metadeploy

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credentials"
	"salescompel/internal/mdapi"
)

// clearZips clears the zip of the finished retrieve jobs conversionNeeded
// listed (secretZips), under the conversion's locks; it reads no zip. A zip
// retrieved since Plan 104 holds no secret and stays. Deploy zips are
// cleared when their job ends and are not read.
func (cv *conversion) clearZips(ctx context.Context, tx pgx.Tx, ids []string) error {
	for _, id := range ids {
		tag, err := tx.Exec(ctx, "update sc_setup.metadata_jobs set zip=null where tenant_id=$1 and id=$2 and zip is not null", cv.tenant, id)
		if err != nil {
			return err
		}
		cv.changed = cv.changed || tag.RowsAffected() > 0
	}
	return nil
}

// secretZips lists the finished retrieve jobs whose zip holds a secret
// (zipHoldsSecret). It reads one zip at a time.
func secretZips(ctx context.Context, tx pgx.Tx, tenant string) ([]string, error) {
	rows, err := tx.Query(ctx, `select id from sc_setup.metadata_jobs where tenant_id=$1 and kind='retrieve' and zip is not null and status not in ('Pending','InProgress') order by id COLLATE "C"`, tenant)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		var raw []byte
		err := tx.QueryRow(ctx, "select zip from sc_setup.metadata_jobs where tenant_id=$1 and id=$2", tenant, id).Scan(&raw)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if raw != nil && zipHoldsSecret(raw) {
			out = append(out, id)
		}
	}
	return out, nil
}

// maxCredentialFile bounds one file read from a zip; a larger one counts as
// holding a secret.
const maxCredentialFile = 4 << 20

// zipHoldsSecret reports a zip that can't be read, or one with a file that
// may hold a credential secret. Before Plan 104 a credential could be
// stored, and so retrieved, at any path, so every file is read (a folder
// entry without bytes is skipped):
//   - one that can't be opened or read, or is larger than maxCredentialFile,
//     counts as holding a secret;
//   - a file is typed when a folder of its path is namedCredentials or
//     externalCredentials, or its name ends in .namedCredential or
//     .externalCredential (any case);
//   - a typed file, or one whose bytes name either type, that doesn't
//     parse holds a secret;
//   - a typed file, or one whose root element is NamedCredential or
//     ExternalCredential, holds a secret when it is not in the form a
//     retrieve since Plan 104 writes (credentials.HoldsSecret).
//
// Other files are skipped, also those that only name the types (a manifest
// or a permission set); a file whose bytes don't name either type can't
// have such a root element and is not parsed.
func zipHoldsSecret(raw []byte) bool {
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return true
	}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			return true
		}
		body, err := io.ReadAll(io.LimitReader(rc, maxCredentialFile+1))
		rc.Close()
		if err != nil || len(body) > maxCredentialFile {
			return true
		}
		if len(body) == 0 && strings.HasSuffix(f.Name, "/") {
			// A folder entry: nothing to read.
			continue
		}
		typed := credentialPath(f.Name)
		lower := bytes.ToLower(body)
		if !typed && !bytes.Contains(lower, []byte("namedcredential")) && !bytes.Contains(lower, []byte("externalcredential")) {
			continue
		}
		n, err := mdapi.ParseTree(f.Name, body)
		if err != nil {
			return true
		}
		if (typed || n.Name == "NamedCredential" || n.Name == "ExternalCredential") && credentials.HoldsSecret(body, n) {
			return true
		}
	}
	return false
}

// credentialPath reports a zip path with a namedCredentials or
// externalCredentials folder at any depth, or a .namedCredential or
// .externalCredential suffix, in any case.
func credentialPath(name string) bool {
	parts := strings.Split(strings.ToLower(strings.ReplaceAll(name, "\\", "/")), "/")
	if slices.ContainsFunc(parts[:len(parts)-1], func(dir string) bool { return dir == "namedcredentials" || dir == "externalcredentials" }) {
		return true
	}
	last := parts[len(parts)-1]
	return strings.HasSuffix(last, ".namedcredential") || strings.HasSuffix(last, ".externalcredential")
}
