// Package mp3 reads MP3 files: their ID3v2 and ID3v1 tags and the MPEG
// audio stream's properties. It reads the tags and the first audio frames,
// and walks the frame headers for a duration only when the file has no
// Xing, Info, or VBRI header; it never holds the audio in memory.
package mp3

import (
	"context"
	"encoding/binary"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/htmlutil"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
)

// Parse reads an MP3 file's metadata and audio properties.
func Parse(path string) (*mediafile.ParsedMetadata, error) {
	return ParseContext(context.Background(), path)
}

// ParseContext is Parse with cancellation support.
//
// Title and Album are the album (TALB) and TrackTitle the file's own title
// (TIT2): which names the book is the caller's call, since a File of several
// Tracks shares one album but each Track has its own title.
func ParseContext(ctx context.Context, path string) (*mediafile.ParsedMetadata, error) {
	if err := ctx.Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return parseReader(ctx, f, info.Size())
}

func parseReader(ctx context.Context, r io.ReaderAt, size int64) (*mediafile.ParsedMetadata, error) {
	v2, audioStart, err := readID3v2(r, size)
	if err != nil {
		return nil, err
	}

	audioEnd := size
	var v1 *id3v1Tag
	if size-audioStart >= id3v1Size {
		tail := make([]byte, id3v1Size)
		if _, err := r.ReadAt(tail, size-id3v1Size); err != nil {
			return nil, errors.WithStack(err)
		}
		if tag, ok := parseID3v1(tail); ok {
			v1 = tag
			audioEnd -= id3v1Size
		}
	}
	audioEnd, err = skipAPETag(r, audioStart, audioEnd)
	if err != nil {
		return nil, err
	}

	audio, err := readAudio(ctx, r, audioStart, audioEnd)
	if err != nil {
		return nil, err
	}

	meta := mapTags(v2, v1)
	meta.DataSource = models.DataSourceMP3Metadata
	meta.Codec = audio.codec
	meta.SampleRateHz = audio.sampleRate
	meta.Channels = audio.channels
	meta.Duration = audio.duration
	meta.BitrateBps = audio.bitrate
	return meta, nil
}

// apeFooterSize is the size of an APEv2 tag's footer (and of its header).
const apeFooterSize = 32

// skipAPETag returns where the audio ends when an APEv2 tag sits at end.
func skipAPETag(r io.ReaderAt, start, end int64) (int64, error) {
	if end-start < apeFooterSize {
		return end, nil
	}
	footer := make([]byte, apeFooterSize)
	if _, err := r.ReadAt(footer, end-apeFooterSize); err != nil {
		return 0, errors.WithStack(err)
	}
	if string(footer[:8]) != "APETAGEX" {
		return end, nil
	}
	// The size counts the items and the footer; a header, when flagged,
	// comes on top.
	tagSize := int64(binary.LittleEndian.Uint32(footer[12:16]))
	if binary.LittleEndian.Uint32(footer[20:24])&(1<<31) != 0 {
		tagSize += apeFooterSize
	}
	if tagSize > end-start {
		return end, nil
	}
	return end - tagSize, nil
}

