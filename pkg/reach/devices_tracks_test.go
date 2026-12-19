package reach

import (
	"context"
	"fmt"
	"testing"

	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/ffmpeg/ffmpegtest"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mp3Book adds a book whose only File is an MP3 of tracks Tracks.
func (f *fixture) mp3Book(lib *models.Library, title string, tracks int) *models.Book {
	f.t.Helper()
	return f.addTracks(f.book(lib, title, models.FileTypeMP3, "", ""), tracks)
}

// addTracks gives b's first File n Tracks.
func (f *fixture) addTracks(b *models.Book, n int) *models.Book {
	f.t.Helper()
	file := f.loadBook(b).Files[0]
	var list []*models.FileTrack
	for i := range n {
		list = append(list, &models.FileTrack{Filepath: fmt.Sprintf("%s/%02d.mp3", b.Filepath, i+1), FilesizeBytes: 1, DurationSeconds: 1})
	}
	require.NoError(f.t, f.svc.bookService.CreateFileTracks(context.Background(), file, list))
	return b
}

// Listings leave out a book whose only File would go as a zip of its
// Tracks, and a library, series, or author with no other book, so no Device
// is shown a book it can't download.
func TestListings_LeaveOutTrackZips(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	parts := f.library("Parts")
	whole := f.library("Whole")
	f.addTracks(f.book(parts, "Book Parts", models.FileTypeMP3, "Writer", "Saga"), 2)
	f.addTracks(f.book(whole, "Book Whole", models.FileTypeMP3, "Writer", "Saga"), 1)
	mp3s := []delivery.Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3}}
	r, err := f.svc.Resolve(ctx, f.user, f.device(mp3s, nil))
	require.NoError(t, err)

	libs, err := f.svc.Libraries(ctx, r)
	require.NoError(t, err)
	assert.Equal(t, []string{"Whole"}, libraryNames(libs))

	got, total, err := f.svc.ListBooks(ctx, r, books.ListBooksOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	require.Len(t, got, 1)
	assert.Equal(t, "Book Whole", got[0].Title)

	sections, err := f.svc.Sections(ctx, r, parts.ID)
	require.NoError(t, err)
	assert.Equal(t, LibrarySections{}, sections)
	sections, err = f.svc.Sections(ctx, r, whole.ID)
	require.NoError(t, err)
	assert.Equal(t, LibrarySections{Series: true, Authors: true}, sections)

	types, err := f.svc.DeliveredFileTypesWithBooks(ctx, r, books.ListBooksOptions{LibraryID: &parts.ID})
	require.NoError(t, err)
	assert.Empty(t, types)
}

// A Device gets nothing of a book whose only File would go as a zip of its
// Tracks, and its line says why rather than blaming its rules.
func TestBookDevices_TrackZipIsNotDelivered(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	lib := f.library("Audio")
	mp3s := []delivery.Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3}}
	reader := f.device(mp3s, nil)

	lines, err := f.svc.BookDevices(context.Background(), f.user, f.loadBook(f.mp3Book(lib, "Parts", 2)))
	require.NoError(t, err)
	assert.Empty(t, lineFor(t, lines, reader.ID).Deliveries)
	assert.Equal(t, NotDeliveredTrackZip, lineFor(t, lines, reader.ID).NotDeliveredReason)

	lines, err = f.svc.BookDevices(context.Background(), f.user, f.loadBook(f.mp3Book(lib, "Whole", 1)))
	require.NoError(t, err)
	assert.Len(t, lineFor(t, lines, reader.ID).Deliveries, 1)
}

// A Device whose rule names an audio Conversion gets nothing while ffmpeg
// is missing, and its line says so rather than blaming its rules. It
// overrides ffmpeg for the whole process, so it doesn't run in parallel.
func TestBookDevices_ConversionNeedingFFmpegIsNotDelivered(t *testing.T) {
	ffmpegtest.Use(t, true)
	f := newFixture(t)
	lib := f.library("Audio")
	reader := f.device([]delivery.Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeM4B}}, nil)
	book := f.loadBook(f.mp3Book(lib, "Whole", 1))

	ffmpegtest.Use(t, false)
	lines, err := f.svc.BookDevices(context.Background(), f.user, book)
	require.NoError(t, err)
	assert.Empty(t, lineFor(t, lines, reader.ID).Deliveries)
	assert.Equal(t, NotDeliveredNeedsFFmpeg, lineFor(t, lines, reader.ID).NotDeliveredReason)
}

// The preview counts a book whose only File would go as a zip of its
// Tracks as one the Device doesn't receive.
func TestPreview_TrackZipIsNotReceived(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	lib := f.library("Audio")
	f.mp3Book(lib, "Parts", 2)
	f.mp3Book(lib, "Whole", 1)
	mp3s := []delivery.Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3}}
	reader := f.device(mp3s, nil)

	preview, err := f.svc.Preview(context.Background(), f.user, reader, mp3s)
	require.NoError(t, err)
	assert.Equal(t, 1, preview.ReceivedBooks)
	assert.Equal(t, []NotReceivedCount{{SourceFileType: models.FileTypeMP3, Books: 1}}, preview.NotReceived)
}

