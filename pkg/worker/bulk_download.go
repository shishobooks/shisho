package worker

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/ziputil"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/segmentio/encoding/json"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/downloadcache"
	"github.com/shishobooks/shisho/pkg/events"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/models"
)

// ComputeBulkFingerprint computes a composite fingerprint hash from sorted file IDs and their individual hashes.
func ComputeBulkFingerprint(fileIDs []int, fileHashes []string) string {
	type entry struct {
		id   int
		hash string
	}
	entries := make([]entry, len(fileIDs))
	for i := range fileIDs {
		entries[i] = entry{id: fileIDs[i], hash: fileHashes[i]}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].id < entries[j].id
	})

	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%d:%s\n", e.id, e.hash)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// DeduplicateFilenames takes a map of fileID -> filename and appends (2), (3), etc. for duplicates.
func DeduplicateFilenames(names map[int]string) map[int]string {
	counts := make(map[string][]int)
	for id, name := range names {
		counts[name] = append(counts[name], id)
	}

	result := make(map[int]string, len(names))
	for name, ids := range counts {
		if len(ids) == 1 {
			result[ids[0]] = name
			continue
		}
		sort.Ints(ids)
		for i, id := range ids {
			if i == 0 {
				result[id] = name
			} else {
				ext := models.FileExtensionForPath(name)
				base := strings.TrimSuffix(name, ext)
				result[id] = fmt.Sprintf("%s (%d)%s", base, i+1, ext)
			}
		}
	}
	return result
}

// bulkEntry is what one File puts in a bulk zip: the file at path (a
// Generated File), the entries of the zip at path when zipped is set (an MP3
// File of several Tracks, whose Generated File is a zip of them), or a File
// of several Tracks as its Original Tracks in play order.
type bulkEntry struct {
	path   string
	zipped bool
	tracks []books.TrackEntry
}

// paths returns the files on disk the entry reads.
func (e bulkEntry) paths() []string {
	if e.tracks == nil {
		return []string{e.path}
	}
	paths := make([]string, len(e.tracks))
	for i, t := range e.tracks {
		paths[i] = t.Path
	}
	return paths
}

// bulkForm names the form a File goes into a bulk zip in, beyond what its
// fingerprint covers, so a zip made in another form isn't reused: an M4B of
// several Tracks goes in as its Original Tracks only while ffmpeg is
// missing, and MP3s went in as their Originals before they were retagged.
func bulkForm(file *models.File, original *books.Download) string {
	switch {
	case original != nil:
		return "original"
	case file.FileType == models.FileTypeMP3:
		return "retagged"
	default:
		return "generated"
	}
}

// writeBulkZip zips the files' entries, in file ID order, under their
// download names. A File of several Tracks is a folder named like its zip
// download, holding the entries of that zip. The zip is
// built under a temporary name and renamed into place once it is complete,
// so another job checking BulkZipExists never sees a partial zip and two
// jobs for the same set never write into the same file.
func writeBulkZip(ctx context.Context, bulkDir, zipPath string, entries map[int]bulkEntry, names map[int]string) error {
	// Served over HTTP like the other cache files.
	zipFile, err := fileutils.CreateTemp(bulkDir, ".partial-*", 0644)
	if err != nil {
		return errors.Wrap(err, "failed to create zip file")
	}
	tmpZipPath := zipFile.Name()

	zipWriter := zip.NewWriter(zipFile)
	zipSuccess := false
	defer func() {
		if !zipSuccess {
			zipWriter.Close()
			zipFile.Close()
			os.Remove(tmpZipPath)
		}
	}()

	// Sort file IDs for deterministic zip ordering
	sortedFileIDs := make([]int, 0, len(entries))
	for fileID := range entries {
		sortedFileIDs = append(sortedFileIDs, fileID)
	}
	sort.Ints(sortedFileIDs)

	for _, fileID := range sortedFileIDs {
		entry := entries[fileID]
		folder := strings.TrimSuffix(names[fileID], ".zip")
		if entry.zipped {
			if err := addZipToBulkZip(ctx, zipWriter, folder, entry.path); err != nil {
				return err
			}
			continue
		}
		if entry.tracks == nil {
			if err := addToBulkZip(zipWriter, names[fileID], entry.path); err != nil {
				return err
			}
			continue
		}
		for _, track := range entry.tracks {
			if err := addToBulkZip(zipWriter, folder+"/"+track.Name, track.Path); err != nil {
				return err
			}
		}
	}

	if err := zipWriter.Close(); err != nil {
		return errors.Wrap(err, "failed to finalize zip")
	}
	if err := zipFile.Close(); err != nil {
		return errors.Wrap(err, "failed to close zip file")
	}
	if err := os.Rename(tmpZipPath, zipPath); err != nil {
		return errors.Wrap(err, "failed to publish zip file")
	}
	zipSuccess = true
	return nil
}

