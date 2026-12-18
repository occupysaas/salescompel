package platform

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

type sidePool struct {
	mu   sync.Mutex
	pool *pgxpool.Pool
}

// side lazily shares two connections for reservations while saves hold their own connections.
func (s *Store) side(ctx context.Context) (*Store, error) {
	side := s.sidePool
	side.mu.Lock()
	defer side.mu.Unlock()
	if side.pool == nil {
		cfg := s.pool.Config()
		cfg.MaxConns = 2
		cfg.MinConns = min(cfg.MinConns, 2)
		cfg.MinIdleConns = min(cfg.MinIdleConns, 2)
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			return nil, err
		}
		side.pool = p
	}
	clone := *s
	clone.pool = side.pool
	clone.tx = nil
	return &clone, nil
}

func (p *sidePool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pool != nil {
		p.pool.Close()
	}
}
