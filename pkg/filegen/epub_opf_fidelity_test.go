package filegen

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/epub"
	"github.com/shishobooks/shisho/pkg/mobi"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// epub3FidelityOPF is an EPUB 3 package that uses the attributes opfPackage
// does not model by name: manifest properties (nav, cover-image), itemref
// linear and properties, spine page-progression-direction, the package prefix
// and xml:lang, and a unique-identifier pointing at a dc:identifier id.
const epub3FidelityOPF = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="pub-id" prefix="rendition: http://www.idpf.org/vocab/rendition/#" xml:lang="en">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
    <dc:identifier id="pub-id">urn:uuid:0b5e5b3c-1f4e-4a8e-9c1d-3f7c2a9e8b10</dc:identifier>
    <dc:title id="t1">Source Title</dc:title>
    <dc:language>en</dc:language>
    <meta property="dcterms:modified">2024-01-01T00:00:00Z</meta>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>
    <item id="chapter1" href="chapter1.xhtml" media-type="application/xhtml+xml"/>
    <item id="notes" href="notes.xhtml" media-type="application/xhtml+xml" properties="scripted"/>
  </manifest>
  <spine page-progression-direction="ltr">
    <itemref idref="chapter1" properties="page-spread-right"/>
    <itemref idref="notes" linear="no"/>
  </spine>
</package>`

const epub3FidelityNav = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<head><title>Contents</title></head>
<body>
  <nav epub:type="toc"><ol><li><a href="chapter1.xhtml">Chapter One</a></li></ol></nav>
</body>
</html>`

func createEPUBWithOPF(t *testing.T, path, opf string, extra map[string]string) {
	t.Helper()

	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()

	w := zip.NewWriter(f)
	mw, err := w.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	require.NoError(t, err)
	_, err = mw.Write([]byte("application/epub+zip"))
	require.NoError(t, err)

	files := map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`,
		"content.opf": opf,
	}
	for name, content := range extra {
		files[name] = content
	}
	for _, name := range []string{"META-INF/container.xml", "content.opf"} {
		fw, err := w.Create(name)
		require.NoError(t, err)
		_, err = fw.Write([]byte(files[name]))
		require.NoError(t, err)
		delete(files, name)
	}
	for name, content := range files {
		fw, err := w.Create(name)
		require.NoError(t, err)
		_, err = fw.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
}

// fidelityPackage reads the generated OPF with its own struct so the
// assertions do not depend on what opfPackage happens to model.
type fidelityPackage struct {
	UniqueIdentifier string `xml:"unique-identifier,attr"`
	Prefix           string `xml:"prefix,attr"`
	Lang             string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	Identifiers      []struct {
		ID   string `xml:"id,attr"`
		Text string `xml:",chardata"`
	} `xml:"metadata>identifier"`
	Titles []struct {
		Text string `xml:",chardata"`
		Lang string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	} `xml:"metadata>title"`
	Items []struct {
		ID         string `xml:"id,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine struct {
		PageProgressionDirection string `xml:"page-progression-direction,attr"`
		Itemrefs                 []struct {
			IDRef      string `xml:"idref,attr"`
			Linear     string `xml:"linear,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func generateFidelityEPUB(t *testing.T, file *models.File) (string, fidelityPackage) {
	t.Helper()
	return generateFromOPF(t, epub3FidelityOPF, file)
}

func generateFromOPF(t *testing.T, opf string, file *models.File) (string, fidelityPackage) {
	t.Helper()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.epub")
	createEPUBWithOPF(t, srcPath, opf, map[string]string{
		"nav.xhtml":      epub3FidelityNav,
		"chapter1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>One</p></body></html>`,
		"notes.xhtml":    `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Notes</p></body></html>`,
		"cover.jpg":      "not-really-a-jpeg",
	})
	destPath := filepath.Join(tmpDir, "dest.epub")

	book := &models.Book{
		Title: "Regenerated Title",
		Authors: []*models.Author{
			{SortOrder: 0, Person: &models.Person{Name: "Author"}},
		},
	}
	require.NoError(t, (&EPUBGenerator{}).Generate(context.Background(), srcPath, destPath, book, file))

	raw := readFileFromEPUB(t, destPath, "content.opf")
	var pkg fidelityPackage
	require.NoError(t, xml.Unmarshal(raw, &pkg), "generated OPF must be well-formed:\n%s", raw)
	return destPath, pkg
}