// mapTags maps the tags onto ParsedMetadata, filling a field from ID3v1
// only when ID3v2 doesn't have it.
func mapTags(v2 *id3v2Tag, v1 *id3v1Tag) *mediafile.ParsedMetadata {
	if v1 == nil {
		v1 = &id3v1Tag{}
	}
	meta := &mediafile.ParsedMetadata{}

	meta.Title = firstNonEmpty(v2.firstText("TALB"), v1.album)
	meta.Album = meta.Title
	meta.TrackTitle = firstNonEmpty(v2.firstText("TIT2"), v1.title)

	authors := splitValues(v2.text("TPE1"))
	if len(authors) == 0 {
		authors = splitValues(v2.text("TPE2"))
	}
	if len(authors) == 0 && v1.artist != "" {
		authors = []string{v1.artist}
	}
	for _, name := range authors {
		meta.Authors = append(meta.Authors, mediafile.ParsedAuthor{Name: name})
	}
	meta.Narrators = splitValues(v2.text("TCOM"))

	for _, value := range splitValues(v2.text("TCON")) {
		for _, genre := range resolveGenre(value) {
			if !containsFold(meta.Genres, genre) {
				meta.Genres = append(meta.Genres, genre)
			}
		}
	}
	if len(meta.Genres) == 0 && v1.genre != "" {
		meta.Genres = []string{v1.genre}
	}

	meta.Tags = splitValues([]string{v2.userText("TAGS")})

	description := firstNonEmpty(v2.comment(), v2.userText("DESCRIPTION", "comment"), v1.comment)
	meta.Description = htmlutil.StripTags(description)
	meta.Publisher = v2.firstText("TPUB")
	meta.URL = v2.link("WOAF")
	meta.ReleaseDate = releaseDate(v2, v1)
	meta.Language = mediafile.NormalizeLanguage(v2.firstText("TLAN"))

	series := v2.series()
	meta.Series = series.series
	meta.SeriesNumber = series.number
	meta.SeriesNumberEnd = series.numberEnd

	if asin := v2.userText("ASIN", "AUDIBLE_ASIN"); asin != "" {
		meta.Identifiers = append(meta.Identifiers, mediafile.ParsedIdentifier{Type: string(identifiers.TypeASIN), Value: asin})
	}
	if isbn := v2.userText("ISBN"); isbn != "" {
		if typ := identifiers.DetectType(isbn, "ISBN"); typ != identifiers.TypeUnknown {
			meta.Identifiers = append(meta.Identifiers, mediafile.ParsedIdentifier{
				Type:  string(typ),
				Value: identifiers.NormalizeValue(string(typ), isbn),
			})
		}
	}

	meta.DiscNumber = parsePosition(v2.firstText("TPOS"))
	meta.TrackNumber = parsePosition(v2.firstText("TRCK"))
	if meta.TrackNumber == nil {
		meta.TrackNumber = v1.track
	}

	meta.CoverData, meta.CoverMimeType = v2.cover()

	for _, ch := range v2.chapters() {
		start := ch.startMs
		meta.Chapters = append(meta.Chapters, mediafile.ParsedChapter{
			Title:            ch.title,
			StartTimestampMs: &start,
		})
	}
	return meta
}

// splitValues splits each value on ";", which taggers writing ID3v2.3 (no
// NUL-separated values) use between names. It doesn't split on "," or "/",
// which appear inside names.
func splitValues(values []string) []string {
	var out []string
	for _, v := range values {
		for _, part := range strings.Split(v, ";") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func containsFold(values []string, s string) bool {
	for _, v := range values {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// parsePosition reads a TRCK or TPOS value, "3" or "3/12", as its number.
func parsePosition(s string) *int {
	number, _, _ := strings.Cut(s, "/")
	n, err := strconv.Atoi(strings.TrimSpace(number))
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// releaseDate reads the release date: TDRL (v2.4 release time), TDRC
// (v2.4 recording time), TYER with TDAT (v2.3), then the ID3v1 year.
func releaseDate(v2 *id3v2Tag, v1 *id3v1Tag) *time.Time {
	for _, id := range []string{"TDRL", "TDRC"} {
		if t := parseDate(v2.firstText(id)); t != nil {
			return t
		}
	}
	if year := v2.firstText("TYER"); year != "" {
		// TDAT is DDMM.
		if date := v2.firstText("TDAT"); len(date) == 4 && len(year) == 4 {
			if t := parseDate(year + "-" + date[2:] + "-" + date[:2]); t != nil {
				return t
			}
		}
		if t := parseDate(year); t != nil {
			return t
		}
	}
	return parseDate(v1.year)
}

// dateFormats are the ID3v2.4 timestamp precisions plus RFC 3339.
var dateFormats = []string{
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
	"2006-01-02T15",
	"2006-01-02",
	"2006-01",
	"2006",
}

func parseDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, format := range dateFormats {
		if t, err := time.Parse(format, s); err == nil {
			return &t
		}
	}
	return nil
}
