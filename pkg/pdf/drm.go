package pdf

import (
	"bytes"
	"context"
	"io"
	"os"
	"regexp"
	"strconv"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/mediafile"
)

// standardSecurityHandler is the /Filter of the security handler every PDF
// reader has, which encrypts a PDF to need a password to open it or to
// restrict what a reader may do with it.
const standardSecurityHandler = "Standard"

// CheckDRM returns mediafile.ErrDRMProtected for a PDF whose /Encrypt
// dictionary names a security handler other than the standard one: a
// store's DRM, which only that store's reader can open (ADR 0031). A PDF the
// standard handler encrypts is not DRM-protected.
//
// It reads only the trailer and the encryption dictionary, never the
// encrypted document, so it can run before pdfcpu, which turns down such a
// PDF as one it can't read. A PDF whose structure it can't follow is left to
// pdfcpu; only an error reading the file is returned.
func CheckDRM(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.WithStack(err)
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return errors.WithStack(err)
	}
	handler, err := securityHandler(f, stat.Size())
	if err != nil {
		return err
	}
	if handler != "" && handler != standardSecurityHandler {
		return errors.WithStack(mediafile.ErrDRMProtected)
	}
	return nil
}

const (
	// tailSize is how much of the end of the file is searched for
	// startxref. The spec puts %%EOF in the last 1024 bytes; some writers
	// leave junk after it.
	tailSize = 4096
	// dictWindow is how much is read for a trailer or an encryption
	// dictionary, both a few hundred bytes.
	dictWindow = 64 << 10
	// scanChunk is how much is read at a time when searching the file.
	scanChunk = 1 << 20
)

// securityHandler returns the /Filter of the PDF's encryption dictionary,
// or "" when the PDF is not encrypted or its structure can't be followed.
//
// The last trailer holds /Encrypt, since each incremental update repeats
// the trailer's entries. The trailer is the dictionary after the keyword
// trailer following a cross-reference table, or a cross-reference stream's
// dictionary. The encryption dictionary is never in an object stream, so
// its last definition is found as text.
func securityHandler(r io.ReaderAt, size int64) (string, error) {
	tailStart := max(size-tailSize, 0)
	tail, err := readAt(r, tailStart, size-tailStart)
	if err != nil {
		return "", err
	}
	i := bytes.LastIndex(tail, []byte("startxref"))
	if i < 0 {
		return "", nil
	}
	fields := bytes.Fields(tail[i+len("startxref"):])
	if len(fields) == 0 {
		return "", nil
	}
	xref, err := strconv.ParseInt(string(fields[0]), 10, 64)
	if err != nil || xref < 0 || xref >= size {
		return "", nil //nolint:nilerr // a broken startxref is pdfcpu's to repair
	}

	head, err := readAt(r, xref, min(dictWindow, size-xref))
	if err != nil {
		return "", err
	}
	var dictStart int64
	if bytes.HasPrefix(bytes.TrimLeft(head, pdfWhitespace), []byte("xref")) {
		at, err := indexFrom(r, size, xref, []byte("trailer"))
		if err != nil || at < 0 {
			return "", err
		}
		dictStart = at + int64(len("trailer"))
	} else {
		loc := objectHeader.FindIndex(head)
		if loc == nil || loc[0] != 0 {
			return "", nil
		}
		dictStart = xref + int64(loc[1])
	}
	trailer, err := readDict(r, size, dictStart)
	if err != nil || trailer == nil {
		return "", err
	}

	var encrypt types.Dict
	switch v := trailer["Encrypt"].(type) {
	case types.Dict:
		encrypt = v
	case types.IndirectRef:
		at, err := lastObjectDefinition(r, size, v.ObjectNumber.Value(), v.GenerationNumber.Value())
		if err != nil || at < 0 {
			return "", err
		}
		if encrypt, err = readDict(r, size, at); err != nil {
			return "", err
		}
	}
	if filter, ok := encrypt["Filter"].(types.Name); ok {
		return filter.Value(), nil
	}
	return "", nil
}

// pdfWhitespace is the PDF white-space characters.
const pdfWhitespace = "\x00\t\n\f\r "

// objectHeader matches an indirect object's header, as "12 0 obj".
var objectHeader = regexp.MustCompile(`^[\x00\t\n\f\r ]*\d+[\x00\t\n\f\r ]+\d+[\x00\t\n\f\r ]+obj`)

// readDict parses the dictionary that starts at offset, or returns nil when
// there is none.
func readDict(r io.ReaderAt, size, offset int64) (types.Dict, error) {
	window, err := readAt(r, offset, min(dictWindow, size-offset))
	if err != nil {
		return nil, err
	}
	line := string(window)
	obj, err := model.ParseObject(context.Background(), &line, 0)
	if err != nil {
		return nil, nil //nolint:nilerr // an unparseable dictionary is pdfcpu's to report
	}
	dict, _ := obj.(types.Dict)
	return dict, nil
}

// lastObjectDefinition returns the offset just past the header of the last
// definition of object number and generation, or -1 when there is none.
func lastObjectDefinition(r io.ReaderAt, size int64, number, generation int) (int64, error) {
	pattern := regexp.MustCompile(`(?:^|[^0-9])` + strconv.Itoa(number) + `[\x00\t\n\f\r ]+` + strconv.Itoa(generation) + `[\x00\t\n\f\r ]+obj`)
	last := int64(-1)
	err := eachChunk(r, size, 0, func(chunk []byte, offset int64) bool {
		for _, loc := range pattern.FindAllIndex(chunk, -1) {
			// A chunk can start inside a number. The chunk before
			// holds any match there whole, with what precedes it.
			if offset > 0 && loc[0] == 0 && chunk[0] >= '0' && chunk[0] <= '9' {
				continue
			}
			last = max(last, offset+int64(loc[1]))
		}
		return true
	})
	return last, err
}

// indexFrom returns the offset of the first pattern at or after from, or -1
// when there is none.
func indexFrom(r io.ReaderAt, size, from int64, pattern []byte) (int64, error) {
	found := int64(-1)
	err := eachChunk(r, size, from, func(chunk []byte, offset int64) bool {
		if i := bytes.Index(chunk, pattern); i >= 0 {
			found = offset + int64(i)
			return false
		}
		return true
	})
	return found, err
}

// chunkOverlap is how much consecutive chunks share, so a match that spans
// two chunks is found whole in the second. Longer than any header searched
// for.
const chunkOverlap = 64

// eachChunk calls fn with the file from offset from on in overlapping
// chunks and the offset of each, until fn returns false.
func eachChunk(r io.ReaderAt, size, from int64, fn func(chunk []byte, offset int64) bool) error {
	for offset := from; offset < size; offset += scanChunk - chunkOverlap {
		chunk, err := readAt(r, offset, min(scanChunk, size-offset))
		if err != nil {
			return err
		}
		if !fn(chunk, offset) || offset+int64(len(chunk)) >= size {
			return nil
		}
	}
	return nil
}

// readAt reads n bytes at offset.
func readAt(r io.ReaderAt, offset, n int64) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := r.ReadAt(buf, offset); err != nil && !errors.Is(err, io.EOF) {
		return nil, errors.WithStack(err)
	}
	return buf, nil
}
