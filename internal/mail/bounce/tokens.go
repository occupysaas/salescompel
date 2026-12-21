package bounce

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Target is what a bounce of one message marks. Address is its only envelope
// recipient. PersonID, a Contact or Lead, and EmailMessageID may be "".
type Target struct{ Address, PersonID, EmailMessageID string }

// Mint stores a new token for t in tx, which must be scoped to tenant, and
// returns the return address that holds it. It returns "" when there is no
// bounce address or a bounce would mark nothing; the message then goes out as
// if bounces weren't tracked. The database gets only the token's hash.
func (b Base) Mint(ctx context.Context, tx pgx.Tx, tenant string, t Target) (envelopeFrom string, err error) {
	if !b.Set() || t.Address == "" || t.PersonID == "" && t.EmailMessageID == "" {
		return "", nil
	}
	token := newToken()
	var orgKey string
	err = tx.QueryRow(ctx, `WITH token AS (
 INSERT INTO sc_flow.email_bounce_tokens(tenant_id,token_hash,address,person_id,email_message_id)
 VALUES($1,$2,$3,nullif($4,''),nullif($5,'')))
 SELECT bounce_key FROM sc_flow.email_settings WHERE tenant_id=$1`, tenant, hashToken(token), t.Address, t.PersonID, t.EmailMessageID).Scan(&orgKey)
	if err != nil {
		return "", err
	}
	return b.Tag(orgKey, token), nil
}

func newToken() string {
	raw := make([]byte, 16)
	_, _ = rand.Read(raw) // never fails
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw))
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