func TestEPUBGenerator_PreservesManifestAndSpineAttributes(t *testing.T) {
	t.Parallel()

	destPath, pkg := generateFidelityEPUB(t, &models.File{FileType: models.FileTypeEPUB})

	props := map[string]string{}
	for _, item := range pkg.Items {
		props[item.ID] = item.Properties
	}
	assert.Equal(t, "nav", props["nav"])
	assert.Equal(t, "cover-image", props["cover"])
	assert.Equal(t, "scripted", props["notes"])

	require.Len(t, pkg.Spine.Itemrefs, 2)
	assert.Equal(t, "ltr", pkg.Spine.PageProgressionDirection)
	assert.Equal(t, "page-spread-right", pkg.Spine.Itemrefs[0].Properties)
	assert.Equal(t, "no", pkg.Spine.Itemrefs[1].Linear)

	assert.Equal(t, "rendition: http://www.idpf.org/vocab/rendition/#", pkg.Prefix)
	assert.Equal(t, "en", pkg.Lang)

	// The nav document is found through properties="nav", so chapters parse
	// from the generated file only when that attribute survives.
	metadata, err := epub.Parse(destPath)
	require.NoError(t, err)
	require.NotEmpty(t, metadata.Chapters)
	assert.Equal(t, "Chapter One", metadata.Chapters[0].Title)
}

func TestEPUBGenerator_GeneratedOPFHasNoMangledNamespaces(t *testing.T) {
	t.Parallel()

	destPath, _ := generateFidelityEPUB(t, &models.File{FileType: models.FileTypeEPUB})
	raw := readFileFromEPUB(t, destPath, "content.opf")

	// Namespace declarations read from the source must not be re-emitted as
	// ordinary attributes, which encoding/xml would print as "_xmlns:..." or
	// as a duplicate xmlns attribute. encoding/xml tolerates duplicate
	// attributes on decode, so check each start tag's raw attribute names.
	assert.NotContains(t, string(raw), "_xmlns")
	dec := xml.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		seen := map[string]bool{}
		for _, attr := range start.Attr {
			key := attr.Name.Space + ":" + attr.Name.Local
			assert.False(t, seen[key], "<%s> repeats attribute %q:\n%s", start.Name.Local, key, raw)
			seen[key] = true
		}
	}
}

func TestEPUBGenerator_KeepsUniqueIdentifierWhenReplacingIdentifiers(t *testing.T) {
	t.Parallel()

	_, pkg := generateFidelityEPUB(t, &models.File{
		FileType: models.FileTypeEPUB,
		Identifiers: []*models.FileIdentifier{
			{Type: "isbn_13", Value: "9780316769488"},
		},
	})

	require.Equal(t, "pub-id", pkg.UniqueIdentifier)
	values := map[string]string{}
	for _, id := range pkg.Identifiers {
		values[id.Text] = id.ID
	}
	assert.Equal(t, "pub-id", values["urn:uuid:0b5e5b3c-1f4e-4a8e-9c1d-3f7c2a9e8b10"],
		"the identifier referenced by unique-identifier must survive with its id")
	assert.Contains(t, values, "9780316769488")
}

