package platform

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"testing"
	"time"
)

// Exercise failures after Begin succeeds, at each refresh lookup/lock.
func TestSessionRefreshQueryFailurePreservesCookie(t *testing.T) {
	for _, stage := range []string{"refresh lookup", "user lock", "refresh lock"} {
		t.Run(stage, func(t *testing.T) {
			s, g, n := tokenFixture(t)
			c, _ := sessionLogin(t, s, g.User, n, "#/")
			ctx := context.Background()
			cfg := s.authPool().Config()
			cfg.ConnConfig.RuntimeParams["statement_timeout"] = "100"
			pool, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			runtime := *s
			runtime.pool = pool
			runtime.auth = nil
			tx, err := s.authPool().Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			query := "LOCK TABLE oauth_refresh_tokens IN ACCESS EXCLUSIVE MODE"
			if stage == "user lock" {
				query = "SELECT id FROM users WHERE id=$1 FOR UPDATE"
			}
			if stage == "refresh lock" {
				query = "SELECT token_hash FROM oauth_refresh_tokens WHERE user_id=$1 FOR UPDATE"
			}
			if stage == "refresh lookup" {
				_, err = tx.Exec(ctx, query)
			} else {
				_, err = tx.Exec(ctx, query, g.User.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			w := sessionRequest(sessionHandler(&runtime, n), "POST", "/candidate/session/token", c)
			if w.Code != 503 || len(w.Result().Cookies()) != 0 {
				t.Fatalf("query failure: status=%d cookies=%v", w.Code, w.Result().Cookies())
			}
			if err = tx.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err = runtime.RefreshAccess(ctx, c.Value, WebClientID, n, time.Hour); err != nil {
				t.Fatalf("refresh not retryable: %v", err)
			}
		})
	}
}
