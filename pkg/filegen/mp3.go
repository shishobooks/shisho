package filegen

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/filenames"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
)

// MP3Generator delivers an MP3 File of one Track with Shisho's metadata in a
// new ID3v2 tag. The audio frames are copied untouched, so the size is known
// before anything is written.
type MP3Generator struct{}

// SupportedType returns the file type this generator handles.
func (g *MP3Generator) SupportedType() string {
	return models.FileTypeMP3
}

// Generate writes the MP3 with Shisho's metadata to destPath.
func (g *MP3Generator) Generate(ctx context.Context, srcPath, destPath string, book *models.Book, file *models.File) error {
	return generateFile(ctx, g, models.FileTypeMP3, srcPath, destPath, book, file)
}

// Prepare reads the source's tags and finds its audio, without reading the
// audio itself.
func (g *MP3Generator) Prepare(ctx context.Context, src Source, book *models.Book, file *models.File) (Prepared, error) {
	layout, err := mp3.ReadLayout(ctx, src, src.Size())
	if err != nil {
		return nil, NewGenerationError(models.FileTypeMP3, err, "failed to parse source file")
	}
	tag, err := mp3BookTag(book, file, layout.Metadata)
	if err != nil {
		return nil, err
	}
	tag.Title = tag.Album
	duration := fileDuration(file)
	if chapters := sortedChapters(file.Chapters); len(chapters) > 0 {
		tag.Chapters = trackChapters(chapters, 0, math.Inf(1), duration)
	} else if !models.ClearedFieldsOf(book, file).Chapters {
		tag.Chapters = sourceChapters(layout.Metadata.Chapters, duration)
	}
	return &mp3Prepared{
		tag:   tag.Encode(),
		audio: io.NewSectionReader(src, layout.AudioStart, layout.AudioEnd-layout.AudioStart),
	}, nil
}

type mp3Prepared struct {
	tag   []byte
	audio *io.SectionReader
}

func (p *mp3Prepared) Size() (int64, bool) {
	return int64(len(p.tag)) + p.audio.Size(), true
}

// Write writes the new tag, then the audio as it is in the source.
func (p *mp3Prepared) Write(ctx context.Context, w io.Writer) error {
	if _, err := w.Write(p.tag); err != nil {
		return NewGenerationError(models.FileTypeMP3, err, "failed to write file")
	}
	if err := copyContext(ctx, w, p.audio); err != nil {
		return NewGenerationError(models.FileTypeMP3, err, "failed to write file")
	}
	return nil
}

// MP3TracksGenerator delivers an MP3 File of several Tracks as a zip of
// them in play order, named "NN - Title.mp3", each with a new ID3v2 tag
// holding Shisho's metadata and the chapters it contains. The zip is written
// entry by entry, a Track at a time, so it streams while it builds; its size
// isn't known up front.
type MP3TracksGenerator struct{}

// SupportedType returns the File Type delivered.
func (g *MP3TracksGenerator) SupportedType() string {
	return models.FileTypeMP3
}

// Generate writes the zip to destPath.
func (g *MP3TracksGenerator) Generate(ctx context.Context, srcPath, destPath string, book *models.Book, file *models.File) error {
	return generateFile(ctx, g, models.FileTypeMP3, srcPath, destPath, book, file)
}