func TestEPUBGenerator_DoesNotDuplicateUniqueIdentifierValue(t *testing.T) {
	t.Parallel()

	_, pkg := generateFidelityEPUB(t, &models.File{
		FileType: models.FileTypeEPUB,
		Identifiers: []*models.FileIdentifier{
			{Type: "uuid", Value: "urn:uuid:0b5e5b3c-1f4e-4a8e-9c1d-3f7c2a9e8b10"},
		},
	})

	require.Len(t, pkg.Identifiers, 1)
	assert.Equal(t, "pub-id", pkg.Identifiers[0].ID)
}

// isbnUniqueOPF points unique-identifier at an ISBN, as many publisher EPUBs
// do. The title carries its own xml:lang.
const isbnUniqueOPF = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="pub-id" xml:lang="ja">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
    <dc:identifier id="pub-id">urn:isbn:9780316769488</dc:identifier>
    <dc:title xml:lang="ja">Source Title</dc:title>
    <dc:language>ja</dc:language>
  </metadata>
  <manifest>
    <item id="chapter1" href="chapter1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref idref="chapter1"/>
  </spine>
</package>`

func TestEPUBGenerator_CorrectedISBNReplacesStaleUniqueIdentifier(t *testing.T) {
	t.Parallel()

	_, pkg := generateFromOPF(t, isbnUniqueOPF, &models.File{
		FileType: models.FileTypeEPUB,
		Identifiers: []*models.FileIdentifier{
			{Type: "isbn_13", Value: "9780306406157"},
			{Type: "asin", Value: "B08N5WRWNW"},
		},
	})

	require.Equal(t, "pub-id", pkg.UniqueIdentifier)
	values := map[string]string{}
	for _, id := range pkg.Identifiers {
		values[id.Text] = id.ID
	}
	require.Len(t, values, 2, "the stale ISBN is gone")
	assert.Equal(t, "pub-id", values["9780306406157"], "the user's ISBN takes over the unique identifier")
	// The ASIN gets an id of its own so its EPUB 3 identifier-type
	// refinement has something to point at.
	assert.NotEmpty(t, values["B08N5WRWNW"])
	assert.NotEqual(t, "pub-id", values["B08N5WRWNW"])
}

func TestEPUBGenerator_SameISBNWithURNPrefixIsNotDuplicated(t *testing.T) {
	t.Parallel()

	_, pkg := generateFromOPF(t, isbnUniqueOPF, &models.File{
		FileType:    models.FileTypeEPUB,
		Identifiers: []*models.FileIdentifier{{Type: "isbn_13", Value: "9780316769488"}},
	})

	require.Len(t, pkg.Identifiers, 1)
	assert.Equal(t, "pub-id", pkg.Identifiers[0].ID)
}

// Cleared identifiers leave the unique identifier an EPUB must have, but an
// AZW3 converted from it holds none, and a cleared language is undetermined
// in the package's xml:lang too.
func TestEPUBGenerator_ClearedIdentifiersAndLanguage(t *testing.T) {
	t.Parallel()

	manual := models.DataSourceManual
	cleared := func() *models.File {
		return &models.File{FileType: models.FileTypeEPUB, IdentifierSource: &manual, LanguageSource: &manual}
	}
	destPath, pkg := generateFromOPF(t, isbnUniqueOPF, cleared())
	assertNoNewEPUBCheckErrors(t, filepath.Join(filepath.Dir(destPath), "source.epub"), destPath)
	require.Len(t, pkg.Identifiers, 1)
	assert.Equal(t, "pub-id", pkg.Identifiers[0].ID)
	assert.Equal(t, "und", pkg.Lang)

	azw3Path := filepath.Join(t.TempDir(), "out.azw3")
	gen, err := GeneratorFor(models.FileTypeEPUB, models.FileTypeAZW3)
	require.NoError(t, err)
	require.NoError(t, gen.Generate(context.Background(), destPath, azw3Path, &models.Book{Title: "T"}, cleared()))
	meta, err := mobi.Parse(azw3Path)
	require.NoError(t, err)
	assert.Empty(t, meta.Identifiers)
	assert.Nil(t, meta.Language)
	// Nor does the header's locale, which a reader falls back to: record
	// 0, the KF8 header, starts where the record list's first entry says.
	data, err := os.ReadFile(azw3Path)
	require.NoError(t, err)
	// The PDB record list starts at byte 78 with record 0's offset; the
	// MOBI header's locale sits 92 bytes into that record (pkg/mobi's
	// offLocale).
	header := binary.BigEndian.Uint32(data[78:])
	assert.Zero(t, binary.BigEndian.Uint32(data[header+92:]), "the header's locale")
}

func TestEPUBGenerator_RetitleDropsStaleTitleAttributes(t *testing.T) {
	t.Parallel()

	lang := "en"
	_, pkg := generateFromOPF(t, isbnUniqueOPF, &models.File{
		FileType: models.FileTypeEPUB,
		Language: &lang,
	})

	require.NotEmpty(t, pkg.Titles)
	assert.Equal(t, "Regenerated Title", pkg.Titles[0].Text)
	assert.Empty(t, pkg.Titles[0].Lang, "the source title's xml:lang does not describe the new title")
	assert.Equal(t, "en", pkg.Lang, "the package language follows the file's language")
}

// TestEPUBGenerator_ChapterEditsLeaveOPFAlone checks that writing chapter
// edits into the table of contents changes nothing in the package document.
func TestEPUBGenerator_ChapterEditsLeaveOPFAlone(t *testing.T) {
	t.Parallel()

	// The EPUB 3 source has no dcterms:modified, so the generator stamps the
	// book's UpdatedAt, or the current second when that is zero. Pin it so
	// the two generations can't straddle a second boundary.
	book := coverBook()
	book.UpdatedAt = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	for _, version := range []string{"2.0", "3.0"} {
		plain := zipEntries(t, generateVersioned(t, tocEPUB(version), book, nil, nil, ""))
		file := &models.File{FileType: models.FileTypeEPUB, Chapters: storedChapters(editedTOC(version))}
		edited := zipEntries(t, generateVersioned(t, tocEPUB(version), book, file, nil, ""))
		assert.Equal(t, string(plain["OEBPS/content.opf"]), string(edited["OEBPS/content.opf"]), version)
		assert.NotEqual(t, string(plain["OEBPS/toc.ncx"]), string(edited["OEBPS/toc.ncx"]), version)
	}
}

// subtitleOPF is a package with the given titles and title-type
// refinements, and a manifest item with the given extra id, if any.
func subtitleOPF(titles, itemID string) string {
	item := ""
	if itemID != "" {
		item = `<item id="` + itemID + `" href="notes.xhtml" media-type="application/xhtml+xml"/>`
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="pub-id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">
    <dc:identifier id="pub-id">urn:uuid:3b1c8a3e-0000-4000-8000-000000000001</dc:identifier>
    ` + titles + `
    <dc:language>en</dc:language>
  </metadata>
  <manifest>
    <item id="chapter1" href="chapter1.xhtml" media-type="application/xhtml+xml"/>
    ` + item + `
  </manifest>
  <spine>
    <itemref idref="chapter1"/>
  </spine>
</package>`
}

