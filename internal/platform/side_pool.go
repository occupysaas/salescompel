package platform

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

type sidePool struct {
	mu   sync.Mutex
	pool *pgxpool.Pool
	// callout reads callout credentials, apart from pool so a burst of
	// callouts can't hold up reservations (Plan 105).
	callout *pgxpool.Pool
}

// side lazily shares two connections for reservations while saves hold their own connections.
func (s *Store) side(ctx context.Context) (*Store, error) {
	return s.smallPool(ctx, func(p *sidePool) **pgxpool.Pool { return &p.pool })
}

// calloutSide is like side, on two connections of their own for loading a
// callout's credential.
func (s *Store) calloutSide(ctx context.Context) (*Store, error) {
	return s.smallPool(ctx, func(p *sidePool) **pgxpool.Pool { return &p.callout })
}

// smallPool returns a clone of s on the two-connection pool that which
// selects, opening it on first use.
func (s *Store) smallPool(ctx context.Context, which func(*sidePool) **pgxpool.Pool) (*Store, error) {
	side := s.sidePool
	side.mu.Lock()
	defer side.mu.Unlock()
	slot := which(side)
	if *slot == nil {
		cfg := s.pool.Config()
		cfg.MaxConns = 2
		cfg.MinConns = min(cfg.MinConns, 2)
		cfg.MinIdleConns = min(cfg.MinIdleConns, 2)
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			return nil, err
		}
		*slot = p
	}
	clone := *s
	clone.pool = *slot
	clone.tx = nil
	return &clone, nil
}

func (p *sidePool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pool != nil {
		p.pool.Close()
	}
	if p.callout != nil {
		p.callout.Close()
	}
}