// Prepare reads every Track's tags and finds its audio, reading the first
// from src and opening the others one at a time, so a Track that is missing
// or isn't an MP3 fails before anything is sent.
func (g *MP3TracksGenerator) Prepare(ctx context.Context, src Source, book *models.Book, file *models.File) (Prepared, error) {
	tracks := slices.Clone(file.Tracks)
	models.SortTracks(tracks)
	if len(tracks) == 0 {
		return nil, NewGenerationError(models.FileTypeMP3, nil, "the file has no Tracks")
	}

	parts := make([]trackPart, len(tracks))
	for i, track := range tracks {
		part, err := readTrackPart(ctx, track, i == 0, src)
		if err != nil {
			return nil, NewGenerationError(models.FileTypeMP3, err, fmt.Sprintf("failed to read Track %d", i+1))
		}
		parts[i] = part
	}

	tag, err := mp3BookTag(book, file, parts[0].layout.Metadata)
	if err != nil {
		return nil, err
	}
	parts[0].layout.Metadata = titleOnly(parts[0].layout.Metadata)
	return &mp3TracksPrepared{
		src:      src,
		tag:      tag,
		tracks:   tracks,
		parts:    parts,
		starts:   models.TrackStarts(tracks),
		chapters: sortedChapters(file.Chapters),
		width:    max(2, len(strconv.Itoa(len(tracks)))),
		name:     zipEntryTitle(tag.Album),
	}, nil
}

// trackPart is what preparation learned of one Track.
type trackPart struct {
	layout  *mp3.Layout
	size    int64
	modTime time.Time
}

// readTrackPart reads track's tags and finds its audio, through src for the
// first Track.
func readTrackPart(ctx context.Context, track *models.FileTrack, first bool, src Source) (trackPart, error) {
	info, err := os.Stat(track.Filepath)
	if err != nil {
		return trackPart{}, errors.WithStack(err)
	}
	if first {
		layout, err := mp3.ReadLayout(ctx, src, src.Size())
		return trackPart{layout: layout, size: src.Size(), modTime: info.ModTime()}, err
	}
	f, err := OpenSource(track.Filepath)
	if err != nil {
		return trackPart{}, err
	}
	defer f.Close()
	layout, err := mp3.ReadLayout(ctx, f, f.Size())
	if layout != nil {
		layout.Metadata = titleOnly(layout.Metadata)
	}
	return trackPart{layout: layout, size: f.Size(), modTime: f.modTime}, err
}

// titleOnly keeps only the title tag of a Track's tags, all a Track's zip
// entry needs of them once the File's tag is made, so a long rip with art
// in every Track isn't held in memory.
func titleOnly(meta *mediafile.ParsedMetadata) *mediafile.ParsedMetadata {
	if meta == nil {
		return nil
	}
	return &mediafile.ParsedMetadata{TrackTitle: meta.TrackTitle}
}

type mp3TracksPrepared struct {
	src    Source
	tag    *mp3.Tag
	tracks []*models.FileTrack
	parts  []trackPart
	// starts are where each Track starts in the File, in seconds.
	starts   []float64
	chapters []*models.Chapter
	// width is how many digits a Track's number is padded to, and name the
	// title after it.
	width int
	name  string
}

func (p *mp3TracksPrepared) Size() (int64, bool) {
	return 0, false
}

// Write writes the zip a Track at a time, opening each Track only while it
// is copied and checking it hasn't changed since preparation.
func (p *mp3TracksPrepared) Write(ctx context.Context, w io.Writer) error {
	zw := zip.NewWriter(w)
	for i := range p.tracks {
		if err := p.writeTrack(ctx, zw, i); err != nil {
			var genErr *GenerationError
			if errors.As(err, &genErr) {
				return err
			}
			return NewGenerationError(models.FileTypeMP3, err, fmt.Sprintf("failed to write Track %d", i+1))
		}
	}
	if err := zw.Close(); err != nil {
		return NewGenerationError(models.FileTypeMP3, err, "failed to write file")
	}
	return nil
}

func (p *mp3TracksPrepared) writeTrack(ctx context.Context, zw *zip.Writer, i int) error {
	if i == 0 {
		return p.copyTrack(ctx, zw, i, p.src)
	}
	part := p.parts[i]
	f, err := OpenSource(p.tracks[i].Filepath)
	if err != nil {
		return err
	}
	defer f.Close()
	changed := fmt.Sprintf("Track %d changed on disk while it was being sent", i+1)
	if f.Size() != part.size || !f.modTime.Equal(part.modTime) {
		return NewGenerationError(models.FileTypeMP3, nil, changed)
	}
	if err := p.copyTrack(ctx, zw, i, f); err != nil {
		return err
	}
	if err := f.Unchanged(); err != nil {
		return NewGenerationError(models.FileTypeMP3, err, changed)
	}
	return nil
}

