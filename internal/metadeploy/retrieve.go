package metadeploy

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"maps"
	"salescompel/internal/mdapi"
	"salescompel/internal/recordid"
	"slices"
	"strings"
)

func StartRetrieve(ctx context.Context, q Querier, tenant, user string, req mdapi.RetrieveRequest) (string, error) {
	id, err := recordid.New("09S")
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `with inserted as (insert into sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status,options) values($1,$2,'retrieve',$3,'Pending',$4) returning id) select pg_notify('sc_metadata_jobs','') from inserted`, id, tenant, user, req)
	return id, err
}
func RetrieveStatus(ctx context.Context, q Querier, tenant, id string, includeZip bool) (mdapi.RetrieveResult, error) {
	var r mdapi.RetrieveResult
	var data, raw []byte
	var status string
	err := q.QueryRow(ctx, "select status,result,case when $3 then zip end from sc_setup.metadata_jobs where tenant_id=$1 and id=$2 and kind='retrieve'", tenant, id, includeZip).Scan(&status, &data, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if len(data) > 0 {
		if err = json.Unmarshal(data, &r); err != nil {
			return r, err
		}
	}
	r.ID = id
	r.Status = status
	r.ZipFile = base64.StdEncoding.EncodeToString(raw)
	return r, nil
}
func (e *Engine) runRetrieve(ctx context.Context, j job) error {
	var req mdapi.RetrieveRequest
	var r mdapi.RetrieveResult
	var raw []byte
	err := json.Unmarshal(j.options, &req)
	if err == nil {
		err = pgx.BeginTxFunc(ctx, e.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", j.tenant); err != nil {
				return err
			}
			var err error
			r, raw, err = buildRetrieve(ctx, tx, j.tenant, req)
			return err
		})
	}
	if err != nil {
		r = mdapi.RetrieveResult{Status: "Failed", ErrorMessage: err.Error()}
		raw = nil
	} else {
		r.Status = "Succeeded"
		r.Success = true
	}
	r.Done = true
	return e.scoped(ctx, j.tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update sc_setup.metadata_jobs set status=$3,result=$4,zip=$5,completed_at=$6 where tenant_id=$1 and id=$2", j.tenant, j.id, r.Status, r, raw, e.now())
		return err
	})
}

type selection map[string]map[string]bool

func buildRetrieve(ctx context.Context, tx pgx.Tx, tenant string, req mdapi.RetrieveRequest) (mdapi.RetrieveResult, []byte, error) {
	var r mdapi.RetrieveResult
	desc, err := DescribeMetadata(ctx, tx, tenant)
	if err != nil {
		return r, nil, err
	}
	known := map[string]bool{}
	for _, d := range desc.MetadataObjects {
		known[d.XMLNameValue] = true
		for _, c := range d.ChildXMLNames {
			known[c] = true
		}
	}
	scope := selection{}
	var selected []mdapi.FileProperties
	for _, t := range req.Unpackaged.Types {
		if !known[t.Name] {
			r.Messages = append(r.Messages, mdapi.RetrieveMessage{FileName: "unpackaged/package.xml", Problem: fmt.Sprintf("Entity type '%s' is not available in this organization", t.Name)})
			continue
		}
		props, err := ListMetadata(ctx, tx, tenant, []mdapi.ListQuery{{Type: t.Name}})
		if err == nil {
			props, err = withEmailFolders(ctx, tx, tenant, t.Name, props)
		}
		if err != nil {
			return r, nil, err
		}
		if scope[t.Name] == nil {
			scope[t.Name] = map[string]bool{}
		}
		for _, name := range t.Members {
			found := false
			for _, p := range props {
				// "*" selects no EmailTemplate (D79-10).
				if name == p.FullName || name == "*" && t.Name != "EmailTemplate" && (t.Name != "CustomObject" || strings.HasSuffix(p.FullName, "__c")) {
					found = true
					if !scope[t.Name][p.FullName] {
						selected = append(selected, p)
						scope[t.Name][p.FullName] = true
					}
				}
			}
			if !found && name != "*" && isFlowType(t.Name) {
				p, ok, err := flowMember(ctx, tx, t.Name, name)
				if err != nil {
					return r, nil, err
				}
				if found = ok; ok && !scope[t.Name][p.FullName] {
					selected = append(selected, p)
					scope[t.Name][p.FullName] = true
				}
			}
			if !found && name != "*" {
				r.Messages = append(r.Messages, mdapi.RetrieveMessage{FileName: "unpackaged/package.xml", Problem: fmt.Sprintf("Entity of type '%s' named '%s' cannot be found", t.Name, name)})
			}
		}
	}
	files := map[string][]byte{}
	for _, p := range selected {
		if _, ok := files[p.FileName]; !ok {
			b, err := generate(ctx, tx, tenant, p, scope)
			if err != nil {
				return r, nil, err
			}
			files[p.FileName] = b
			if err := emailMetaFile(ctx, tx, tenant, p, files); err != nil {
				return r, nil, err
			}
		}
		p.FileName = "unpackaged/" + p.FileName
		r.FileProperties = append(r.FileProperties, p)
	}
	manifest := req.Unpackaged
	if manifest.Version == "" {
		manifest.Version = req.APIVersion
	}
	files["package.xml"] = manifest.Marshal()
	r.FileProperties = append(r.FileProperties, mdapi.FileProperties{Type: "Package", FullName: "package.xml", FileName: "unpackaged/package.xml"})
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := w.Create("unpackaged/" + name)
		if err != nil {
			return r, nil, err
		}
		if _, err = f.Write(files[name]); err != nil {
			return r, nil, err
		}
	}
	if err := w.Close(); err != nil {
		return r, nil, err
	}
	return r, b.Bytes(), nil
}