// With "MP3 as M4B", every Track of an MP3 File goes into one M4B, so a book
// of several Tracks is listed and delivered like any other. It overrides
// ffmpeg for the whole process, so it doesn't run in parallel.
func TestListings_MP3AsM4BListsBooksOfTracks(t *testing.T) {
	ffmpegtest.Use(t, true)
	f := newFixture(t)
	ctx := context.Background()
	lib := f.library("Audio")
	parts := f.mp3Book(lib, "Parts", 2)
	f.mp3Book(lib, "Whole", 1)
	reader := f.device([]delivery.Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeM4B}}, nil)
	r, err := f.svc.Resolve(ctx, f.user, reader)
	require.NoError(t, err)

	_, total, err := f.svc.ListBooks(ctx, r, books.ListBooksOptions{})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	types, err := f.svc.DeliveredFileTypesWithBooks(ctx, r, books.ListBooksOptions{LibraryID: &lib.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{models.FileTypeM4B}, types)

	lines, err := f.svc.BookDevices(ctx, f.user, f.loadBook(parts))
	require.NoError(t, err)
	line := lineFor(t, lines, reader.ID)
	require.Len(t, line.Deliveries, 1)
	assert.Equal(t, models.FileTypeM4B, line.Deliveries[0].DeliveredFileType)
}

// A Shisho app Device follows no Delivery Rules (ADR 0022): it gets every
// main File as it is, a File of several Tracks included, since the app
// downloads one Track at a time rather than a zip of them (ADR 0037). An
// app that last spoke protocol 1, or never said, can't see that File, and
// doesn't know MP3.
func TestBookDevices_AppDeviceGetsEveryFileAsItIs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	lib := f.library("Audio")
	_, err := delivery.NewService(f.db).SaveUserDefault(ctx, f.user.ID, []delivery.Rule{
		{SourceFileType: models.FileTypeEPUB, DeliveredFileType: models.FileTypeKePub},
		{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3},
	})
	require.NoError(t, err)
	app, err := f.devices.CreateAppDevice(ctx, f.user.ID, devices.AppDeviceOptions{
		Name: "Pixel", InstallationID: "install-1", AppVersion: "0.2.0 (1)", AppPlatform: devices.AppPlatformAndroid, AppProtocol: 2,
	})
	require.NoError(t, err)
	older, err := f.devices.CreateAppDevice(ctx, f.user.ID, devices.AppDeviceOptions{
		Name: "iPhone", InstallationID: "install-2", AppVersion: "0.1.0 (1)", AppPlatform: devices.AppPlatformIOS, AppProtocol: 1,
	})
	require.NoError(t, err)
	b := f.mp3Book(lib, "Parts", 2)
	mp3 := f.loadBook(b).Files[0]
	epub := f.addFile(b, models.FileTypeEPUB)
	book := f.loadBook(b)

	lines, err := f.svc.BookDevices(ctx, f.user, book)
	require.NoError(t, err)
	line := lineFor(t, lines, app.ID)
	assert.Empty(t, line.NotDeliveredReason)
	assert.ElementsMatch(t, []BookDelivery{
		{FileID: mp3.ID, SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3},
		{FileID: epub.ID, SourceFileType: models.FileTypeEPUB, DeliveredFileType: models.FileTypeEPUB},
	}, line.Deliveries)

	assert.Equal(t, []BookDelivery{
		{FileID: epub.ID, SourceFileType: models.FileTypeEPUB, DeliveredFileType: models.FileTypeEPUB},
	}, lineFor(t, lines, older.ID).Deliveries, "protocol 1 never sees the File of several Tracks")

	// A book whose only File is one of several Tracks gives that app nothing.
	lines, err = f.svc.BookDevices(ctx, f.user, f.loadBook(f.mp3Book(lib, "Only Parts", 2)))
	require.NoError(t, err)
	assert.Empty(t, lineFor(t, lines, older.ID).Deliveries)
	assert.Equal(t, NotDeliveredNeedsNewerApp, lineFor(t, lines, older.ID).NotDeliveredReason)
	assert.Len(t, lineFor(t, lines, app.ID).Deliveries, 1)

	// Nor does it know MP3, even of one Track.
	lines, err = f.svc.BookDevices(ctx, f.user, f.loadBook(f.mp3Book(lib, "Whole", 1)))
	require.NoError(t, err)
	assert.Equal(t, NotDeliveredNeedsNewerApp, lineFor(t, lines, older.ID).NotDeliveredReason)
	assert.Len(t, lineFor(t, lines, app.ID).Deliveries, 1)
}