// copyTrack adds Track i to the zip: its new tag, then its audio.
func (p *mp3TracksPrepared) copyTrack(ctx context.Context, zw *zip.Writer, i int, source Source) error {
	track, part := p.tracks[i], p.parts[i]
	start := p.starts[i]
	end := math.Inf(1)
	if i+1 < len(p.starts) {
		end = p.starts[i+1]
	}

	tag := *p.tag
	tag.Track = i + 1
	tag.TrackTotal = len(p.tracks)
	tag.Chapters = trackChapters(p.chapters, start, end, track.DurationSeconds)
	tag.Title = trackTitle(tag.Chapters, track, part.layout.Metadata, tag.Album)

	name := fmt.Sprintf("%0*d", p.width, i+1)
	if p.name != "" {
		name += " - " + p.name
	}
	entry, err := zw.CreateHeader(&zip.FileHeader{Name: name + ".mp3", Method: zip.Store, Modified: part.modTime})
	if err != nil {
		return errors.WithStack(err)
	}
	if _, err := entry.Write(tag.Encode()); err != nil {
		return errors.WithStack(err)
	}
	audio := io.NewSectionReader(source, part.layout.AudioStart, part.layout.AudioEnd-part.layout.AudioStart)
	return copyContext(ctx, entry, audio)
}

// trackTitle names a Track of a zip: by the chapter it starts in, else by
// its own title tag, else by the File's title.
func trackTitle(chapters []mp3.Chapter, track *models.FileTrack, meta *mediafile.ParsedMetadata, album string) string {
	if len(chapters) > 0 && chapters[0].Start == 0 && chapters[0].Title != "" {
		return chapters[0].Title
	}
	if track.Title != nil && *track.Title != "" {
		return *track.Title
	}
	if meta != nil && meta.TrackTitle != "" {
		return meta.TrackTitle
	}
	return album
}

// maxEntryTitleBytes keeps a zip entry's name well inside the 255 bytes a
// filesystem allows.
const maxEntryTitleBytes = 200

