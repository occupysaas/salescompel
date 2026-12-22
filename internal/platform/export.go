package platform

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/extract"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
	"salescompel/internal/policy"
)

// exportTokenTTL covers long exports: the extractor cannot refresh its token.
// The token never leaves the process and is revoked when the export ends.
const exportTokenTTL = 24 * time.Hour

var ErrExportUser = errors.New("export requires an active user with View All Data or Modify All Data")

type ExportOptions struct {
	Tenant, As       string
	Extract          extract.Options
	MetadataOperator *Store
	tokenIssued      func(string)
}

func (s *Store) exportUser(ctx context.Context, o ExportOptions) (User, error) {
	var id string
	err := s.tenantTx(ctx, o.Tenant, func(tx pgx.Tx, _ metadata.Snapshot) error {
		err := tx.QueryRow(ctx, `SELECT u.id FROM sc_setup.users u JOIN sc_setup.profiles p
 ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
 WHERE u.tenant_id=$1 AND u.is_active AND
 (($2='' AND p.name='System Administrator') OR ($2<>'' AND u.username_canonical=lower($2)))
 ORDER BY u.id LIMIT 1`, o.Tenant, o.As).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrExportUser
		}
		if err != nil {
			return err
		}
		perms, _, err := policy.LoadPermissions(ctx, tx, o.Tenant, id)
		if err != nil {
			return err
		}
		if !perms.System().ViewAllData && !perms.System().ModifyAllData {
			return ErrExportUser
		}
		return nil
	})
	if err != nil {
		return User{}, err
	}
	var u User
	err = s.authPool().QueryRow(ctx, `SELECT id,tenant_id,username,role,active,auth_version FROM users WHERE id=$1 AND tenant_id=$2 AND active`, id, o.Tenant).Scan(&u.ID, &u.Tenant, &u.Username, &u.Role, &u.Active, &u.authVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrExportUser
	}
	return u, err
}

func (s *Store) Export(ctx context.Context, o ExportOptions) (sum extract.Summary, err error) {
	if !o.Extract.NoMetadata && o.MetadataOperator == nil {
		return sum, errors.New("metadata export requires an operator store")
	}
	u, err := s.exportUser(ctx, o)
	if err != nil {
		return sum, err
	}
	tokens, err := s.IssueTokens(ctx, TokenGrant{ClientID: PlatformCLIClientID, User: u, Scope: "api"}, time.Now(), exportTokenTTL)
	if err != nil {
		return sum, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if revokeErr := s.RevokeToken(cleanup, tokens.Access); revokeErr != nil {
			err = errors.Join(err, revokeErr)
		}
	}()
	if o.tokenIssued != nil {
		o.tokenIssued(tokens.Access)
	}
	const origin = "http://salescompel.internal"
	reader := *s
	reader.uncounted = true
	h := NewHandlerWithOptions(&reader, "", Options{PublicURL: origin})
	if o.Extract.APIVersion == "" {
		o.Extract.APIVersion = "65.0"
	}
	if o.Extract.Progress != nil {
		o.Extract.Progress = &exportProgress{writer: o.Extract.Progress}
	}
	c, err := extract.NewClient(origin, tokens.Access, o.Extract.APIVersion, &http.Client{Transport: handlerTransport{handler: h, progress: o.Extract.Progress}})
	if err != nil {
		return sum, err
	}
	o.Extract.SourceKind = "salescompel"
	o.Extract.NoResume = true // export has no --resume: a failed run leaves nothing
	if o.Extract.NoMetadata {
		return extract.Run(ctx, c, o.Extract)
	}
	// The retrieve job the extractor starts needs a worker. This loop runs
	// jobs of the exported tenant only, so it never claims another tenant's
	// job. Once extract.Run returns, the loop stops between jobs: a job in
	// flight finishes, and only the caller's cancellation interrupts it.
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if recover() != nil {
				cancel(errors.New("export metadata worker panicked"))
			}
		}()
		engine := &metadeploy.Engine{Pool: o.MetadataOperator.pool}
		for {
			select {
			case <-stop:
				return
			case <-runCtx.Done():
				return
			default:
			}
			ran, err := engine.RunOnceTenant(runCtx, o.Tenant)
			if err != nil {
				cancel(err)
				return
			}
			if !ran {
				select {
				case <-stop:
					return
				case <-runCtx.Done():
					return
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
	}()
	stopWorker := sync.OnceFunc(func() {
		close(stop)
		<-done
	})
	defer stopWorker() // also on a panic, before the token is revoked
	sum, err = extract.Run(runCtx, c, o.Extract)
	stopWorker()
	if cause := context.Cause(runCtx); cause != nil {
		return sum, cause
	}
	return sum, err
}

// The handler goroutine and extractor can report progress concurrently.
type exportProgress struct {
	mu     sync.Mutex
	writer io.Writer
}

func (p *exportProgress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.writer.Write(b)
}
