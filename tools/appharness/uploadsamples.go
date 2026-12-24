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

// writeUploadSamples writes files to drop on the upload page into dir: a
// folder of unrelated ebooks, one title as an EPUB and a PDF in different
// folders, comics, a file of bigSize bytes or so, and files Shisho skips or
// can't add (DRM-protected, damaged, LIT, audio, hidden).
func writeUploadSamples(ctx context.Context, dir string, bigSize int) (err error) {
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
	// Refused by its name before it's sent, so any bytes do.
	write(cant, "Chapter 1.mp3", []byte("an audiobook track"))
	write(cant, ".hidden.epub", []byte("skipped before it's sent"))
	return nil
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
