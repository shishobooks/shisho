package main

import (
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/require"
)

// Both sources use the KOReader Device type only to exercise today's service.
// No firmware, network or HTTP handler participates in this replay.
func TestOfflineReplay(t *testing.T) {
	t.Parallel()
	ctx, db := t.Context(), testdb.New(t)
	svc := reading.NewService(db)
	insert := func(row any) { _, err := db.NewInsert().Model(row).Exec(ctx); require.NoError(t, err) }
	user := &models.User{Username: "reader", PasswordHash: "unused", RoleID: 2, IsActive: true}
	insert(user)
	lib := &models.Library{Name: "Train", CoverAspectRatio: "book"}
	insert(lib)
	book := &models.Book{Title: "Train", SortTitle: "Train", TitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath, Filepath: "/train", LibraryID: lib.ID}
	insert(book)
	file := &models.File{BookID: book.ID, LibraryID: lib.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain, Filepath: "/train/test.epub", FilesizeBytes: 1}
	insert(file)
	at := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	for _, id := range []string{"pocket", "bedside"} {
		_, err := db.ExecContext(ctx, `INSERT INTO devices (id,user_id,name,device_type,credential,created_at,updated_at) VALUES (?,?,?,'koreader',?,?,?)`, id, user.ID, id, "cred-"+id, at, at)
		require.NoError(t, err)
	}
	position := func(id string, when time.Time, pct float64, finished bool) bool {
		update := reading.PositionUpdate{UserID: user.ID, FileID: file.ID, DeviceID: &id, Source: models.ReadingSourceKOReader, PercentageOnly: true, Percentage: pct, OccurredAt: &when}
		if finished {
			update.ReportedStatus = reading.ReportedFinished
		}
		result, err := svc.UpdatePosition(ctx, update)
		require.NoError(t, err)
		return result.Accepted
	}
	require.True(t, position("bedside", at, 0.40, false))
	require.True(t, position("bedside", at.Add(10*time.Hour), 0.43, false))
	visit := at.Add(time.Hour)
	for range 2 {
		require.False(t, position("pocket", visit.Add(37*time.Second), 0.45, false))
		err := svc.RecordPageRows(ctx, user.ID, "pocket", &file.ID, []reading.PageRow{
			{Document: "fixture", Page: 9, TotalPages: 20, StartTime: visit.Unix(), StartedAt: visit, Duration: 37},
		}, false)
		require.NoError(t, err)
	}
	latest, err := svc.RetrievePosition(ctx, user.ID, file.ID)
	require.NoError(t, err)
	require.InDelta(t, 0.43, latest.Percentage, 1e-9)
	var sessions []models.ReadingSession
	require.NoError(t, db.NewSelect().Model(&sessions).Scan(ctx))
	require.Len(t, sessions, 1)
	require.Equal(t, 37, sessions[0].Duration)
	require.True(t, visit.Equal(sessions[0].StartedAt))
	require.True(t, position("pocket", at.Add(11*time.Hour), 0.92, true))
	require.True(t, position("bedside", at.Add(12*time.Hour), 0.12, false))
	record, err := svc.RetrieveBookReading(ctx, user.ID, book.ID)
	require.NoError(t, err)
	require.NotNil(t, record.Status)
	require.Equal(t, models.ReadingStatusRead, *record.Status)
	t.Log("Later 43% retained over offline 45%. Repeated 37-second session counted once. Explicit finish at 92% survived a lookup.")
}