// addToBulkZip stores the file at path in zw under name, dated as the file
// is, since an entry without a date reads as 1 January 1980.
func addToBulkZip(zw *zip.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.Wrapf(err, "failed to open %s", path)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return errors.Wrapf(err, "failed to stat %s", path)
	}
	writer, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: info.ModTime()})
	if err != nil {
		return errors.Wrapf(err, "failed to create zip entry for %s", name)
	}
	if _, err := io.Copy(writer, f); err != nil {
		return errors.Wrapf(err, "failed to write %s to zip", name)
	}
	return nil
}

// zipUTF8Flag marks a zip entry's name as UTF-8 (general purpose bit 11).
const zipUTF8Flag = 0x800

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// addZipToBulkZip copies every entry of the zip at path into zw, under
// folder, without decompressing it.
func addZipToBulkZip(ctx context.Context, zw *zip.Writer, folder, path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return errors.Wrapf(err, "failed to open %s", path)
	}
	defer zr.Close()
	for _, f := range zr.File {
		f.Name = folder + "/" + f.Name
		// CreateRaw keeps the header's flags as they are, so an ASCII
		// entry under a non-ASCII folder needs the UTF-8 flag set here.
		if !f.NonUTF8 && !isASCII(f.Name) {
			f.Flags |= zipUTF8Flag
		}
		if err := ziputil.CopyRaw(ctx, zw, f); err != nil {
			return err
		}
	}
	return nil
}

