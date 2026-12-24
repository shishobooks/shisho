package models

import (
	"time"

	"github.com/pkg/errors"
	"github.com/segmentio/encoding/json"
	"github.com/uptrace/bun"
)

const (
	//tygo:emit export type JobStatus = typeof JobStatusPending | typeof JobStatusInProgress | typeof JobStatusCompleted | typeof JobStatusFailed;
	JobStatusPending    = "pending"
	JobStatusInProgress = "in_progress"
	JobStatusCompleted  = "completed"
	JobStatusFailed     = "failed"
)

const (
	//tygo:emit export type JobType = typeof JobTypeExport | typeof JobTypeScan | typeof JobTypeBulkDownload | typeof JobTypeHashGeneration | typeof JobTypeRecomputeReview | typeof JobTypeSidecarRewrite;
	JobTypeExport          = "export"
	JobTypeScan            = "scan"
	JobTypeBulkDownload    = "bulk_download"
	JobTypeHashGeneration  = "hash_generation"
	JobTypeRecomputeReview = "recompute_review"
	JobTypeSidecarRewrite  = "sidecar_rewrite"
)

type Job struct {
	bun.BaseModel `bun:"table:jobs,alias:j" tstype:"-"`

	ID         int         `bun:",pk,nullzero" json:"id"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
	Type       string      `bun:",nullzero" json:"type" tstype:"JobType"`
	Status     string      `bun:",nullzero" json:"status" tstype:"JobStatus"`
	Data       string      `bun:",nullzero" json:"-"`
	DataParsed interface{} `bun:"-" json:"data" tstype:"JobExportData | JobScanData | JobBulkDownloadData | JobHashGenerationData | JobRecomputeReviewData | JobSidecarRewriteData"`
	Progress   int         `json:"progress"`
	ProcessID  *string     `json:"process_id,omitempty"`
	LibraryID  *int        `json:"library_id,omitempty"`
	// CreatedByUserID is the user who requested the job through POST /api/jobs.
	// It is nil for jobs enqueued any other way, such as by library saves,
	// review settings, the scheduler, or the worker.
	CreatedByUserID *int `json:"created_by_user_id,omitempty"`
}

func (job *Job) UnmarshalData() error {
	switch job.Type {
	case JobTypeExport:
		job.DataParsed = &JobExportData{}
	case JobTypeScan:
		job.DataParsed = &JobScanData{}
	case JobTypeBulkDownload:
		job.DataParsed = &JobBulkDownloadData{}
	case JobTypeHashGeneration:
		job.DataParsed = &JobHashGenerationData{}
	case JobTypeRecomputeReview:
		job.DataParsed = &JobRecomputeReviewData{}
	case JobTypeSidecarRewrite:
		job.DataParsed = &JobSidecarRewriteData{}
	}

	err := json.Unmarshal([]byte(job.Data), job.DataParsed)
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}

type JobExportData struct{}

// JobScanData is the payload for a scan job.
type JobScanData struct {
	// ScanForNewMetadata runs Scan for new metadata on every main File, as
	// the single-file rescan does, including Files whose size and modified
	// time haven't changed since the last scan, which a normal scan skips.
	ScanForNewMetadata bool `json:"scan_for_new_metadata,omitempty"`
	// PluginScope and PluginID name one metadata enricher, only with
	// ScanForNewMetadata: Files already in the library are searched with
	// that plugin alone, as Enrich books does after installing it. Files
	// the scan finds for the first time still use every automatic plugin.
	// Both are set or neither is.
	PluginScope string `json:"plugin_scope,omitempty"`
	PluginID    string `json:"plugin_id,omitempty"`
}

// EnrichesWithOnePlugin reports whether the scan names one plugin to run on
// the Files already in the library.
func (d *JobScanData) EnrichesWithOnePlugin() bool {
	return d != nil && d.ScanForNewMetadata && d.PluginScope != "" && d.PluginID != ""
}

// JobScanProgress is the payload of a scan.progress event: how far a scan
// job has got through one library. It carries only ids and counts, since
// every signed-in user receives it.
type JobScanProgress struct {
	JobID              int  `json:"job_id"`
	LibraryID          int  `json:"library_id"`
	ScanForNewMetadata bool `json:"scan_for_new_metadata"`
	// FilesFound counts the files the scan has found to scan so far.
	FilesFound int `json:"files_found"`
	// FilesScanned counts the found files the scan has finished with.
	FilesScanned int `json:"files_scanned"`
	// BooksImported counts the Books the scan has created.
	BooksImported int `json:"books_imported"`
	// Done is set on the last event for the library, once the scan has
	// finished with it.
	Done bool `json:"done"`
}

// JobHashGenerationData is the payload for a hash generation job.
// The job processes all files in the given library that do not yet have
// a sha256 fingerprint in file_fingerprints.
type JobHashGenerationData struct {
	LibraryID int `json:"library_id"`
}

// JobSidecarRewriteData is the payload for a sidecar rewrite job, which
// rewrites the sidecars of every Book marked stale by a rename or merge
// (books.sidecars_stale_at). It needs no input.
type JobSidecarRewriteData struct{}

type JobRecomputeReviewData struct {
	// ClearOverrides, when true, sets review_override and review_overridden_at to NULL
	// for every main file before recomputing reviewed.
	ClearOverrides bool `json:"clear_overrides"`
}

type JobBulkDownloadData struct {
	// Input (set on creation)
	FileIDs            []int `json:"file_ids"`
	EstimatedSizeBytes int64 `json:"estimated_size_bytes"`

	// Result (set on completion)
	ZipFilename     string `json:"zip_filename,omitempty"`
	SizeBytes       int64  `json:"size_bytes,omitempty"`
	FileCount       int    `json:"file_count,omitempty"`
	FingerprintHash string `json:"fingerprint_hash,omitempty"`
}
