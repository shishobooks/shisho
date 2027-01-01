package annotations

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// readingData is everything a user's reading is made of: their Reading
// Positions and the updates logged for them, Read-throughs, and the Reading
// Sessions Reading Stats count.
func readingData(t *testing.T, db *bun.DB) map[string][]map[string]any {
	t.Helper()
	out := map[string][]map[string]any{}
	for _, table := range []string{"reading_positions", "reading_position_updates", "read_throughs", "reading_sessions"} {
		var rows []map[string]any
		require.NoError(t, db.NewRaw("SELECT * FROM "+table+" ORDER BY rowid").Scan(context.Background(), &rows))
		out[table] = rows
	}
	return out
}

// Two web readers, a laptop reading the Generated File and a phone reading
// the original, mark the same book, one of them offline for a while, and
// everything they send settles on one set of Annotations, placed exactly in
// either copy. A new edition keeps what can be found. None of it moves the
// user's reading: their position, Read-through, and stats stay where they
// were.
func TestAnnotationsConvergeAcrossClients(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	file := f.epub()
	user := f.user("reader")
	laptop, phone := newAPI(t, f.db, user), newAPI(t, f.db, user)

	// The user is partway through, with a Read-through underway.
	at := point(t, file.Filepath, file.FileType, "The gulls were quiet")
	_, err := reading.NewService(f.db).UpdatePosition(ctx, reading.PositionUpdate{
		UserID: user.ID, FileID: file.ID, Source: models.ReadingSourceWebReader,
		Locator: models.ReadingLocator{CFI: &at}, Percentage: 0.3,
		Session: &reading.SessionInput{
			StartedAt: time.Now().Add(-2 * time.Hour), EndedAt: time.Now().Add(-time.Hour),
			StartPercentage: 0, EndPercentage: 0.3, Measured: true,
		},
	})
	require.NoError(t, err)
	before := readingData(t, f.db)
	require.NotEmpty(t, before["reading_positions"])
	require.NotEmpty(t, before["read_throughs"])
	require.NotEmpty(t, before["reading_sessions"])

	// The laptop reads the Generated File, whose CFIs are the original's.
	gen, err := filegen.GeneratorFor(models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	generated := filepath.Join(t.TempDir(), "generated.epub")
	require.NoError(t, gen.Generate(ctx, file.Filepath, generated, &models.Book{Title: "Novel"}, &models.File{FileType: models.FileTypeEPUB}))
	start := time.Now().Add(-50 * time.Minute).UTC()
	lamp := laptop.create(file.ID, map[string]any{
		"kind": "highlight", "color": "yellow", "client_id": "laptop-1", "made_at": start,
		"cfi": cfi(t, generated, models.FileTypeEPUB, "its lamp long dark"),
	})
	// Its answer is lost, so it sends the write again.
	again := decode(t, laptop.do(http.MethodPost, fmt.Sprintf("/files/%d/annotations", file.ID), map[string]any{
		"kind": "highlight", "color": "yellow", "client_id": "laptop-1", "made_at": start,
		"cfi": cfi(t, generated, models.FileTypeEPUB, "its lamp long dark"),
	}))
	assert.Equal(t, lamp.ID, again.ID)

	// The phone opens the original, where the Highlight is exact, and
	// highlights the passage beside it, which overlaps it.
	onPhone := phone.list(file.ID)
	require.Len(t, onPhone.Annotations, 1)
	assert.Equal(t, ptr(PlacementExact), onPhone.Annotations[0].Placement)
	overlap := phone.create(file.ID, map[string]any{
		"kind": "highlight", "color": "blue", "client_id": "phone-1", "made_at": start.Add(time.Minute),
		"cfi": cfi(t, file.Filepath, file.FileType, "lamp long dark, its keeper"),
	})
	bookmark := phone.create(file.ID, map[string]any{
		"kind": "bookmark", "made_at": start.Add(2 * time.Minute), "cfi": point(t, file.Filepath, file.FileType, "Every evening"),
	})

	// The phone goes offline, notes the laptop's Highlight and deletes its
	// own Bookmark; meanwhile the laptop recolors the Highlight and notes
	// the Bookmark. The phone's edits arrive late, with their own times.
	decode(t, laptop.update(lamp.ID, map[string]any{"color": "pink", "edited_at": start.Add(10 * time.Minute)}))
	decode(t, laptop.update(bookmark.ID, map[string]any{"note": "come back here", "edited_at": start.Add(11 * time.Minute)}))
	decode(t, phone.update(lamp.ID, map[string]any{"note": "the keeper", "color": "green", "edited_at": start.Add(5 * time.Minute)}))
	require.Equal(t, http.StatusNoContent, phone.do(http.MethodDelete, fmt.Sprintf("/annotations/%d", bookmark.ID), nil).Code)
	// A stale edit of the deleted Bookmark is taken in and ignored.
	assert.Equal(t, http.StatusNoContent, laptop.update(bookmark.ID, map[string]any{"note": "later", "edited_at": start.Add(12 * time.Minute)}).Code)

	// Both clients see the same: the laptop's newer color, the phone's
	// note, the overlapping Highlight, and no Bookmark.
	for _, client := range []*api{laptop, phone} {
		listed := client.list(file.ID)
		require.Len(t, listed.Annotations, 2)
		byID := map[int]*AnnotationResponse{}
		for _, a := range listed.Annotations {
			byID[a.ID] = a
		}
		assert.Equal(t, ptr("pink"), byID[lamp.ID].Color)
		assert.Equal(t, ptr("the keeper"), byID[lamp.ID].Note)
		assert.Equal(t, ptr("blue"), byID[overlap.ID].Color)
		assert.Equal(t, ptr(PlacementExact), byID[overlap.ID].Placement)
	}

	// A new edition adds a foreword. Both Highlights are found again; a
	// font size or layout change in a reader moves nothing, since every
	// place is in the content, not on a page.
	edition := `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Novel</title></head><body>
  <p>A foreword, added for this edition.</p>
  <h1 id="one">The Harbor</h1>
  <p>The gulls were quiet, and nobody spoke of the ship that had not come back.</p>
  <h1 id="two">The Lighthouse</h1>
  <p>A lighthouse stood on the rocks, its lamp long dark, its keeper long gone.</p>
  <p>Every evening the widow climbed the path to watch the sea.</p>
</body></html>`
	testgen.GenerateEPUB(t, f.dir, "novel.epub", testgen.EPUBOptions{Title: "Novel", Chapter: []byte(edition)})
	later := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(file.Filepath, later, later))
	for _, a := range phone.list(file.ID).Annotations {
		assert.Equal(t, ptr(PlacementFound), a.Placement, a.ID)
		assert.NotNil(t, a.CFI)
	}

	// A user who loses access to the library reaches none of it.
	elsewhere := &models.Library{Name: "Elsewhere", CoverAspectRatio: "book"}
	f.insert(elsewhere)
	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", user.ID).Exec(ctx)
	require.NoError(t, err)
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &elsewhere.ID}}
	assert.Equal(t, http.StatusForbidden, phone.do(http.MethodGet, fmt.Sprintf("/files/%d/annotations", file.ID), nil).Code)
	assert.Equal(t, http.StatusForbidden, phone.update(lamp.ID, map[string]any{"note": "x"}).Code)

	assert.Equal(t, before, readingData(t, f.db))
}
