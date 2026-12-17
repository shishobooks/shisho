package plugins

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/nwaples/rardecode/v2"
	"github.com/pkg/errors"
)

// The archive functions that work out an archive's format from its contents
// (shisho.archive.extract, listEntries, and readEntry) run in the internal
// helper process (archive_helper.go), never in the server: a damaged RAR can
// make the decoder loop forever or panic, and a call can't be interrupted
// once it is in Go code. Everything in this file runs in the helper.

// Error codes the archive functions give a plugin, as the code property of
// the error they throw, so it can tell the admin what to do. An error
// without one, such as a destination that can't be written, has no code.
const (
	archiveErrUnsupported   = "unsupported_format"
	archiveErrPassword      = "password_protected"
	archiveErrMultiPart     = "multi_part"
	archiveErrDamaged       = "damaged"
	archiveErrTooLarge      = "too_large"
	archiveErrUnsafeEntry   = "unsafe_entry"
	archiveErrEntryNotFound = "entry_not_found"
)

// archiveError is a failure the plugin is told about, with its code.
type archiveError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

func (e *archiveError) Error() string { return e.Message }

func archiveErrorf(code, format string, args ...any) *archiveError {
	return &archiveError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// archiveLimits bounds what one call may unpack, so a hostile archive can't
// fill the server's disk or memory.
type archiveLimits struct {
	// MaxEntrySize is the most bytes one entry may hold.
	MaxEntrySize int64 `json:"max_entry_size"`
	// MaxTotalSize is the most bytes an extract may write in all.
	MaxTotalSize int64 `json:"max_total_size"`
	// MaxEntries is the most entries an archive may have.
	MaxEntries int `json:"max_entries"`
	// MaxDictionarySize is the most memory a RAR dictionary may take.
	MaxDictionarySize int64 `json:"max_dictionary_size"`
}

// defaultArchiveLimits are the limits every call from a plugin has. Tests
// pass their own to callArchiveHelper. The entry limit matches extractZip's.
var defaultArchiveLimits = archiveLimits{
	MaxEntrySize:      maxZipEntrySize,
	MaxTotalSize:      4 << 30,
	MaxEntries:        100_000,
	MaxDictionarySize: 256 << 20,
}

// ArchiveEntry is one entry of an archive as listEntries returns it.
type ArchiveEntry struct {
	// Path uses "/" between folders and never ends in one.
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	IsDirectory bool   `json:"is_directory"`
}

type archiveFormat int

const (
	archiveFormatUnknown archiveFormat = iota
	archiveFormatZIP
	archiveFormatRAR
)

var (
	zipLocalMagic = []byte("PK\x03\x04")
	zipEmptyMagic = []byte("PK\x05\x06")
	// zipSpannedMagic starts the first part of a ZIP split into parts.
	zipSpannedMagic = []byte("PK\x07\x08")
	rar4Magic       = []byte("Rar!\x1a\x07\x00")
	rar5Magic       = []byte("Rar!\x1a\x07\x01\x00")
)

// detectArchiveFormat reads the start of an archive and returns its format.
// It goes by the contents, never the extension, as detectMimeType does.
func detectArchiveFormat(head []byte) (archiveFormat, error) {
	switch {
	case bytes.HasPrefix(head, zipLocalMagic), bytes.HasPrefix(head, zipEmptyMagic):
		return archiveFormatZIP, nil
	case bytes.HasPrefix(head, zipSpannedMagic):
		return archiveFormatUnknown, archiveErrorf(archiveErrMultiPart, "the ZIP archive is split into parts, which aren't supported")
	case bytes.HasPrefix(head, rar4Magic), bytes.HasPrefix(head, rar5Magic):
		if rarIsVolume(head) {
			return archiveFormatUnknown, archiveErrorf(archiveErrMultiPart, "the RAR archive is split into parts, which aren't supported")
		}
		return archiveFormatRAR, nil
	default:
		return archiveFormatUnknown, archiveErrorf(archiveErrUnsupported, "not a ZIP or RAR archive")
	}
}

// rarIsVolume reports whether the main header after a RAR signature says the
// archive is one part of several. An archive whose headers are encrypted
// hides it; the decoder then reports the password instead.
func rarIsVolume(head []byte) bool {
	if bytes.HasPrefix(head, rar5Magic) {
		r := bytes.NewReader(head[len(rar5Magic):])
		if _, err := r.Seek(4, io.SeekCurrent); err != nil { // header CRC
			return false
		}
		if _, err := binary.ReadUvarint(r); err != nil { // header size
			return false
		}
		typ, err := binary.ReadUvarint(r)
		if err != nil || typ != 1 { // 1 is the main archive header
			return false
		}
		flags, err := binary.ReadUvarint(r)
		if err != nil {
			return false
		}
		if flags&0x1 != 0 { // extra area size
			if _, err := binary.ReadUvarint(r); err != nil {
				return false
			}
		}
		if flags&0x2 != 0 { // data size
			if _, err := binary.ReadUvarint(r); err != nil {
				return false
			}
		}
		archiveFlags, err := binary.ReadUvarint(r)
		return err == nil && archiveFlags&0x1 != 0
	}
	// RAR 1.5 to 4: the main header (type 0x73) follows the signature, and
	// bit 0 of its flags marks a volume.
	rest := head[len(rar4Magic):]
	if len(rest) < 5 || rest[2] != 0x73 {
		return false
	}
	return binary.LittleEndian.Uint16(rest[3:5])&0x1 != 0
}

// archiveHeadSize is how much of an archive detectArchiveFormat reads.
const archiveHeadSize = 64

func readArchiveHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer f.Close()
	head := make([]byte, archiveHeadSize)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, errors.WithStack(err)
	}
	return head[:n], nil
}

