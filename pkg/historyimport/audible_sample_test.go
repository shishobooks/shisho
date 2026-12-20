package historyimport

import (
	"testing"

	"github.com/shishobooks/shisho/internal/audiblesample"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The QA server's sample Audible export, and its newer version, come out of
// History Import as their package says: each way of working out a title's
// Read-throughs, once each, with its Books in Shisho.
func TestAudibleSample_ImportsAsItsCasesSay(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	books := map[string]*models.Book{}
	for _, b := range audiblesample.Books {
		books[b.Title] = lib.add(b.Title, []string{b.Author}, models.FileTypeM4B)
	}
	lib.add("The Harness Novel", []string{"Ada Writer"}, models.FileTypeEPUB)
	first, err := audiblesample.Export()
	require.NoError(t, err)
	newer, err := audiblesample.Newer()
	require.NoError(t, err)

	rows := rowsByTitle(api.mustUpload(string(first)))
	want := map[string][]string{
		"Quiet Lighthouse":       {"finished 2026-02-03..2026-02-21 reset"},
		"Saltmarsh":              {"finished 2026-03-02..2026-03-17 end"},
		"Harbor Lights":          {"finished 2026-04-06..2026-04-14 end", "finished 2026-09-01..2026-09-09 end"},
		"Lantern Road":           {"asks 2026-10-05..2026-10-20 none"},
		"Tidewater (1 of 3)":     {"finished 2026-07-01..2026-07-04 end"},
		"Tidewater (2 of 3)":     {"finished 2026-07-06..2026-07-09 end"},
		"Tidewater (3 of 3)":     {"finished 2026-07-12..2026-07-14 end"},
		"The Paper Cartographer": {"finished 2026-01-10..2026-01-19 end"},
		"The Harness Novel":      {"asks 2026-05-10..2026-05-11 none"},
	}
	got := map[string][]string{}
	for name, row := range rows {
		got[name] = listeningPasses(row)
	}
	assert.Equal(t, want, got, "the sample is left out")
	assert.True(t, rows["The Harness Novel"].LeftOut, "the title under five minutes waits to be brought in")
	for name, row := range rows {
		assert.Equal(t, name == "The Harness Novel", row.LeftOut, name)
	}
	assert.Equal(t, HistoryImportListeningTime{Seconds: 45 * 60, Sessions: 1}, rows["Saltmarsh"].Listening.Extra,
		"the chapter heard again in June has no Read-through")
	assert.Equal(t, 8, rows["Quiet Lighthouse"].Listening.Sessions, "starting over is one Read-through")
	for name, row := range rows {
		want := name
		if row.Data.Listening.Parts == 3 {
			want = "Tidewater"
		}
		if name == "The Harness Novel" {
			continue
		}
		if name == "The Paper Cartographer" {
			assert.Nil(t, row.Book, name)
			continue
		}
		if assert.NotNil(t, row.Book, name) {
			assert.Equal(t, books[want].ID, row.Book.Book.ID, name)
		}
	}

	lantern := rows["Lantern Road"]
	assert.False(t, lantern.Ready, "it waits for an answer")
	api.mustUpdateRow(lantern.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.confirmAll()
	applied := api.mustApply()
	assert.Equal(t, 7, applied.ReadThroughsCreated)
	assert.Equal(t, 42, applied.SessionsCreated)
	readThroughs := func(title string) []string { return passes(api.book(books[title].ID).ReadThroughs) }
	assert.Equal(t, []string{"finished 2026-02-03..2026-02-21"}, readThroughs("Quiet Lighthouse"))
	assert.Equal(t, []string{"finished 2026-04-06..2026-04-14", "finished 2026-09-01..2026-09-09"}, readThroughs("Harbor Lights"))
	assert.Equal(t, []string{"underway 2026-10-05..?"}, readThroughs("Lantern Road"))
	assert.Equal(t, []string{"finished 2026-07-01..2026-07-14"}, readThroughs("Tidewater"), "its parts combine")
	assert.Equal(t, []string{"finished 2026-01-10..2026-01-19"}, passes(api.unlinkedReadThroughs()))

	rows = rowsByTitle(api.mustUpload(string(newer)))
	newSessions := map[string]int{}
	for name, row := range rows {
		if row.Listening.NewSessions > 0 && !row.LeftOut {
			newSessions[name] = row.Listening.NewSessions
		}
	}
	assert.Equal(t, map[string]int{"Lantern Road": 3, "Saltmarsh": 1}, newSessions)
	assert.Equal(t, []string{"finished 2026-10-05..2026-12-03 end"}, listeningPasses(rows["Lantern Road"]))
	api.confirmAll()
	applied = api.mustApply()
	assert.Equal(t, 4, applied.SessionsCreated)
	assert.Zero(t, applied.ReadThroughsCreated, "the Read-through still underway is finished")
	assert.Equal(t, []string{"finished 2026-10-05..2026-12-03"}, readThroughs("Lantern Road"))
}

// The sample's StoryGraph export lists some of its books with no dates,
// which pair with Audible's, whichever is imported first.
func TestAudibleSample_StoryGraphPairsWithAudibleEitherWay(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	books := map[string]*models.Book{}
	for _, b := range audiblesample.Books {
		books[b.Title] = lib.add(b.Title, []string{b.Author}, models.FileTypeM4B)
	}
	audible, err := audiblesample.Export()
	require.NoError(t, err)
	storyGraph, err := audiblesample.StoryGraph()
	require.NoError(t, err)

	got := map[string]map[string][]string{}
	for _, order := range [][]string{{"storygraph", "audible"}, {"audible", "storygraph"}} {
		api := newImportAPI(t, db, newUser(t, db, order[0]))
		for _, service := range order {
			content := map[string][]byte{"storygraph": storyGraph, "audible": audible}[service]
			draft := api.mustUpload(string(content))
			for _, row := range draft.Rows {
				if row.Listening != nil && row.Listening.Passes[0].Asks {
					api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeAbandoned)})
				}
			}
			api.confirmAll()
			api.mustApply()
		}
		got[order[0]] = map[string][]string{}
		for title, book := range books {
			got[order[0]][title] = passes(api.book(book.ID).ReadThroughs)
		}
	}
	assert.Equal(t, got["storygraph"], got["audible"], "the order makes no difference")
	assert.Equal(t, []string{"finished 2026-02-03..2026-02-21"}, got["audible"]["Quiet Lighthouse"])
	assert.Equal(t, []string{"finished 2026-04-06..2026-04-14", "finished 2026-09-01..2026-09-09"}, got["audible"]["Harbor Lights"],
		"read twice stays two")
	assert.Equal(t, []string{"finished 2026-07-01..2026-07-14"}, got["audible"]["Tidewater"])
}
