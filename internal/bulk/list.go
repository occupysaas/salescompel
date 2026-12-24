package bulk

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
)

// defaultListPage is SalesCompel's job list page size. Salesforce's was not
// observed (G32-13: 51 jobs came back on one page).
const defaultListPage = 1000

// ListFilter holds the list query parameters. Locator is a NextLocator from
// an earlier page.
type ListFilter struct {
	ConcurrencyMode, JobType string
	IsPkChunkingEnabled      *bool
	Locator                  string
}

// ListPage is one page of jobs, oldest first. NextLocator is empty on the
// last page. The HTTP layer renders it as D32-08 says, each record with
// InfoView(ViewList).
type ListPage struct {
	Done        bool
	Records     []Job
	NextLocator string
}

// List returns the jobs of kind that p may see, filtered as Salesforce
// filters: jobType V2Ingest or V2Query (by kind), concurrencyMode Parallel,
// and isPkChunkingEnabled false. Any other filter value matches nothing.
func (s *Service) List(ctx context.Context, p policy.Principal, kind Kind, f ListFilter) (ListPage, error) {
	after, afterID, e := decodeListLocator(f.Locator)
	if e != nil {
		return ListPage{}, e
	}
	jobType := (Job{Kind: kind}).jobType()
	if f.JobType != "" && f.JobType != jobType || f.ConcurrencyMode != "" && f.ConcurrencyMode != "Parallel" || f.IsPkChunkingEnabled != nil && *f.IsPkChunkingEnabled {
		return ListPage{Done: true, Records: []Job{}}, nil
	}
	size := s.ListPageSize
	if size <= 0 {
		size = defaultListPage
	}
	all := p.Perms.System().ViewAllData || p.Perms.System().ModifyAllData
	page := ListPage{Records: []Job{}}
	e = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, "SELECT "+jobColumns+` FROM sc_bulk.jobs
 WHERE tenant_id=$1 AND kind=$2 AND options->>'api' IS DISTINCT FROM '1.0' AND ($3 OR CASE WHEN $4<>'' THEN creator_role=$4 ELSE created_by_id=$5 END)
 AND ($6::timestamptz IS NULL OR (created_date,id)>($6,$7)) ORDER BY created_date,id LIMIT $8`,
			p.Tenant, string(kind), all, p.Role, p.User, after, afterID, size+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			j, e := scanJob(rows)
			if e != nil {
				return e
			}
			page.Records = append(page.Records, j)
		}
		return rows.Err()
	})
	if e != nil {
		return ListPage{}, e
	}
	if len(page.Records) > size {
		page.Records = page.Records[:size]
		last := page.Records[size-1]
		page.NextLocator = encodeListLocator(last.CreatedDate, last.ID)
	}
	page.Done = page.NextLocator == ""
	return page, nil
}

// A list locator is the keyset position of the page's last job, opaque to clients.
func encodeListLocator(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeListLocator(loc string) (*time.Time, string, error) {
	if loc == "" {
		return nil, "", nil
	}
	raw, e := base64.RawURLEncoding.DecodeString(loc)
	if e != nil {
		return nil, "", errBadListLocator()
	}
	at, id, ok := strings.Cut(string(raw), "|")
	t, e := time.Parse(time.RFC3339Nano, at)
	if !ok || e != nil || len(id) != 18 {
		return nil, "", errBadListLocator()
	}
	return &t, id, nil
}