// ProcessBulkDownloadJob generates metadata-injected files and creates a zip archive.
func (w *Worker) ProcessBulkDownloadJob(ctx context.Context, job *models.Job, jobLog *joblogs.JobLogger) error {
	log := logger.FromContext(ctx)

	var data models.JobBulkDownloadData
	if err := json.Unmarshal([]byte(job.Data), &data); err != nil {
		return errors.Wrap(err, "failed to parse bulk download job data")
	}

	if len(data.FileIDs) == 0 {
		return errors.New("no file IDs provided")
	}

	jobLog.Info(fmt.Sprintf("starting bulk download for %d files", len(data.FileIDs)), nil)

	type fileWithBook struct {
		file *models.File
		book *models.Book
	}
	filesWithBooks := make([]fileWithBook, 0, len(data.FileIDs))

	for _, fileID := range data.FileIDs {
		file, err := w.bookService.RetrieveFileWithRelations(ctx, fileID)
		if err != nil {
			jobLog.Warn(fmt.Sprintf("skipping file %d: %v", fileID, err), nil)
			continue
		}
		book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID})
		if err != nil {
			jobLog.Warn(fmt.Sprintf("skipping file %d: failed to load book: %v", fileID, err), nil)
			continue
		}
		filesWithBooks = append(filesWithBooks, fileWithBook{file: file, book: book})
	}

	if len(filesWithBooks) == 0 {
		return errors.New("no valid files found for bulk download")
	}

	// Compute composite fingerprint
	fileIDs := make([]int, len(filesWithBooks))
	fileHashes := make([]string, len(filesWithBooks))
	// An M4B of several Tracks without ffmpeg to join them goes in as its
	// Original Tracks, as every other way of getting it serves it.
	originals := make([]*books.Download, len(filesWithBooks))
	for i, fw := range filesWithBooks {
		fileIDs[i] = fw.file.ID
		fp, err := downloadcache.ComputeFingerprint(fw.book, fw.file)
		if err != nil {
			return errors.Wrapf(err, "failed to compute fingerprint for file %d", fw.file.ID)
		}
		hash, err := fp.Hash()
		if err != nil {
			return errors.Wrapf(err, "failed to hash fingerprint for file %d", fw.file.ID)
		}
		originals[i] = books.OriginalStandIn(fw.book, fw.file, fw.file.FileType)
		// The zip holds each File under its download name, which hangs on
		// more than its fingerprint: the series' highest number pads it.
		name, _ := downloadcache.DownloadFilenames(fw.book, fw.file, fw.file.FileType)
		if originals[i] != nil {
			name = originals[i].Filename
		}
		fileHashes[i] = hash + ":" + bulkForm(fw.file, originals[i]) + ":" + name
	}
	compositeHash := ComputeBulkFingerprint(fileIDs, fileHashes)

	// Check if zip already exists in cache
	if w.downloadCache.BulkZipExists(compositeHash) {
		zipPath := w.downloadCache.BulkZipPath(compositeHash)
		info, err := os.Stat(zipPath)
		if err == nil {
			jobLog.Info("bulk zip already cached, skipping generation", nil)
			data.ZipFilename = filepath.Base(zipPath)
			data.SizeBytes = info.Size()
			data.FileCount = len(filesWithBooks)
			data.FingerprintHash = compositeHash
			return w.saveBulkDownloadResult(ctx, job, &data)
		}
	}

	// Generate each file via download cache
	total := len(filesWithBooks)
	entries := make(map[int]bulkEntry, total)
	downloadNames := make(map[int]string, total)

	for i, fw := range filesWithBooks {
		if err := ctx.Err(); err != nil {
			return errors.Wrap(err, "job cancelled")
		}

		if original := originals[i]; original != nil {
			entry := bulkEntry{path: original.Path, tracks: original.TrackEntries()}
			if missing := firstMissing(entry.paths()); missing != "" {
				jobLog.Warn(fmt.Sprintf("skipping file %d: %s is missing from disk", fw.file.ID, missing), nil)
				continue
			}
			entries[fw.file.ID] = entry
			downloadNames[fw.file.ID] = original.Filename
		} else {
			cachedPath, downloadFilename, err := w.downloadCache.GetOrGenerate(ctx, fw.book, fw.file, fw.file.FileType)
			if err != nil {
				jobLog.Warn(fmt.Sprintf("failed to generate file %d (%s): %v", fw.file.ID, fw.file.Filepath, err), nil)
				continue
			}
			zipped := filegen.GeneratesTrackZip(fw.file, fw.file.FileType)
			entries[fw.file.ID] = bulkEntry{path: cachedPath, zipped: zipped}
			downloadNames[fw.file.ID] = downloadFilename
		}

		if w.broker != nil {
			w.broker.Publish(events.NewBulkDownloadProgressEvent(
				job.ID, "generating", i+1, total, data.EstimatedSizeBytes,
			))
		}

		log.Debug("generated file for bulk download", logger.Data{
			"file_id": fw.file.ID, "progress": fmt.Sprintf("%d/%d", i+1, total),
		})
	}

	if len(entries) == 0 {
		return errors.New("no files were successfully generated")
	}

	// Publish zipping status
	if w.broker != nil {
		w.broker.Publish(events.NewBulkDownloadProgressEvent(
			job.ID, "zipping", total, total, data.EstimatedSizeBytes,
		))
	}

	// Deduplicate filenames
	dedupedNames := DeduplicateFilenames(downloadNames)

	// Create the zip file
	bulkDir := w.downloadCache.BulkZipDir()
	if err := os.MkdirAll(bulkDir, 0755); err != nil {
		return errors.Wrap(err, "failed to create bulk zip directory")
	}

	zipPath := w.downloadCache.BulkZipPath(compositeHash)
	if err := writeBulkZip(ctx, bulkDir, zipPath, entries, dedupedNames); err != nil {
		return err
	}

	// Get zip file size
	zipInfo, err := os.Stat(zipPath)
	if err != nil {
		return errors.Wrap(err, "failed to stat zip file")
	}

	jobLog.Info(fmt.Sprintf("bulk download zip created: %d files, %d bytes", len(entries), zipInfo.Size()), nil)

	data.ZipFilename = filepath.Base(zipPath)
	data.SizeBytes = zipInfo.Size()
	data.FileCount = len(entries)
	data.FingerprintHash = compositeHash

	return w.saveBulkDownloadResult(ctx, job, &data)
}

// firstMissing returns the first of paths that isn't on disk, or "".
func firstMissing(paths []string) string {
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			return path
		}
	}
	return ""
}

func (w *Worker) saveBulkDownloadResult(ctx context.Context, job *models.Job, data *models.JobBulkDownloadData) error {
	dataBytes, err := json.Marshal(data)
	if err != nil {
		return errors.Wrap(err, "failed to marshal bulk download result")
	}
	job.Data = string(dataBytes)
	job.DataParsed = data

	return w.jobService.UpdateJob(ctx, job, jobs.UpdateJobOptions{
		Columns: []string{"data"},
	})
}