// zipEntryTitle is title made safe for a filename, cut short on a character
// boundary when it is too long.
func zipEntryTitle(title string) string {
	name := filenames.Clean(title)
	for len(name) > maxEntryTitleBytes {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// mp3BookTag builds the tag every MP3 of a File carries: Shisho's metadata,
// and where Shisho has none, some of what src, the first Track's tags, says.
// Subtitle, authors, narrators, publisher, release date, URL and identifiers
// come from Shisho alone, so ones the user removed don't come back.
func mp3BookTag(book *models.Book, file *models.File, src *mediafile.ParsedMetadata) (*mp3.Tag, error) {
	if src == nil {
		src = &mediafile.ParsedMetadata{}
	}
	// The source's values stay where Shisho has none, unless the user
	// cleared them.
	src = withoutCleared(src, models.ClearedFieldsOf(book, file))
	tag := &mp3.Tag{
		Album:           file.ResolveTitle(book.Title),
		Genres:          src.Genres,
		Tags:            src.Tags,
		Description:     src.Description,
		Artists:         sortedAuthorNames(book.Authors),
		Composers:       sortedNarratorNames(file.Narrators),
		ReleaseDate:     file.ReleaseDate,
		Series:          src.Series,
		SeriesNumber:    src.SeriesNumber,
		SeriesNumberEnd: src.SeriesNumberEnd,
		Cover:           src.CoverData,
		CoverMimeType:   src.CoverMimeType,
	}
	if src.Language != nil {
		tag.Language = *src.Language
	}
	for _, id := range file.Identifiers {
		setIdentifier(tag, id.Type, id.Value)
	}
	if book.Subtitle != nil {
		tag.Subtitle = *book.Subtitle
	}
	var genres []string
	for _, bg := range book.BookGenres {
		if bg.Genre != nil {
			genres = append(genres, bg.Genre.Name)
		}
	}
	if len(genres) > 0 {
		tag.Genres = genres
	}
	var tags []string
	for _, bt := range book.BookTags {
		if bt.Tag != nil {
			tags = append(tags, bt.Tag.Name)
		}
	}
	if len(tags) > 0 {
		tag.Tags = tags
	}
	if book.Description != nil && *book.Description != "" {
		tag.Description = *book.Description
	}
	if file.Publisher != nil {
		tag.Publisher = file.Publisher.Name
	}
	if file.URL != nil {
		tag.URL = *file.URL
	}
	if file.Language != nil && *file.Language != "" {
		tag.Language = *file.Language
	}
	if len(book.BookSeries) > 0 {
		series := slices.Clone(book.BookSeries)
		sort.SliceStable(series, func(i, j int) bool { return series[i].SortOrder < series[j].SortOrder })
		if series[0].Series != nil {
			tag.Series = series[0].Series.Name
			tag.SeriesNumber = series[0].SeriesNumber
			tag.SeriesNumberEnd = series[0].SeriesNumberEnd
		}
	}

	cover, mimeType, err := readFileCover(file)
	if err != nil {
		return nil, NewGenerationError(models.FileTypeMP3, err, "failed to load cover image")
	}
	if cover != nil {
		tag.Cover, tag.CoverMimeType = cover, mimeType
	}
	return tag, nil
}

// withoutCleared returns a copy of the metadata a scan read from a source
// without the fields the user cleared, for a generator that keeps the rest.
func withoutCleared(src *mediafile.ParsedMetadata, cleared models.ClearedFields) *mediafile.ParsedMetadata {
	out := *src
	if cleared.Description {
		out.Description = ""
	}
	if cleared.Series {
		out.Series, out.SeriesNumber, out.SeriesNumberEnd = "", nil, nil
	}
	if cleared.Genres {
		out.Genres = nil
	}
	if cleared.Tags {
		out.Tags = nil
	}
	if cleared.Language {
		out.Language = nil
	}
	return &out
}

// setIdentifier puts an identifier the tag has a frame for in it.
func setIdentifier(tag *mp3.Tag, typ, value string) {
	switch identifiers.Type(typ) {
	case identifiers.TypeASIN:
		tag.ASIN = value
	case identifiers.TypeISBN13:
		tag.ISBN = value
	case identifiers.TypeISBN10:
		if tag.ISBN == "" {
			tag.ISBN = value
		}
	case identifiers.TypeUUID, identifiers.TypeGoodreads, identifiers.TypeGoogle, identifiers.TypeOther, identifiers.TypeUnknown:
		// ID3 has no frame players read for these.
	}
}

func sortedAuthorNames(authors []*models.Author) []string {
	sorted := slices.Clone(authors)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].SortOrder < sorted[j].SortOrder })
	var names []string
	for _, a := range sorted {
		if a.Person != nil {
			names = append(names, a.Person.Name)
		}
	}
	return names
}

func sortedNarratorNames(narrators []*models.Narrator) []string {
	sorted := slices.Clone(narrators)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].SortOrder < sorted[j].SortOrder })
	var names []string
	for _, n := range sorted {
		if n.Person != nil {
			names = append(names, n.Person.Name)
		}
	}
	return names
}

