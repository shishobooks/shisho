package worker

import (
	"context"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/epub"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
)

// checkUnchangedFileDRM checks an unchanged main File that awaits the DRM
// check, which EPUBs imported before every File Type was checked get once
// (ADR 0031). A DRM-protected one goes through scanFileByID, whose parse
// turns it down and removes it as it would a File replaced by a
// DRM-protected copy, with the same warning. Any other is only marked
// checked: nothing else about it is read or written, so a scan still skips
// it. It returns scanFileByID's result when it ran, and nil otherwise; a
// File it couldn't check is logged and checked again by the next scan.
//
// file may be the scan cache's copy, which other workers read, so it is
// never changed here.
func (w *Worker) checkUnchangedFileDRM(ctx context.Context, file *models.File, opts ScanOptions, cache *ScanCache) (*ScanResult, error) {
	if !file.DRMCheckPending || file.FileRole != models.FileRoleMain || file.FileType != models.FileTypeEPUB {
		return nil, nil
	}
	logWarn := func(msg string, data logger.Data) {
		logger.FromContext(ctx).Warn(msg, data)
		if opts.JobLog != nil {
			opts.JobLog.Warn(msg, data)
		}
	}
	err := epub.CheckDRM(file.Filepath)
	if errors.Is(err, mediafile.ErrDRMProtected) {
		return w.scanFileByID(ctx, ScanOptions{FileID: file.ID, JobLog: opts.JobLog}, cache)
	}
	if err != nil {
		logWarn("could not check file for DRM", logger.Data{"file_id": file.ID, "path": file.Filepath, "error": err.Error()})
		return nil, nil
	}
	w.markDRMChecked(ctx, file.ID, logWarn)
	return nil, nil
}

// markDRMChecked records that a File no longer awaits the DRM check, once
// its parse or the check itself found it DRM-free. Only this column is
// written: a check isn't an edit, so updated_at, which keys the File's cover
// URLs and moves it in the change log, stays put.
func (w *Worker) markDRMChecked(ctx context.Context, fileID int, logWarn func(string, logger.Data)) {
	if _, err := w.db.NewUpdate().Table("files").
		Set("drm_check_pending = FALSE").
		Where("id = ?", fileID).
		Where("drm_check_pending").
		Exec(ctx); err != nil {
		logWarn("could not record file's DRM check", logger.Data{"file_id": fileID, "error": err.Error()})
	}
}