// The download's titles read back as the parser reads them: Shisho's title
// as the main title, and its subtitle kept, changed, or cleared, wherever
// the source puts its titles. Titles of other types stay.
func TestEPUBGenerator_RefinedSubtitle(t *testing.T) {
	t.Parallel()

	sources := []struct {
		name, opf, subtitle, keeps string
	}{
		{
			name: "subtitle after the main title",
			opf: subtitleOPF(`<dc:title id="main-title">Source Title</dc:title>
    <meta refines="#main-title" property="title-type">main</meta>
    <dc:title id="collection-title">Source Collection</dc:title>
    <meta refines="#collection-title" property="title-type">collection</meta>
    <dc:title id="sub-title">Source Subtitle</dc:title>
    <meta refines="#sub-title" property="title-type">subtitle</meta>`, ""),
			subtitle: "Source Subtitle", keeps: "Source Collection",
		},
		{
			name: "subtitle before the main title",
			opf: subtitleOPF(`<dc:title id="sub-title">Source Subtitle</dc:title>
    <meta refines="#sub-title" property="title-type">subtitle</meta>
    <dc:title id="main-title">Source Title</dc:title>
    <meta refines="#main-title" property="title-type">main</meta>`, ""),
			subtitle: "Source Subtitle",
		},
		{
			name: "two subtitles",
			opf: subtitleOPF(`<dc:title id="main-title">Source Title</dc:title>
    <dc:title id="sub-one">Source Subtitle One</dc:title>
    <meta refines="#sub-one" property="title-type">subtitle</meta>
    <dc:title id="sub-two">Source Subtitle Two</dc:title>
    <meta refines="#sub-two" property="title-type">subtitle</meta>`, ""),
			subtitle: "Source Subtitle Two",
		},
		{
			name: "refinement with spaces around its id and value",
			opf: subtitleOPF(`<dc:title id="main-title">Source Title</dc:title>
    <dc:title id="sub-title">Source Subtitle</dc:title>
    <meta refines=" #sub-title " property="title-type"> subtitle </meta>`, ""),
			subtitle: "Source Subtitle",
		},
		{
			name:     "one title and an item with the subtitle id",
			opf:      subtitleOPF(`<dc:title>Source Title</dc:title>`, "subtitle"),
			subtitle: "",
		},
	}
	manual := models.DataSourceManual
	newSubtitle := "New Subtitle"
	cases := []struct {
		name     string
		book     *models.Book
		subtitle func(source string) string
	}{
		{"never read", &models.Book{Title: "Title"}, func(source string) string { return source }},
		{"changed", &models.Book{Title: "Title", Subtitle: &newSubtitle}, func(string) string { return "New Subtitle" }},
		{"cleared", &models.Book{Title: "Title", SubtitleSource: &manual}, func(string) string { return "" }},
	}
	for _, src := range sources {
		for _, c := range cases {
			t.Run(src.name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				tmpDir := t.TempDir()
				srcPath := filepath.Join(tmpDir, "source.epub")
				createEPUBWithOPF(t, srcPath, src.opf, map[string]string{
					"chapter1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body><p>One</p></body></html>`,
					"notes.xhtml":    `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Notes</title></head><body><p>Notes</p></body></html>`,
				})
				destPath := filepath.Join(tmpDir, "dest.epub")
				require.NoError(t, (&EPUBGenerator{}).Generate(context.Background(), srcPath, destPath, c.book, &models.File{FileType: models.FileTypeEPUB}))
				assertNoNewEPUBCheckErrors(t, srcPath, destPath)

				meta, err := epub.Parse(destPath)
				require.NoError(t, err)
				assert.Equal(t, "Title", meta.Title)
				assert.Equal(t, c.subtitle(src.subtitle), meta.Subtitle)
				opf := string(readFileFromEPUB(t, destPath, "content.opf"))
				if src.keeps != "" {
					assert.Contains(t, opf, src.keeps)
				}
				if c.name == "cleared" && src.subtitle != "" {
					assert.NotContains(t, opf, src.subtitle)
				}
			})
		}
	}
}

