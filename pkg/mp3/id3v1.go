package mp3

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

const id3v1Size = 128

// id3v1Tag is an ID3v1 or v1.1 tag, the fixed 128 bytes at the end of a file.
type id3v1Tag struct {
	title   string
	artist  string
	album   string
	year    string
	comment string
	track   *int
	genre   string
}

// parseID3v1 parses the last 128 bytes of a file, reporting false when they
// aren't an ID3v1 tag.
func parseID3v1(b []byte) (*id3v1Tag, bool) {
	if len(b) != id3v1Size || string(b[:3]) != "TAG" {
		return nil, false
	}
	tag := &id3v1Tag{
		title:  id3v1String(b[3:33]),
		artist: id3v1String(b[33:63]),
		album:  id3v1String(b[63:93]),
		year:   id3v1String(b[93:97]),
	}
	comment := b[97:127]
	// ID3v1.1 keeps the track number in the comment's last byte, after a NUL.
	if comment[28] == 0 && comment[29] != 0 {
		track := int(comment[29])
		tag.track = &track
		comment = comment[:28]
	}
	tag.comment = id3v1String(comment)
	if name, ok := id3v1GenreName(int(b[127])); ok {
		tag.genre = name
	}
	return tag, true
}

// id3v1String decodes a fixed-width ID3v1 field: Latin-1, padded with NULs
// or spaces.
func id3v1String(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(decodeLatin1(b))
}

// id3v1Genres are the ID3v1 genres with the Winamp extensions, by index.
var id3v1Genres = []string{
	"Blues", "Classic Rock", "Country", "Dance", "Disco", "Funk", "Grunge",
	"Hip-Hop", "Jazz", "Metal", "New Age", "Oldies", "Other", "Pop", "R&B",
	"Rap", "Reggae", "Rock", "Techno", "Industrial", "Alternative", "Ska",
	"Death Metal", "Pranks", "Soundtrack", "Euro-Techno", "Ambient",
	"Trip-Hop", "Vocal", "Jazz+Funk", "Fusion", "Trance", "Classical",
	"Instrumental", "Acid", "House", "Game", "Sound Clip", "Gospel",
	"Noise", "AlternRock", "Bass", "Soul", "Punk", "Space", "Meditative",
	"Instrumental Pop", "Instrumental Rock", "Ethnic", "Gothic", "Darkwave",
	"Techno-Industrial", "Electronic", "Pop-Folk", "Eurodance", "Dream",
	"Southern Rock", "Comedy", "Cult", "Gangsta", "Top 40", "Christian Rap",
	"Pop/Funk", "Jungle", "Native American", "Cabaret", "New Wave",
	"Psychadelic", "Rave", "Showtunes", "Trailer", "Lo-Fi", "Tribal",
	"Acid Punk", "Acid Jazz", "Polka", "Retro", "Musical", "Rock & Roll",
	"Hard Rock", "Folk", "Folk-Rock", "National Folk", "Swing", "Fast Fusion",
	"Bebob", "Latin", "Revival", "Celtic", "Bluegrass", "Avantgarde",
	"Gothic Rock", "Progressive Rock", "Psychedelic Rock", "Symphonic Rock",
	"Slow Rock", "Big Band", "Chorus", "Easy Listening", "Acoustic",
	"Humour", "Speech", "Chanson", "Opera", "Chamber Music", "Sonata",
	"Symphony", "Booty Bass", "Primus", "Porn Groove", "Satire", "Slow Jam",
	"Club", "Tango", "Samba", "Folklore", "Ballad", "Power Ballad",
	"Rhythmic Soul", "Freestyle", "Duet", "Punk Rock", "Drum Solo",
	"A capella", "Euro-House", "Dance Hall", "Goa", "Drum & Bass",
	"Club-House", "Hardcore Techno", "Terror", "Indie", "BritPop",
	"Negerpunk", "Polsk Punk", "Beat", "Christian Gangsta Rap", "Heavy Metal",
	"Black Metal", "Crossover", "Contemporary Christian", "Christian Rock",
	"Merengue", "Salsa", "Thrash Metal", "Anime", "Jpop", "Synthpop",
	"Abstract", "Art Rock", "Baroque", "Bhangra", "Big Beat", "Breakbeat",
	"Chillout", "Downtempo", "Dub", "EBM", "Eclectic", "Electro",
	"Electroclash", "Emo", "Experimental", "Garage", "Global", "IDM",
	"Illbient", "Industro-Goth", "Jam Band", "Krautrock", "Leftfield",
	"Lounge", "Math Rock", "New Romantic", "Nu-Breakz", "Post-Punk",
	"Post-Rock", "Psytrance", "Shoegaze", "Space Rock", "Trop Rock",
	"World Music", "Neoclassical", "Audiobook", "Audio Theatre",
	"Neue Deutsche Welle", "Podcast", "Indie Rock", "G-Funk", "Dubstep",
	"Garage Rock", "Psybient",
}

// id3v1GenreName returns the name of ID3v1 genre index (0-based, with the
// Winamp extensions), reporting false for an index with no genre.
func id3v1GenreName(index int) (string, bool) {
	if index < 0 || index >= len(id3v1Genres) {
		return "", false
	}
	return id3v1Genres[index], true
}

var genreRefPattern = regexp.MustCompile(`^\((\d+|RX|CR)\)`)

// resolveGenre turns a TCON value into genre names. ID3v2.3 writes ID3v1
// genres as "(12)", optionally followed by a refinement ("(12)Other"), and
// "((" escapes a literal parenthesis; ID3v2.4 writes the bare number. A
// refinement wins over the numbers before it.
func resolveGenre(value string) []string {
	value = strings.TrimSpace(value)
	if n, err := strconv.Atoi(value); err == nil {
		if name, ok := id3v1GenreName(n); ok {
			return []string{name}
		}
		return nil
	}
	switch value {
	case "RX":
		return []string{"Remix"}
	case "CR":
		return []string{"Cover"}
	}

	var refs []string
	rest := value
	for {
		m := genreRefPattern.FindStringSubmatch(rest)
		if m == nil {
			break
		}
		rest = rest[len(m[0]):]
		switch m[1] {
		case "RX":
			refs = append(refs, "Remix")
		case "CR":
			refs = append(refs, "Cover")
		default:
			n, _ := strconv.Atoi(m[1])
			if name, ok := id3v1GenreName(n); ok {
				refs = append(refs, name)
			}
		}
	}
	rest = strings.TrimSpace(strings.ReplaceAll(rest, "((", "("))
	if rest != "" {
		return []string{rest}
	}
	return refs
}
