package testgen

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"unicode/utf16"
)

// MP3Options configures the generated MP3 file. ffmpeg writes the ID3v2
// tag; the fields name the frame each one fills.
type MP3Options struct {
	Title       string // TIT2
	Album       string // TALB
	Artist      string // TPE1
	AlbumArtist string // TPE2
	Composer    string // TCOM
	Genre       string // TCON; with ID3v1Only, an ID3v1 genre index such as "12"
	Date        string // TYER and TDAT in ID3v2.3, TDRC in v2.4
	Publisher   string // TPUB
	// Comment is written as a COMM frame with an empty description, which
	// ffmpeg can't write (it puts a comment in TXXX "comment").
	Comment    string
	Grouping   string // TIT1
	Series     string // TXXX SERIES
	SeriesPart string // TXXX SERIES-PART
	Language   string // TLAN, e.g. "eng"
	Track      string // TRCK, e.g. "3/12"
	Disc       string // TPOS, e.g. "1/2"
	Duration   float64
	HasCover   bool // a PNG front cover (APIC picture type 3)
	// Chapters become CHAP frames under a CTOC.
	Chapters   []M4BChapter
	SampleRate int // defaults to 44100
	Channels   int // defaults to 1
	// VBR encodes with LAME's variable bitrate mode, which writes a Xing
	// header; constant bitrate writes an Info header.
	VBR bool
	// NoXing leaves out the Xing/Info header, so only a walk of the frames
	// gives the duration.
	NoXing bool
	// ID3v1Only writes no ID3v2 tag and an ID3v1.1 tag at the end holding
	// Title, Artist, Album, Date (the year), Comment, Track, and Genre.
	ID3v1Only bool
	// ID3v2Version is 3 (the default) or 4.
	ID3v2Version int
}

// GenerateMP3 creates an MP3 file at dir/filename with libmp3lame, a short
// sine tone, and ID3 tags from opts, and returns its path. It needs ffmpeg:
// a test skips without it.
func GenerateMP3(t TB, dir, filename string, opts MP3Options) string {
	t.Helper()
	if !FFmpegAvailable() {
		if skipper, ok := t.(interface{ Skip(args ...any) }); ok {
			skipper.Skip("ffmpeg not available, skipping MP3 test")
		}
		t.Fatalf("ffmpeg is needed to make an MP3")
	}

	path := filepath.Join(dir, filename)
	work := scratchDir(t)

	duration := opts.Duration
	if duration <= 0 {
		duration = 1.0
	}
	durationArg := strconv.FormatFloat(duration, 'f', -1, 64)
	sampleRate := opts.SampleRate
	if sampleRate <= 0 {
		sampleRate = 44100
	}
	channels := opts.Channels
	if channels <= 0 {
		channels = 1
	}
	id3Version := opts.ID3v2Version
	if id3Version == 0 {
		id3Version = 3
	}

	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi",
		"-i", "sine=frequency=440:sample_rate=" + strconv.Itoa(sampleRate) + ":duration=" + durationArg,
	}
	nextInput := 1
	coverInput, chaptersInput := -1, -1
	if opts.HasCover && !opts.ID3v1Only {
		coverPath := filepath.Join(work, "cover.png")
		if err := os.WriteFile(coverPath, generateImage(t, "image/png"), 0600); err != nil {
			t.Fatalf("failed to write temp cover: %v", err)
		}
		args = append(args, "-i", coverPath)
		coverInput = nextInput
		nextInput++
	}
	if len(opts.Chapters) > 0 && !opts.ID3v1Only {
		metadataPath := filepath.Join(work, "ffmetadata.txt")
		if err := os.WriteFile(metadataPath, []byte(buildFFMetadata(opts.Chapters, duration)), 0600); err != nil {
			t.Fatalf("failed to write ffmetadata file: %v", err)
		}
		args = append(args, "-i", metadataPath)
		chaptersInput = nextInput
	}

	args = append(args, "-y", "-t", durationArg, "-map", "0:a")
	if coverInput >= 0 {
		args = append(args,
			"-map", strconv.Itoa(coverInput)+":v",
			"-c:v", "png",
			"-disposition:v:0", "attached_pic",
			"-metadata:s:v", "comment=Cover (front)",
		)
	}
	if chaptersInput >= 0 {
		args = append(args, "-map_metadata", strconv.Itoa(chaptersInput))
	}

	args = append(args, "-c:a", "libmp3lame", "-ar", strconv.Itoa(sampleRate), "-ac", strconv.Itoa(channels))
	if opts.VBR {
		args = append(args, "-q:a", "9")
	} else {
		args = append(args, "-b:a", "32k")
	}
	if opts.NoXing {
		args = append(args, "-write_xing", "0")
	}

	if opts.ID3v1Only {
		args = append(args, "-id3v2_version", "0")
	} else {
		args = append(args, "-id3v2_version", strconv.Itoa(id3Version))
		for _, kv := range [][2]string{
			{"title", opts.Title},
			{"album", opts.Album},
			{"artist", opts.Artist},
			{"album_artist", opts.AlbumArtist},
			{"composer", opts.Composer},
			{"genre", opts.Genre},
			{"date", opts.Date},
			{"publisher", opts.Publisher},
			{"TIT1", opts.Grouping},
			{"SERIES", opts.Series},
			{"SERIES-PART", opts.SeriesPart},
			{"language", opts.Language},
			{"track", opts.Track},
			{"disc", opts.Disc},
		} {
			if kv[1] != "" {
				args = append(args, "-metadata", kv[0]+"="+kv[1])
			}
		}
	}
	args = append(args, path)

	cmd := exec.CommandContext(t.Context(), "ffmpeg", args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg failed: %v\nOutput: %s", err, output)
	}

	switch {
	case opts.ID3v1Only:
		appendID3v1(t, path, opts)
	case opts.Comment != "":
		insertCOMM(t, path, opts.Comment)
	}
	return path
}

