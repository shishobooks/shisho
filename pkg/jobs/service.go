package jobs

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	"github.com/segmentio/encoding/json"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

type RetrieveJobOptions struct {
	ID *int
}

type ListJobsOptions struct {
	Limit              *int
	Offset             *int
	Statuses           []string
	ProcessIDToExclude *string
	Type               *string
	LibraryIDOrGlobal  *int // Matches library_id = X OR library_id IS NULL

	includeTotal bool
}

type UpdateJobOptions struct {
	Columns []string
}

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db}
}

func (svc *Service) CreateJob(ctx context.Context, job *models.Job) error {
	return insertJob(ctx, svc.db, job)
}

// ErrLibraryGone is returned by QueueJob when the job's library doesn't
// exist.
var ErrLibraryGone = errors.New("library does not exist")

// ErrScanActive is returned by QueueJob for a scan when a scan covering the
// same library is already pending or running.
var ErrScanActive = errors.New("a scan is already pending or running")

// QueueJob inserts job after checking that its library, if it has one,
// exists and, for a scan, that no scan covering it is pending or running.
// The checks and the insert share a transaction, so a library deleted or a
// scan queued between them can't slip past the checks.
func (svc *Service) QueueJob(ctx context.Context, job *models.Job) error {
	return errors.WithStack(svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if job.LibraryID != nil {
			exists, err := tx.NewSelect().
				Model((*models.Library)(nil)).
				Where("id = ?", *job.LibraryID).
				Exists(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
			if !exists {
				return ErrLibraryGone
			}
		}
		if job.Type == models.JobTypeScan {
			active, err := hasActiveJob(ctx, tx, models.JobTypeScan, job.LibraryID)
			if err != nil {
				return err
			}
			if active {
				return ErrScanActive
			}
		}
		return insertJob(ctx, tx, job)
	}))
}

func insertJob(ctx context.Context, db bun.IDB, job *models.Job) error {
	now := time.Now()
	if job.CreatedAt.IsZero() {
		job.CreatedAt = now
	}
	job.UpdatedAt = job.CreatedAt

	if job.Data == "" && job.DataParsed != nil {
		// Marshal the data into a JSON string to save into the database.
		data, err := json.Marshal(job.DataParsed)
		if err != nil {
			return errors.WithStack(err)
		}
		job.Data = string(data)
	}

	_, err := db.
		NewInsert().
		Model(job).
		Returning("*").
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}

func (svc *Service) RetrieveJob(ctx context.Context, opts RetrieveJobOptions) (*models.Job, error) {
	job := &models.Job{}

	q := svc.db.
		NewSelect().
		Model(job)

	if opts.ID != nil {
		q = q.Where("j.id = ?", *opts.ID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Job")
		}
		return nil, errors.WithStack(err)
	}

	if job.Data != "" {
		// Unmarshal the data into a struct to be returned.
		err := job.UnmarshalData()
		if err != nil {
			return nil, errors.WithStack(err)
		}
	}

	return job, nil
}

func (svc *Service) ListJobs(ctx context.Context, opts ListJobsOptions) ([]*models.Job, error) {
	j, _, err := svc.listJobsWithTotal(ctx, opts)
	return j, errors.WithStack(err)
}

func (svc *Service) ListJobsWithTotal(ctx context.Context, opts ListJobsOptions) ([]*models.Job, int, error) {
	opts.includeTotal = true
	return svc.listJobsWithTotal(ctx, opts)
}

func (svc *Service) listJobsWithTotal(ctx context.Context, opts ListJobsOptions) ([]*models.Job, int, error) {
	jobs := []*models.Job{}
	var total int64
	var err error

	q := svc.db.
		NewSelect().
		Model(&jobs).
		Order("j.created_at DESC")

	if opts.Limit != nil {
		q = q.Limit(int64(*opts.Limit))
	}
	if opts.Offset != nil {
		q = q.Offset(int64(*opts.Offset))
	}
	if opts.Statuses != nil {
		q = q.WhereGroup(" AND ", func(sq *bun.SelectQuery) *bun.SelectQuery {
			for _, s := range opts.Statuses {
				sq = sq.WhereOr("j.status = ?", s)
			}
			return sq
		})
	}
	if opts.ProcessIDToExclude != nil {
		q = q.WhereGroup(" AND ", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.
				Where("j.process_id IS NULL").
				WhereOr("j.process_id != ?", *opts.ProcessIDToExclude)
		})
	}
	if opts.Type != nil {
		q = q.Where("j.type = ?", *opts.Type)
	}
	if opts.LibraryIDOrGlobal != nil {
		q = q.WhereGroup(" AND ", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.
				Where("j.library_id = ?", *opts.LibraryIDOrGlobal).
				WhereOr("j.library_id IS NULL")
		})
	}

	if opts.includeTotal {
		total, err = q.ScanAndCount(ctx)
	} else {
		err = q.Scan(ctx)
	}
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	for _, job := range jobs {
		err := job.UnmarshalData()
		if err != nil {
			return nil, 0, errors.WithStack(err)
		}
	}

	return jobs, int(total), nil
}

