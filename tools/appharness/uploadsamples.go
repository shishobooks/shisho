package main

import (
	"context"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/internal/testgen"
)

// bigUploadSampleSize is the size of the upload sample that takes long
// enough to send to reload, go offline, or restart the server partway.
const bigUploadSampleSize = 110 << 20

// uploadSampleDRM declares the chapter encrypted, as a store's DRM does.
const uploadSampleDRM = `<?xml version="1.0"?>
<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">
  <enc:EncryptedData>
    <enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/>
    <enc:CipherData><enc:CipherReference URI="OEBPS/chapter1.xhtml"/></enc:CipherData>
  </enc:EncryptedData>
</encryption>`

// uploadSampleTitles are the titles of the sample files to upload, so the
// QA metadata plugins (qaplugins.go) can find them.
var uploadSampleTitles = []string{
	"The Salt Road", "Lanterns at Low Tide", "A Field Guide to Fog", "Winter in Kessel",
	"The Quiet Orchard", "Starling Vol. 1", "Starling Vol. 2", "The Long Voyage",
	"The Tide Atlas", "Glass Harbor", "Two Rivers", "The Quiet Hours",
	"North Wind", "South Wind", "Low Fog",
}

// writeUploadSamples writes files to drop on the upload page into dir: a
// folder of unrelated ebooks, one title as an EPUB and a PDF in different
// folders, comics, a file of bigSize bytes or so, files Shisho skips or
// can't add (DRM-protected, damaged, LIT, hidden), a Book with a map and
// notes beside it, a file the QA converter converts, another edition of a
// seeded Book, and audiobooks (writeAudiobookSamples). With the seeded
// library's folder, it also copies one of its files, so the upload asks
// about the copy.
func writeUploadSamples(ctx context.Context, dir, library string, bigSize int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			failure, ok := r.(fixtureFailure)
			if !ok {
				panic(r)
			}
			err = errors.New(failure.message)
		}
	}()
	scratch, err := os.MkdirTemp("", "appharness-upload-samples-")
	if err != nil {
		return errors.WithStack(err)
	}
	defer os.RemoveAll(scratch)
	t := fixtureT{ctx: ctx, scratch: scratch}
	folder := func(parts ...string) string {
		path := filepath.Join(append([]string{dir}, parts...)...)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatalf("make %s: %v", path, err)
		}
		return path
	}
	write := func(dir, name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	shelf := folder("Unrelated ebooks")
	for _, b := range []struct{ title, author string }{
		{"The Salt Road", "Ines Varga"},
		{"Lanterns at Low Tide", "Oren Blake"},
		{"A Field Guide to Fog", "Priya Nair"},
		{"Winter in Kessel", "Tomas Reyes"},
	} {
		testgen.GenerateEPUB(t, shelf, b.title+".epub", testgen.EPUBOptions{
			Title: b.title, Authors: []string{b.author}, HasCover: true,
		})
	}

	// One Book: the PDF has no author, so it joins the EPUB by title.
	testgen.GenerateEPUB(t, folder("Two formats", "EPUB"), "The Quiet Orchard.epub", testgen.EPUBOptions{
		Title: "The Quiet Orchard", Authors: []string{"Mara Ellis"}, HasCover: true,
	})
	testgen.GeneratePDF(t, folder("Two formats", "PDF"), "The Quiet Orchard.pdf", testgen.PDFOptions{})

	comics := folder("Comics")
	for i, title := range []string{"Starling Vol. 1", "Starling Vol. 2"} {
		number := float64(i + 1)
		testgen.GenerateCBZ(t, comics, title+".cbz", testgen.CBZOptions{
			Title: title, Series: "Starling", SeriesNumber: &number,
			Writer: "Dana Holt", HasComicInfo: true, PageCount: 6,
		})
	}

	// Random bytes don't compress, so the EPUB is about bigSize.
	big := make([]byte, bigSize)
	r := rand.NewChaCha8([32]byte{})
	_, _ = r.Read(big)
	testgen.GenerateEPUB(t, folder("Large"), "The Long Voyage.epub", testgen.EPUBOptions{
		Title: "The Long Voyage", Authors: []string{"Hal Brandt"},
		ExtraEntries: map[string]string{"OEBPS/ballast.bin": string(big)},
	})

	cant := folder("Can't be added")
	testgen.GenerateEPUB(t, cant, "Locked.epub", testgen.EPUBOptions{
		Title: "Locked", Authors: []string{"Ann Author"},
		ExtraEntries: map[string]string{"META-INF/encryption.xml": uploadSampleDRM},
	})
	write(cant, "Damaged.epub", []byte("this is not an EPUB"))
	write(cant, "Old Book.lit", []byte("a LIT file"))
	write(cant, ".hidden.epub", []byte("skipped before it's sent"))

	// The map follows Scan's rule for PDFs named like a supplement, and the
	// LIT, which Shisho can't open, goes with the Book as one too.
	extras := folder("With a map and notes")
	testgen.GenerateEPUB(t, extras, "The Tide Atlas.epub", testgen.EPUBOptions{
		Title: "The Tide Atlas", Authors: []string{"Rhea Calder"}, HasCover: true,
	})
	testgen.GeneratePDF(t, extras, "Map.pdf", testgen.PDFOptions{PageCount: 1})
	write(extras, "Notes.lit", []byte("the author's notes, as a LIT file"))

	// The QA Wrap converter (qaplugins.go) wraps this into an EPUB.
	write(folder("To convert"), "Harbor Lights.qaw", []byte("A short story about a harbor at night.\n"))

	// Seeded Books: Orchard Ledger by the same author with another
	// description is another edition, and the copy is the seeded file itself.
	seeded := folder("Already in a library")
	testgen.GenerateEPUB(t, seeded, "Orchard Ledger.epub", testgen.EPUBOptions{
		Title: "Orchard Ledger", Authors: []string{"Ola Orchardist"}, HasCover: true,
		Description: "Another edition's description.",
	})
	writeAudiobookSamples(t, folder)
	if library != "" {
		original, err := os.ReadFile(filepath.Join(library, "Paper Compass", "novel.epub"))
		if err != nil {
			return errors.WithStack(err)
		}
		write(seeded, "Paper Compass.epub", original)
	}
	return nil
}