// scratchDir returns a directory for ffmpeg's inputs outside the library
// folder the test scans: the test's own temp dir when t has one.
func scratchDir(t TB) string {
	if tt, ok := t.(interface{ TempDir() string }); ok {
		return tt.TempDir()
	}
	dir, err := os.MkdirTemp("", "testgen-mp3-*")
	if err != nil {
		t.Fatalf("failed to create scratch dir: %v", err)
	}
	if c, ok := t.(interface{ Cleanup(f func()) }); ok {
		c.Cleanup(func() { _ = os.RemoveAll(dir) })
	}
	return dir
}

// appendID3v1 appends an ID3v1.1 tag, which ffmpeg's own writer fills only
// partly (its keys are renamed for ID3v2 before the ID3v1 writer looks).
func appendID3v1(t TB, path string, opts MP3Options) {
	t.Helper()
	var tag [128]byte
	copy(tag[:], "TAG")
	copy(tag[3:33], opts.Title)
	copy(tag[33:63], opts.Artist)
	copy(tag[63:93], opts.Album)
	copy(tag[93:97], opts.Date)
	copy(tag[97:125], opts.Comment)
	// Byte 125 stays NUL, marking byte 126 as the v1.1 track number.
	tag[126] = id3v1Number(t, "track", opts.Track, 1, 0)
	tag[127] = id3v1Number(t, "genre", opts.Genre, 0, 255)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("failed to open MP3: %v", err)
	}
	defer f.Close()
	if _, err := f.Write(tag[:]); err != nil {
		t.Fatalf("failed to append ID3v1 tag: %v", err)
	}
}

// insertCOMM adds a COMM frame with an empty description to the start of
// the file's ID3v2 tag.
func insertCOMM(t TB, path, comment string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read MP3: %v", err)
	}
	if len(data) < 10 || string(data[:3]) != "ID3" {
		t.Fatalf("MP3 has no ID3v2 tag to add a comment to")
	}
	major := data[3]
	tagSize := int(data[6])<<21 | int(data[7])<<14 | int(data[8])<<7 | int(data[9])

	// UTF-16 with a byte order mark, which both v2.3 and v2.4 allow.
	var body bytes.Buffer
	body.WriteByte(1)
	body.WriteString("eng")
	body.Write([]byte{0xFF, 0xFE, 0, 0}) // empty description
	body.Write([]byte{0xFF, 0xFE})
	for _, u := range utf16.Encode([]rune(comment)) {
		_ = binary.Write(&body, binary.LittleEndian, u)
	}

	frame := make([]byte, 10, 10+body.Len())
	copy(frame, "COMM")
	if major == 4 {
		putSyncsafe(frame[4:8], body.Len())
	} else {
		// #nosec G115 -- a test comment is far below 4 GiB.
		binary.BigEndian.PutUint32(frame[4:8], uint32(body.Len()))
	}
	frame = append(frame, body.Bytes()...)

	out := make([]byte, 0, len(data)+len(frame))
	out = append(out, data[:10]...)
	putSyncsafe(out[6:10], tagSize+len(frame))
	out = append(out, frame...)
	out = append(out, data[10:]...)
	if err := os.WriteFile(path, out, 0600); err != nil {
		t.Fatalf("failed to write MP3: %v", err)
	}
}

// id3v1Number parses an ID3v1 byte field, fatal outside min to 255, and
// returns unset when value is empty.
func id3v1Number(t TB, field, value string, minimum int, unset byte) byte {
	t.Helper()
	if value == "" {
		return unset
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < minimum || n > 255 {
		t.Fatalf("ID3v1 %s must be a number from %d to 255, got %q", field, minimum, value)
	}
	return byte(n)
}

func putSyncsafe(b []byte, n int) {
	b[0] = byte(n >> 21 & 0x7F)
	b[1] = byte(n >> 14 & 0x7F)
	b[2] = byte(n >> 7 & 0x7F)
	b[3] = byte(n & 0x7F)
}

// SilentMP3 returns the given number of frames of silent MPEG-1 Layer III
// audio (128 kbps, 44.1 kHz, mono, about 26 ms each) with no tag. A frame of
// zero side information and main data decodes as silence, so it needs no
// encoder, and the MP3 parser and generators accept it without ffmpeg.
func SilentMP3(frames int) []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xFF, 0xFB, 0x90, 0xC0})
	return bytes.Repeat(frame, frames)
}
