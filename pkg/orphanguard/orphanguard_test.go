package orphanguard

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// excluded is what a cleanup of kind on db would leave alone.
func excluded(t *testing.T, db *bun.DB, kind Kind) []int {
	t.Helper()
	var pinned []int
	require.NoError(t, Exclude(db, kind, func(ids []int) error {
		pinned = ids
		return nil
	}))
	return pinned
}

func TestSession_PinsWhatItResolvesUntilItEnds(t *testing.T) {
	t.Parallel()
	db, other := &bun.DB{}, &bun.DB{}
	ctx, end := Begin(context.Background(), db)

	got, err := Resolve(ctx, Person, func() (int, error) { return 7, nil }, func(id int) int { return id })
	require.NoError(t, err)
	assert.Equal(t, 7, got)
	Pin(ctx, Genre, 3)

	assert.Equal(t, []int{7}, excluded(t, db, Person))
	assert.Equal(t, []int{3}, excluded(t, db, Genre))
	assert.Empty(t, excluded(t, db, Tag))
	assert.Empty(t, excluded(t, other, Person), "pins are per database")

	// A nested session is the same one: ending it ends nothing.
	inner, endInner := Begin(ctx, db)
	Pin(inner, Person, 8)
	endInner()
	assert.ElementsMatch(t, []int{7, 8}, excluded(t, db, Person))

	end()
	assert.Empty(t, excluded(t, db, Person))
}

func TestResolve_AgainWhenACleanupRanMeanwhile(t *testing.T) {
	t.Parallel()
	db := &bun.DB{}
	ctx, end := Begin(context.Background(), db)
	defer end()

	calls := 0
	got, err := Resolve(ctx, Person, func() (int, error) {
		calls++
		if calls == 1 {
			// A cleanup ran after the row was made and before it was
			// pinned, and deleted it: resolving again makes another.
			require.NoError(t, Exclude(db, Person, func([]int) error { return nil }))
			return 1, nil
		}
		return 2, nil
	}, func(id int) int { return id })
	require.NoError(t, err)
	assert.Equal(t, 2, calls)
	assert.Equal(t, 2, got)
	assert.Contains(t, excluded(t, db, Person), 2)
}

func TestResolve_WithoutASessionJustResolves(t *testing.T) {
	t.Parallel()
	db := &bun.DB{}
	got, err := Resolve(context.Background(), Person, func() (int, error) { return 5, nil }, func(id int) int { return id })
	require.NoError(t, err)
	assert.Equal(t, 5, got)
	Pin(context.Background(), Person, 5)
	assert.Empty(t, excluded(t, db, Person))
}

func TestPinCached_RefusesWhatACleanupMayHaveDeleted(t *testing.T) {
	t.Parallel()
	db := &bun.DB{}
	ctx, end := Begin(context.Background(), db)
	defer end()

	at := Cleanups(ctx)
	assert.True(t, PinCached(ctx, Person, 4, at))
	assert.Contains(t, excluded(t, db, Person), 4)

	// excluded ran a cleanup, which may have deleted what was found before.
	assert.False(t, PinCached(ctx, Person, 5, at))
	assert.NotContains(t, excluded(t, db, Person), 5)
	assert.True(t, PinCached(ctx, Person, 5, Cleanups(ctx)))

	// Outside an import there's nothing to keep it from.
	assert.True(t, PinCached(context.Background(), Person, 6, 0))
}

func TestResolve_AgainWhenACleanupMadeItFail(t *testing.T) {
	t.Parallel()
	db := &bun.DB{}
	ctx, end := Begin(context.Background(), db)
	defer end()

	calls := 0
	got, err := Resolve(ctx, Person, func() (int, error) {
		calls++
		if calls == 1 {
			// A cleanup deleted the row between finding it and reading it.
			require.NoError(t, Exclude(db, Person, func([]int) error { return nil }))
			return 0, errors.New("not found")
		}
		return 2, nil
	}, func(id int) int { return id })
	require.NoError(t, err)
	assert.Equal(t, 2, got)

	// An error no cleanup explains is returned.
	_, err = Resolve(ctx, Person, func() (int, error) { return 0, errors.New("broken") }, func(id int) int { return id })
	require.Error(t, err)
}