// HasActiveJob checks if there's a pending or in-progress job of the given type.
// If libraryID is nil, checks for any active scan.
// If libraryID is set, checks for active scan with that library_id OR library_id IS NULL (global).
func (svc *Service) HasActiveJob(ctx context.Context, jobType string, libraryID *int) (bool, error) {
	return hasActiveJob(ctx, svc.db, jobType, libraryID)
}

func hasActiveJob(ctx context.Context, db bun.IDB, jobType string, libraryID *int) (bool, error) {
	q := db.NewSelect().
		Model((*models.Job)(nil)).
		Where("type = ?", jobType).
		WhereGroup(" AND ", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Where("status = ?", models.JobStatusPending).
				WhereOr("status = ?", models.JobStatusInProgress)
		})

	if libraryID != nil {
		q = q.WhereGroup(" AND ", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.
				Where("library_id = ?", *libraryID).
				WhereOr("library_id IS NULL")
		})
	}

	count, err := q.Count(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	return count > 0, nil
}

func (svc *Service) UpdateJob(ctx context.Context, job *models.Job, opts UpdateJobOptions) error {
	if len(opts.Columns) == 0 {
		return nil
	}

	// Update updated_at.
	now := time.Now()
	job.UpdatedAt = now
	columns := append(opts.Columns, "updated_at")

	_, err := svc.db.
		NewUpdate().
		Model(job).
		Column(columns...).
		WherePK().
		Exec(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Job")
		}
		return errors.WithStack(err)
	}

	return nil
}

// ClaimJob marks job in progress and claimed by processID, but only while
// its row still has the status and process_id job was read with. It reports
// false, leaving job and its row untouched, when anything has changed the
// row since: another worker claimed it (fetchJobs can queue one pending row
// twice while the workers are busy), or it was finished or failed, as
// deleting its library does. Claiming a failed job would revive it with its
// library_id nulled by the delete, which reads as a job for every library.
//
// A job read in progress belongs to a process that has stopped, since
// fetchJobs skips this process's own, so claiming it resumes the job.
func (svc *Service) ClaimJob(ctx context.Context, job *models.Job, processID string) (bool, error) {
	if job.Status != models.JobStatusPending && job.Status != models.JobStatusInProgress {
		return false, nil
	}
	now := time.Now()
	res, err := svc.db.NewUpdate().
		Model((*models.Job)(nil)).
		Set("status = ?", models.JobStatusInProgress).
		Set("process_id = ?", processID).
		Set("updated_at = ?", now).
		Where("id = ?", job.ID).
		Where("status = ?", job.Status).
		Where("process_id IS ?", job.ProcessID).
		Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, errors.WithStack(err)
	}
	if n == 0 {
		return false, nil
	}
	job.Status = models.JobStatusInProgress
	job.ProcessID = &processID
	job.UpdatedAt = now
	return true, nil
}

// FinishJob sets the status of a job processID claimed, completed or
// failed, but only while its row is still in progress under that claim. It
// reports false, leaving job and its row untouched, when the job was failed
// while it ran, as deleting its library does, so a run that then succeeds
// doesn't overwrite that.
func (svc *Service) FinishJob(ctx context.Context, job *models.Job, processID, status string) (bool, error) {
	now := time.Now()
	res, err := svc.db.NewUpdate().
		Model((*models.Job)(nil)).
		Set("status = ?", status).
		Set("updated_at = ?", now).
		Where("id = ?", job.ID).
		Where("status = ?", models.JobStatusInProgress).
		Where("process_id = ?", processID).
		Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, errors.WithStack(err)
	}
	if n == 0 {
		return false, nil
	}
	job.Status = status
	job.UpdatedAt = now
	return true, nil
}

// CleanupOldJobs deletes completed and failed jobs older than the retention period.
// Associated job_logs are deleted automatically via ON DELETE CASCADE.
func (svc *Service) CleanupOldJobs(ctx context.Context, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}

	cutoff := time.Now().AddDate(0, 0, -retentionDays)

	res, err := svc.db.NewDelete().
		Model((*models.Job)(nil)).
		Where("created_at < ?", cutoff).
		Where("status IN (?, ?)", models.JobStatusCompleted, models.JobStatusFailed).
		Exec(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}

	count, err := res.RowsAffected()
	if err != nil {
		return 0, errors.WithStack(err)
	}

	return count, nil
}