// archiveEntryFile is an entry as the operations walk it, whatever the
// format.
type archiveEntryFile struct {
	name      string
	size      int64
	isDir     bool
	isLink    bool
	encrypted bool
}

// walkArchive calls fn with each entry of the archive at path, in order,
// and a reader for its contents, valid until fn returns. fn returns
// errStopWalk to stop early.
func walkArchive(archivePath string, limits archiveLimits, fn func(e archiveEntryFile, open func() (io.Reader, error)) error) error {
	head, err := readArchiveHead(archivePath)
	if err != nil {
		return err
	}
	format, err := detectArchiveFormat(head)
	if err != nil {
		return err
	}
	if format == archiveFormatZIP {
		return walkZIP(archivePath, limits, fn)
	}
	return walkRAR(archivePath, limits, fn)
}

var errStopWalk = errors.New("stop walking the archive")

func walkZIP(archivePath string, limits archiveLimits, fn func(e archiveEntryFile, open func() (io.Reader, error)) error) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return zipError(err)
	}
	defer r.Close()
	if len(r.File) > limits.MaxEntries {
		return archiveErrorf(archiveErrTooLarge, "the archive has more than %d entries", limits.MaxEntries)
	}
	for _, f := range r.File {
		e := archiveEntryFile{
			name:      f.Name,
			size:      int64(f.UncompressedSize64), //nolint:gosec // only reported; reads are limited separately
			isDir:     f.FileInfo().IsDir(),
			isLink:    f.Mode()&fs.ModeSymlink != 0,
			encrypted: f.Flags&0x1 != 0,
		}
		var rc io.ReadCloser
		open := func() (io.Reader, error) {
			var err error
			rc, err = f.Open()
			if err != nil {
				return nil, zipError(err)
			}
			return zipEntryReader{rc}, nil
		}
		err := fn(e, open)
		if rc != nil {
			rc.Close()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// zipEntryReader reports an entry that fails to decompress, or whose
// checksum doesn't match, as a damaged archive.
type zipEntryReader struct{ r io.Reader }

func (r zipEntryReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && !isFilesystemError(err) {
		err = archiveErrorf(archiveErrDamaged, "the ZIP archive is damaged: %v", err)
	}
	return n, err
}

// zipError gives a ZIP reading error its code.
func zipError(err error) error {
	var ae *archiveError
	if errors.As(err, &ae) {
		return err
	}
	if errors.Is(err, zip.ErrAlgorithm) {
		return archiveErrorf(archiveErrUnsupported, "the ZIP archive uses a compression method Shisho can't read")
	}
	if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, zip.ErrInsecurePath) {
		return archiveErrorf(archiveErrDamaged, "the ZIP archive is damaged: %v", err)
	}
	return err
}

func walkRAR(archivePath string, limits archiveLimits, fn func(e archiveEntryFile, open func() (io.Reader, error)) error) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return errors.WithStack(err)
	}
	defer f.Close()
	// Only this one file is read, so a multi-part archive stops at the end of
	// it instead of opening the parts beside it.
	r, err := rardecode.NewReader(bufio.NewReader(f), rardecode.MaxDictionarySize(limits.MaxDictionarySize))
	if err != nil {
		return rarError(err)
	}
	count := 0
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return rarError(err)
		}
		count++
		if count > limits.MaxEntries {
			return archiveErrorf(archiveErrTooLarge, "the archive has more than %d entries", limits.MaxEntries)
		}
		e := archiveEntryFile{
			name:      h.Name,
			size:      h.UnPackedSize,
			isDir:     h.IsDir,
			isLink:    h.Mode()&fs.ModeSymlink != 0 || h.LinkType != 0,
			encrypted: h.Encrypted,
		}
		err = fn(e, func() (io.Reader, error) { return rarReader{r}, nil })
		if err != nil {
			return rarError(err)
		}
	}
}

