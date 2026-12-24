// Package orphanguard keeps orphan cleanup from deleting a series, person,
// genre, tag, or publisher that an import has just found or created and
// hasn't linked to its Book or File yet.
//
// An import runs in a session (Begin). Each entity it resolves through a
// FindOrCreate is pinned to the session, and cleanup (Exclude) leaves pinned
// entities alone until the session ends. A cleanup can still run between a
// row being made and being pinned; Resolve notices and resolves again, which
// makes the row anew if the cleanup deleted it.
package orphanguard

import (
	"context"
	"sync"

	"github.com/uptrace/bun"
)

// Kind is a kind of entity orphan cleanup deletes.
type Kind int

const (
	Series Kind = iota
	Person
	Genre
	Tag
	Publisher
)

// registry holds the open sessions of one database. Its lock is held while
// a cleanup runs, so a pin either lands before the cleanup reads the pins or
// after the cleanup is counted.
type registry struct {
	mu       sync.Mutex
	cleanups uint64
	sessions map[*session]struct{}
}

type session struct {
	reg  *registry
	pins map[Kind]map[int]struct{}
}

// registries maps each *bun.DB to its registry. Tests open many databases,
// whose ids overlap, so pins are kept per database.
var registries sync.Map

func registryOf(db *bun.DB) *registry {
	reg, _ := registries.LoadOrStore(db, &registry{sessions: map[*session]struct{}{}})
	return reg.(*registry)
}

type sessionKey struct{}

// Begin starts a session for an import on db. Inside one already, it returns
// that session and an end that does nothing.
func Begin(ctx context.Context, db *bun.DB) (context.Context, func()) {
	if _, ok := ctx.Value(sessionKey{}).(*session); ok {
		return ctx, func() {}
	}
	reg := registryOf(db)
	s := &session{reg: reg, pins: map[Kind]map[int]struct{}{}}
	reg.mu.Lock()
	reg.sessions[s] = struct{}{}
	reg.mu.Unlock()
	var once sync.Once
	return context.WithValue(ctx, sessionKey{}, s), func() {
		once.Do(func() {
			reg.mu.Lock()
			delete(reg.sessions, s)
			reg.mu.Unlock()
		})
	}
}

// Pin keeps id from orphan cleanup until ctx's session ends. Outside a
// session it does nothing.
func Pin(ctx context.Context, kind Kind, id int) {
	s, ok := ctx.Value(sessionKey{}).(*session)
	if !ok {
		return
	}
	s.reg.mu.Lock()
	s.pin(kind, id)
	s.reg.mu.Unlock()
}

// pin is Pin with the registry locked.
func (s *session) pin(kind Kind, id int) {
	ids := s.pins[kind]
	if ids == nil {
		ids = map[int]struct{}{}
		s.pins[kind] = ids
	}
	ids[id] = struct{}{}
}

// Resolve runs resolve, a find-or-create, and pins what it returns. When a
// cleanup ran after resolve began and before the pin, the row may be gone,
// so resolve runs again. Outside a session it runs resolve once.
func Resolve[T any](ctx context.Context, kind Kind, resolve func() (T, error), idOf func(T) int) (T, error) {
	s, ok := ctx.Value(sessionKey{}).(*session)
	if !ok {
		return resolve()
	}
	for {
		s.reg.mu.Lock()
		seen := s.reg.cleanups
		s.reg.mu.Unlock()
		v, err := resolve()
		if err != nil {
			return v, err
		}
		s.reg.mu.Lock()
		s.pin(kind, idOf(v))
		clean := s.reg.cleanups == seen
		s.reg.mu.Unlock()
		if clean {
			return v, nil
		}
	}
}

// Exclude runs cleanup, a delete of the orphans of kind on db, with the ids
// it must leave alone because an open session pinned them.
func Exclude(db *bun.DB, kind Kind, cleanup func(pinned []int) error) error {
	reg := registryOf(db)
	reg.mu.Lock()
	defer reg.mu.Unlock()
	reg.cleanups++
	pinned := []int{}
	for s := range reg.sessions {
		for id := range s.pins[kind] {
			pinned = append(pinned, id)
		}
	}
	return cleanup(pinned)
}