// writeAudiobookSamples writes audiobooks to upload: one of many numbered
// files beside an EPUB of the same title, a CD rip in disc folders whose
// files share names, one whose file names and tags don't say the order,
// two audiobooks by one narrator in one folder, one M4B, and the disc the
// seeded Ember Coast (fixtures.go) is missing.
func writeAudiobookSamples(t fixtureT, folder func(parts ...string) string) {
	mp3 := func(dir, name string, o testgen.MP3Options) {
		if o.Artist == "" {
			o.Artist = "Ann Author"
		}
		if o.Composer == "" {
			o.Composer = "Ned Narrator"
		}
		if o.Duration == 0 {
			o.Duration = 5
		}
		testgen.GenerateMP3(t, dir, name, o)
	}

	glass := folder("Audiobooks", "Glass Harbor")
	testgen.GenerateEPUB(t, glass, "Glass Harbor.epub", testgen.EPUBOptions{
		Title: "Glass Harbor", Authors: []string{"Ann Author"}, HasCover: true,
	})
	for i := 1; i <= 8; i++ {
		mp3(glass, fmt.Sprintf("%02d Glass Harbor.mp3", i), testgen.MP3Options{
			Title: fmt.Sprintf("Chapter %d", i), Album: "Glass Harbor",
			Track: fmt.Sprintf("%d/8", i), HasCover: i == 1,
		})
	}

	// Each disc's files are named the same, and only the folders order the
	// discs.
	for disc := 1; disc <= 2; disc++ {
		dir := folder("Audiobooks", "Two Rivers", fmt.Sprintf("Disc %d", disc))
		for track := 1; track <= 2; track++ {
			mp3(dir, fmt.Sprintf("Track %02d.mp3", track), testgen.MP3Options{
				Title: fmt.Sprintf("Disc %d, part %d", disc, track), Album: "Two Rivers",
				Track: fmt.Sprintf("%d/2", track),
			})
		}
	}

	// No track tags, and names without numbers: Shisho asks for the order,
	// which is the one the titles say.
	quiet := folder("Audiobooks", "The Quiet Hours")
	for _, name := range []string{"Opening", "Midnight", "Closing"} {
		mp3(quiet, name+".mp3", testgen.MP3Options{Title: name})
	}

	// One folder, two albums: two Books, though one narrator reads both.
	winds := folder("Audiobooks", "One narrator")
	for _, album := range []string{"North Wind", "South Wind"} {
		for i := 1; i <= 2; i++ {
			mp3(winds, fmt.Sprintf("%s %d.mp3", album, i), testgen.MP3Options{
				Title: fmt.Sprintf("%s, part %d", album, i), Album: album,
				Track: fmt.Sprintf("%d/2", i),
			})
		}
	}

	testgen.GenerateM4B(t, folder("Audiobooks", "Single M4B"), "Low Fog.m4b", testgen.M4BOptions{
		Title: "Low Fog", Artist: "Ann Author", Composer: "Ned Narrator", Duration: 12, HasCover: true,
		Chapters: []testgen.M4BChapter{{Title: "Dawn", Start: 0}, {Title: "Noon", Start: 6}},
	})

	// Tagged as Ember Coast's second disc, as its scan tagged the others.
	mp3(folder("Audiobooks", "Missing disc", "Ember Coast", "CD2"), "01 The Crossing Fire.mp3", testgen.MP3Options{
		Title: "The Crossing Fire", Album: "Ember Coast", Disc: "2/3", Track: "1/1", Duration: 10,
	})
}

// bodyLimitProxy is another address for the server that refuses request
// bodies over limit bytes with a 413 and nginx's page, as nginx does over
// its client_max_body_size, and passes everything else on as a proxy would.
type bodyLimitProxy struct {
	URL      string
	listener net.Listener
}

func startBodyLimitProxy(ctx context.Context, host, target string, limit int64) (*bodyLimitProxy, error) {
	to, err := url.Parse(target)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return nil, errors.WithStack(err)
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	p := &bodyLimitProxy{URL: "http://localhost:" + port, listener: listener}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(to)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
		},
		// The event stream, as it comes.
		FlushInterval: -1,
		ErrorLog:      log.New(logOut(ctx), "appharness: body limit proxy: ", 0),
	}
	go func() {
		_ = http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > limit {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				_, _ = fmt.Fprint(w, "<html><head><title>413 Request Entity Too Large</title></head>"+
					"<body><center><h1>413 Request Entity Too Large</h1></center><hr><center>nginx</center></body></html>")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			proxy.ServeHTTP(w, r)
		}))
	}()
	return p, nil
}

func (p *bodyLimitProxy) Close() { _ = p.listener.Close() }