// The parser reads the first of several titles as the main title when none
// is marked as it, and also as the subtitle when it is marked as one. A
// cleared subtitle unmarks it rather than coming back as a copy of the title.
func TestEPUBGenerator_SubtitleThatIsAlsoTheMainTitle(t *testing.T) {
	t.Parallel()

	sources := map[string]string{
		"by id": `<dc:title id="subtitle">Source Title</dc:title>
    <dc:title id="other">Other Title</dc:title>
    <meta refines="#subtitle" property="file-as">Title, Source</meta>`,
		"by refinement": `<dc:title id="first">Source Title</dc:title>
    <meta refines="#first" property="title-type">subtitle</meta>
    <dc:title id="other">Other Title</dc:title>`,
	}
	manual := models.DataSourceManual
	newSubtitle := "New Subtitle"
	cases := []struct {
		name     string
		book     *models.Book
		subtitle string
	}{
		{"changed", &models.Book{Title: "Title", Subtitle: &newSubtitle}, "New Subtitle"},
		{"cleared", &models.Book{Title: "Title", SubtitleSource: &manual}, ""},
	}
	for name, titles := range sources {
		for _, c := range cases {
			t.Run(name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				tmpDir := t.TempDir()
				srcPath := filepath.Join(tmpDir, "source.epub")
				createEPUBWithOPF(t, srcPath, subtitleOPF(titles, ""), map[string]string{
					"chapter1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body><p>One</p></body></html>`,
				})
				destPath := filepath.Join(tmpDir, "dest.epub")
				require.NoError(t, (&EPUBGenerator{}).Generate(context.Background(), srcPath, destPath, c.book, &models.File{FileType: models.FileTypeEPUB}))
				assertNoNewEPUBCheckErrors(t, srcPath, destPath)

				meta, err := epub.Parse(destPath)
				require.NoError(t, err)
				assert.Equal(t, "Title", meta.Title)
				assert.Equal(t, c.subtitle, meta.Subtitle)
			})
		}
	}
}