// rarReader gives the decoder's errors their codes as the entry is read.
type rarReader struct{ r io.Reader }

func (r rarReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = rarError(err)
	}
	return n, err
}

// rarError gives a RAR decoding error its code.
func rarError(err error) error {
	var ae *archiveError
	switch {
	case errors.As(err, &ae), errors.Is(err, errStopWalk):
		return err
	case errors.Is(err, rardecode.ErrArchiveEncrypted), errors.Is(err, rardecode.ErrArchivedFileEncrypted),
		errors.Is(err, rardecode.ErrBadPassword):
		return archiveErrorf(archiveErrPassword, "the RAR archive needs a password")
	case errors.Is(err, rardecode.ErrMultiVolume), errors.Is(err, rardecode.ErrBadVolumeNumber):
		return archiveErrorf(archiveErrMultiPart, "the RAR archive is split into parts, which aren't supported")
	case errors.Is(err, rardecode.ErrDictionaryTooLarge):
		return archiveErrorf(archiveErrTooLarge, "the RAR archive needs more memory to decode than Shisho allows")
	case errors.Is(err, rardecode.ErrUnknownVersion), errors.Is(err, rardecode.ErrUnknownEncryptMethod),
		errors.Is(err, rardecode.ErrUnsupportedDecoder), errors.Is(err, rardecode.ErrUnknownDecoder),
		errors.Is(err, rardecode.ErrMultipleDecoders):
		// The decoder for RAR 1.5's compression is one the library lacks.
		return archiveErrorf(archiveErrUnsupported, "the RAR archive uses a version Shisho can't read: %v", err)
	case isFilesystemError(err):
		return err
	default:
		return archiveErrorf(archiveErrDamaged, "the RAR archive is damaged: %v", strings.TrimPrefix(err.Error(), "rardecode: "))
	}
}

// isFilesystemError reports whether err came from the files written, not
// the archive read.
func isFilesystemError(err error) bool {
	var pe *fs.PathError
	var le *os.LinkError
	return errors.As(err, &pe) || errors.As(err, &le)
}

// entryPath returns name as listEntries reports it: "/" between folders,
// including where a Windows tool wrote "\\", no leading "./", and no trailing
// "/".
func entryPath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	return strings.TrimSuffix(name, "/")
}

// safeEntryPath returns where name extracts to under destDir, or an
// unsafe_entry error if it would leave destDir: an absolute path, a drive
// letter, or a ".." part.
func safeEntryPath(destDir, name string) (string, error) {
	slashed := entryPath(name)
	unsafe := strings.HasPrefix(slashed, "/") || (len(slashed) > 1 && slashed[1] == ':')
	for _, part := range strings.Split(slashed, "/") {
		if part == ".." {
			unsafe = true
		}
	}
	target := filepath.Join(destDir, filepath.FromSlash(slashed))
	if unsafe || !isPathWithin(target, destDir) {
		return "", archiveErrorf(archiveErrUnsafeEntry, "entry %q leaves the destination folder", name)
	}
	return target, nil
}

// listArchive returns the entries of the archive at archivePath.
func listArchive(archivePath string, limits archiveLimits) ([]ArchiveEntry, error) {
	entries := []ArchiveEntry{}
	err := walkArchive(archivePath, limits, func(e archiveEntryFile, _ func() (io.Reader, error)) error {
		entries = append(entries, ArchiveEntry{Path: entryPath(e.name), Size: e.size, IsDirectory: e.isDir})
		return nil
	})
	return entries, err
}

// readArchiveEntry copies the contents of the entry at entryName to w.
func readArchiveEntry(archivePath, entryName string, limits archiveLimits, w io.Writer) error {
	want := entryPath(entryName)
	found := false
	err := walkArchive(archivePath, limits, func(e archiveEntryFile, open func() (io.Reader, error)) error {
		if e.isDir || entryPath(e.name) != want {
			return nil
		}
		found = true
		if e.isLink {
			return archiveErrorf(archiveErrUnsafeEntry, "entry %q is a link", e.name)
		}
		if e.encrypted {
			return archiveErrorf(archiveErrPassword, "entry %q needs a password", e.name)
		}
		r, err := open()
		if err != nil {
			return err
		}
		if _, err := copyEntry(w, r, e.name, limits.MaxEntrySize); err != nil {
			return err
		}
		return errStopWalk
	})
	if errors.Is(err, errStopWalk) {
		err = nil
	}
	if err != nil {
		return err
	}
	if !found {
		return archiveErrorf(archiveErrEntryNotFound, "no entry %q in the archive", entryName)
	}
	return nil
}