// readFileCover reads the File's cover from disk, returning nil when it has
// none or the image is gone, so the source's own cover stays.
func readFileCover(file *models.File) ([]byte, string, error) {
	if file.CoverImageFilename == nil || *file.CoverImageFilename == "" {
		return nil, "", nil
	}
	path := covers.FileCoverPath(file)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", errors.WithStack(err)
	}
	if file.CoverMimeType != nil && *file.CoverMimeType != "" {
		return data, *file.CoverMimeType, nil
	}
	if ext := filepath.Ext(path); ext == ".png" {
		return data, "image/png", nil
	}
	return data, "image/jpeg", nil
}

// fileDuration is the File's length in seconds, 0 when unknown.
func fileDuration(file *models.File) float64 {
	if file.AudiobookDurationSeconds != nil {
		return *file.AudiobookDurationSeconds
	}
	var total float64
	for _, t := range file.Tracks {
		total += t.DurationSeconds
	}
	return total
}

// sortedChapters returns chapters by start time, ties by SortOrder, as the
// M4B generator orders them.
func sortedChapters(chapters []*models.Chapter) []*models.Chapter {
	sorted := slices.Clone(chapters)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := chapterStartMs(sorted[i]), chapterStartMs(sorted[j])
		if a != b {
			return a < b
		}
		return sorted[i].SortOrder < sorted[j].SortOrder
	})
	return sorted
}

func chapterStartMs(ch *models.Chapter) int64 {
	if ch.StartTimestampMs == nil {
		return 0
	}
	return *ch.StartTimestampMs
}

// boundarySlackMs is how close before a Track's start a chapter may start
// and still count as starting with the Track: chapter times are rounded to
// milliseconds, and Track lengths add up in floating point.
const boundarySlackMs = 500

// trackChapters returns the chapters, sorted by start, that fall in the
// Track from start to end (seconds in the File), in the Track's own times.
// A Track that starts in the middle of a chapter opens with that chapter.
// duration is the Track's length in seconds, which ends its last chapter.
func trackChapters(chapters []*models.Chapter, start, end, duration float64) []mp3.Chapter {
	startMs := int64(math.Round(start * 1000))
	endMs := int64(math.MaxInt64)
	if !math.IsInf(end, 1) {
		endMs = int64(math.Round(end*1000)) - boundarySlackMs
	}
	var out []mp3.Chapter
	for i, ch := range chapters {
		at := chapterStartMs(ch)
		if at >= endMs {
			break
		}
		next := int64(math.MaxInt64)
		if i+1 < len(chapters) {
			next = chapterStartMs(chapters[i+1])
		}
		if at < startMs && next <= startMs {
			continue
		}
		local := max(at-startMs, 0)
		out = append(out, mp3.Chapter{Title: ch.Title, Start: time.Duration(local) * time.Millisecond})
	}
	trackEnd := time.Duration(duration * float64(time.Second))
	for i := range out {
		if i+1 < len(out) {
			out[i].End = out[i+1].Start
		} else {
			out[i].End = max(trackEnd, out[i].Start)
		}
	}
	return out
}

// sourceChapters turns the chapters a source's tag holds into chapters to
// write again, ending each where the next starts.
func sourceChapters(parsed []mediafile.ParsedChapter, duration float64) []mp3.Chapter {
	out := make([]mp3.Chapter, 0, len(parsed))
	for _, ch := range parsed {
		var start int64
		if ch.StartTimestampMs != nil {
			start = *ch.StartTimestampMs
		}
		out = append(out, mp3.Chapter{Title: ch.Title, Start: time.Duration(start) * time.Millisecond})
	}
	end := time.Duration(duration * float64(time.Second))
	for i := range out {
		if i+1 < len(out) {
			out[i].End = out[i+1].Start
		} else {
			out[i].End = max(end, out[i].Start)
		}
	}
	return out
}

// copyContext copies r to w, stopping between chunks once ctx ends.
func copyContext(ctx context.Context, w io.Writer, r io.Reader) error {
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return errors.WithStack(err)
		}
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return errors.WithStack(werr)
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errors.WithStack(err)
		}
	}
}