// The imprint goes with a replaced publisher, and so do the refinements of
// it and of those, which would otherwise point at nothing.
func TestEPUBGenerator_ReplacedImprintTakesItsRefinements(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.epub")
	createEPUBWithOPF(t, srcPath, subtitleOPF(`<dc:title>Source Title</dc:title>
    <dc:publisher>Old Press</dc:publisher>
    <meta refines="#alt" property="file-as">Imprint, Old Alternate</meta>
    <meta property="ibooks:imprint" id="imprint">Old Imprint</meta>
    <meta refines="#imprint" property="file-as">Imprint, Old</meta>
    <meta refines=" #imprint" property="alternate-script" id="alt">Old Imprint Alternate</meta>`, ""), map[string]string{
		"chapter1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body><p>One</p></body></html>`,
	})
	destPath := filepath.Join(tmpDir, "dest.epub")
	file := &models.File{FileType: models.FileTypeEPUB, Publisher: &models.Publisher{Name: "New Press"}}
	require.NoError(t, (&EPUBGenerator{}).Generate(context.Background(), srcPath, destPath, &models.Book{Title: "Title"}, file))
	assertNoNewEPUBCheckErrors(t, srcPath, destPath)

	opf := string(readFileFromEPUB(t, destPath, "content.opf"))
	assert.NotContains(t, opf, "Old Imprint")
	assert.NotContains(t, opf, "refines")
}

// ncxUniqueOPF points unique-identifier at an ISBN and has an NCX that
// repeats it, as epubcheck requires.
const ncxUniqueOPF = `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="pub-id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="pub-id">urn:isbn:9780316769488</dc:identifier>
    <dc:title>Source Title</dc:title>
    <dc:language>en</dc:language>
  </metadata>
  <manifest>
    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
    <item id="chapter1" href="chapter1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine toc="ncx">
    <itemref idref="chapter1"/>
  </spine>
</package>`

const ncxUniqueNCX = `<?xml version="1.0" encoding="UTF-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
  <head><meta name="dtb:uid" content="urn:isbn:9780316769488"/><meta name="dtb:depth" content="1"/></head>
  <docTitle><text>Source Title</text></docTitle>
  <navMap><navPoint id="n1" playOrder="1"><navLabel><text>One</text></navLabel><content src="chapter1.xhtml"/></navPoint></navMap>
</ncx>`