// copyEntry copies at most limit bytes of an entry from r to w, and fails
// with too_large past that, as an entry's own size can't be trusted.
func copyEntry(w io.Writer, r io.Reader, name string, limit int64) (int64, error) {
	n, err := io.Copy(w, io.LimitReader(r, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, archiveErrorf(archiveErrTooLarge, "entry %q is larger than %d bytes", name, limit)
	}
	return n, nil
}

// extractArchive extracts every entry of the archive at archivePath into
// destDir. A link entry, one that would land outside destDir, or one whose
// file is already there fail the whole extract. Files are written through an
// os.Root, so a link already inside destDir can't lead out of it, and each is
// created new, so two entries the filesystem takes for one name (the same
// name, or names differing in case or Unicode form) can't leave one file
// where the archive has two, and a hard link already there isn't written
// through.
func extractArchive(archivePath, destDir string, limits archiveLimits) error {
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return errors.WithStack(err)
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return errors.WithStack(err)
	}
	root, err := os.OpenRoot(absDest)
	if err != nil {
		return errors.WithStack(err)
	}
	defer root.Close()
	var total int64
	return walkArchive(archivePath, limits, func(e archiveEntryFile, open func() (io.Reader, error)) error {
		target, err := safeEntryPath(absDest, e.name)
		if err != nil {
			return err
		}
		if e.isLink {
			return archiveErrorf(archiveErrUnsafeEntry, "entry %q is a link", e.name)
		}
		rel, err := filepath.Rel(absDest, target)
		if err != nil {
			return errors.WithStack(err)
		}
		folder := filepath.Dir(rel)
		if e.isDir {
			folder = rel
		}
		if linkInPath(root, folder) {
			return archiveErrorf(archiveErrUnsafeEntry, "entry %q leads through a link already in the destination folder", e.name)
		}
		if e.isDir {
			return rootError(root.MkdirAll(rel, 0o755), e.name)
		}
		if rel == "." {
			return archiveErrorf(archiveErrUnsafeEntry, "entry %q has no name", e.name)
		}
		if e.encrypted {
			return archiveErrorf(archiveErrPassword, "entry %q needs a password", e.name)
		}
		if err := rootError(root.MkdirAll(filepath.Dir(rel), 0o755), e.name); err != nil {
			return err
		}
		r, err := open()
		if err != nil {
			return err
		}
		out, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return rootError(err, e.name)
		}
		limit := min(limits.MaxEntrySize, limits.MaxTotalSize-total)
		n, err := copyEntry(out, r, e.name, limit)
		closeErr := out.Close()
		total += n
		var ae *archiveError
		if errors.As(err, &ae) && ae.Code == archiveErrTooLarge && limit < limits.MaxEntrySize {
			return archiveErrorf(archiveErrTooLarge, "the archive holds more than %d bytes", limits.MaxTotalSize)
		}
		if err != nil {
			return err
		}
		return errors.WithStack(closeErr)
	})
}

// linkInPath reports whether folder, under root, or a folder on the way to
// it is a link. Extracting refuses to follow one, even to somewhere inside
// root, so the archive's entries can't be steered by what's already there.
// os.Root still refuses a link leading out of root that appears after this
// check.
func linkInPath(root *os.Root, folder string) bool {
	parts := strings.Split(folder, string(filepath.Separator))
	for i := range parts {
		if parts[0] == "." {
			break
		}
		info, err := root.Lstat(filepath.Join(parts[:i+1]...))
		if err != nil {
			return false
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// rootError gives the unsafe_entry code to an error writing an entry that
// comes from the entry's name, not the disk: a file already there, a name too
// long, or a file and a folder of one name.
func rootError(err error, name string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return archiveErrorf(archiveErrUnsafeEntry, "entry %q would overwrite a file already there, such as another entry of the same name", name)
	}
	if errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.EISDIR) ||
		errors.Is(err, syscall.EINVAL) {
		return archiveErrorf(archiveErrUnsafeEntry, "entry %q can't be written: %v", name, err)
	}
	return errors.WithStack(err)
}
