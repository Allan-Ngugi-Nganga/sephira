package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// accountStores opens one SQLite data store per account under
// <root>/users/<id>/sephira.db and keeps the handles open for the process
// lifetime. Account ids are validated so a token subject can never escape the
// data directory.
type accountStores struct {
	root string
	mu   sync.Mutex
	open map[string]*store.Store
}

func validAccountID(id string) bool {
	if !strings.HasPrefix(id, "usr_") || len(id) != len("usr_")+12 {
		return false
	}
	for _, r := range id[len("usr_"):] {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func (a *accountStores) get(ctx context.Context, id string) (*store.Store, error) {
	if !validAccountID(id) {
		return nil, fmt.Errorf("invalid account id")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if st, ok := a.open[id]; ok {
		return st, nil
	}
	st, err := store.Open(ctx, filepath.Join(a.root, "users", id, "sephira.db"))
	if err != nil {
		return nil, err
	}
	if a.open == nil {
		a.open = map[string]*store.Store{}
	}
	a.open[id] = st
	return st, nil
}

func (a *accountStores) closeAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, st := range a.open {
		_ = st.Close()
	}
}