// The NCX names the package's unique identifier, so when Shisho's ISBN
// replaces it the NCX takes the new value; otherwise the NCX is untouched.
func TestEPUBGenerator_NCXFollowsUniqueIdentifier(t *testing.T) {
	t.Parallel()

	// generate writes the package with its NCX at entry, named in the
	// manifest by href, and returns the download's unique identifier and
	// NCX.
	generate := func(t *testing.T, href, entry, ncx string, file *models.File) (string, string) {
		t.Helper()
		tmpDir := t.TempDir()
		srcPath := filepath.Join(tmpDir, "source.epub")
		createEPUBWithOPF(t, srcPath, strings.Replace(ncxUniqueOPF, `href="toc.ncx"`, `href="`+href+`"`, 1), map[string]string{
			"nav.xhtml":      epub3FidelityNav,
			entry:            ncx,
			"chapter1.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>One</p></body></html>`,
		})
		destPath := filepath.Join(tmpDir, "dest.epub")
		require.NoError(t, (&EPUBGenerator{}).Generate(context.Background(), srcPath, destPath, &models.Book{Title: "T"}, file))
		assertNoNewEPUBCheckErrors(t, srcPath, destPath)
		var pkg fidelityPackage
		require.NoError(t, xml.Unmarshal(readFileFromEPUB(t, destPath, "content.opf"), &pkg))
		unique := ""
		for _, id := range pkg.Identifiers {
			if id.ID == pkg.UniqueIdentifier {
				unique = id.Text
			}
		}
		return unique, string(readFileFromEPUB(t, destPath, entry))
	}
	corrected := func() *models.File {
		return &models.File{
			FileType:    models.FileTypeEPUB,
			Identifiers: []*models.FileIdentifier{{Type: "isbn_13", Value: "9780306406157"}},
		}
	}

	t.Run("replaced", func(t *testing.T) {
		t.Parallel()
		unique, ncx := generate(t, "toc.ncx", "toc.ncx", ncxUniqueNCX, corrected())
		assert.Equal(t, "9780306406157", unique)
		assert.Contains(t, ncx, `<meta name="dtb:uid" content="9780306406157"/>`)
		assert.Equal(t, strings.Replace(ncxUniqueNCX, "urn:isbn:9780316769488", "9780306406157", 1), ncx, "nothing else in the NCX changes")
	})
	t.Run("percent-encoded path", func(t *testing.T) {
		t.Parallel()
		_, ncx := generate(t, "my%20toc/toc.ncx", "my toc/toc.ncx", ncxUniqueNCX, corrected())
		assert.Contains(t, ncx, `<meta name="dtb:uid" content="9780306406157"/>`)
	})
	t.Run("single-quoted", func(t *testing.T) {
		t.Parallel()
		quoted := strings.Replace(ncxUniqueNCX, `content="urn:isbn:9780316769488"`, `content='urn:isbn:9780316769488'`, 1)
		_, ncx := generate(t, "toc.ncx", "toc.ncx", quoted, corrected())
		assert.Equal(t, strings.Replace(quoted, "urn:isbn:9780316769488", "9780306406157", 1), ncx)
	})
	t.Run("unchanged", func(t *testing.T) {
		t.Parallel()
		unique, ncx := generate(t, "toc.ncx", "toc.ncx", ncxUniqueNCX, &models.File{FileType: models.FileTypeEPUB})
		assert.Equal(t, "urn:isbn:9780316769488", unique)
		assert.Equal(t, ncxUniqueNCX, ncx)
	})
}

// syncNCXUID splices the new value into whichever quotes the attribute
// uses, whatever the other quote character in the value.
func TestSyncNCXUID_Quotes(t *testing.T) {
	t.Parallel()

	for _, attr := range []string{`content="it's"`, `content='say "hi"'`} {
		ncx := `<ncx><head><meta name="dtb:uid" ` + attr + `/></head></ncx>`
		out := syncNCXUID([]byte(ncx), "new")
		require.NotNil(t, out, attr)
		assert.Contains(t, string(out), `content=`+attr[8:9]+`new`+attr[8:9], attr)
	}
}
