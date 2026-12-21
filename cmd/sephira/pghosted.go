package main

import (
	"context"
	"sync"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/pgstore"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// pgAccountStores resolves one RLS-pinned Postgres handle per account.
type pgAccountStores struct {
	control *pgstore.Store
	mu      sync.Mutex
	open    map[string]*pgstore.Store
}

func newPGAccountStores(control *pgstore.Store) *pgAccountStores {
	return &pgAccountStores{control: control, open: map[string]*pgstore.Store{}}
}

func (p *pgAccountStores) get(ctx context.Context, id string) (store.Data, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if st, ok := p.open[id]; ok {
		return st, nil
	}
	st, err := p.control.ForAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	p.open[id] = st
	return st, nil
}

func (p *pgAccountStores) closeAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, st := range p.open {
		st.Close()
	}
	p.open = map[string]*pgstore.Store{}
}
