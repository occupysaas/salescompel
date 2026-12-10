package platform

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/extract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

var ErrExportUser = errors.New("export requires an active user with View All Data or Modify All Data")

type ExportOptions struct {
	Tenant, As       string
	Extract          extract.Options
	MetadataOperator *Store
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
	tokens, err := s.IssueTokens(ctx, TokenGrant{ClientID: PlatformCLIClientID, User: u, Scope: "api"}, time.Now(), time.Hour)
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
	const origin = "http://salescompel.internal"
	h := NewHandlerWithOptions(s, "", Options{PublicURL: origin})
	if o.Extract.APIVersion == "" {
		o.Extract.APIVersion = "65.0"
	}
	c, err := extract.NewClient(origin, tokens.Access, o.Extract.APIVersion, &http.Client{Transport: InProcessTransport(h)})
	if err != nil {
		return sum, err
	}
	o.Extract.SourceKind = "salescompel"
	if o.Extract.NoMetadata {
		return extract.Run(ctx, c, o.Extract)
	}
	runCtx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if workerErr := o.MetadataOperator.RunMetadataWorker(runCtx); workerErr != nil {
			cancel(workerErr)
		}
	}()
	defer func() {
		cancel(nil)
		<-done
	}()
	sum, err = extract.Run(runCtx, c, o.Extract)
	if cause := context.Cause(runCtx); cause != nil {
		return sum, cause
	}
	return sum, err
}
