package uploads

import (
	"context"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/uptrace/bun"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/tus/tusd/v2/pkg/filestore"
	tushandler "github.com/tus/tusd/v2/pkg/handler"
	"github.com/tus/tusd/v2/pkg/memorylocker"
	"golang.org/x/exp/slog"
)

// TransferBasePath is where the browser sends each file's pieces, as
// TransferBasePath + its storage id.
const TransferBasePath = "/api/uploads/transfers/"

// activeEvery is how often a transfer still going counts as activity on
// its Upload, so a long one doesn't write on every piece.
const activeEvery = time.Minute

// transfers are the tus side of uploading: the store that writes each
// piece straight to disk in upload_dir, and the handler that speaks the
// protocol. Shisho creates each file's transfer itself (StartTransfer), so
// it can refuse one before anything is sent and name it by its own id.
type transfers struct {
	store   filestore.FileStore
	handler *tushandler.UnroutedHandler
}

// tus builds the transfers on first use, creating upload_dir.
func (s *Service) tus() (*transfers, error) {
	s.transfersOnce.Do(func() {
		dir := s.dir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			s.transfersErr = errors.WithStack(err)
			return
		}
		store := filestore.New(dir)
		// Files are moved into Libraries as they are, so they're made
		// readable as any other file there.
		store.DirModePerm = 0o755
		store.FileModePerm = 0o644
		composer := tushandler.NewStoreComposer()
		composer.UseCore(store)
		memorylocker.New().UseIn(composer)
		handler, err := tushandler.NewUnroutedHandler(tushandler.Config{
			StoreComposer:        composer,
			BasePath:             TransferBasePath,
			DisableDownload:      true,
			DisableTermination:   true,
			DisableConcatenation: true,
			// The web app and the API are one origin.
			Cors:                      &tushandler.CorsConfig{Disable: true},
			Logger:                    slog.New(slog.NewTextHandler(io.Discard, nil)),
			PreFinishResponseCallback: s.transferFinished,
		})
		if err != nil {
			s.transfersErr = errors.WithStack(err)
			return
		}
		s.transfers = &transfers{store: store, handler: handler}
	})
	return s.transfers, s.transfersErr
}

// StartTransfer makes ready to receive one of the user's files that's
// still to arrive. A transfer already started is kept, so the browser
// continues it from what has arrived. A file that would leave less than
// FreeSpaceReserve free in upload_dir, counting what other transfers still
// have to send, is refused before any of it is sent.
func (s *Service) StartTransfer(ctx context.Context, user *models.User, fileID int) error {
	s.ensureRecovered(ctx)
	if err := s.disabledFor(ctx, user); err != nil {
		return err
	}
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return err
	}
	unlock := s.lock(upload.ID)
	defer unlock()
	file := &models.UploadFile{}
	err = s.db.NewSelect().Model(file).Where("uf.id = ?", fileID).Where("uf.upload_id = ?", upload.ID).Scan(ctx)
	if isNoRows(err) {
		return ErrFileNotFound
	}
	if err != nil {
		return errors.WithStack(err)
	}
	if file.Status != models.UploadFileStatusWaiting {
		return ErrTransferDone
	}
	tr, err := s.tus()
	if err != nil {
		return err
	}
	if _, started, err := s.received(file); err != nil {
		return err
	} else if started {
		return nil
	}
	// Transfers are admitted one at a time, across every user, so two
	// can't both count the same free space.
	s.admitting.Lock()
	defer s.admitting.Unlock()
	// What's still to arrive is read before the free space: bytes that
	// arrive in between are then counted twice, never missed.
	pending, err := s.pendingBytes(ctx)
	if err != nil {
		return err
	}
	free, err := s.freeSpace(s.dir())
	if err != nil {
		return err
	}
	if free-pending-file.Size < FreeSpaceReserve {
		return ErrNotEnoughSpace
	}
	if _, err := tr.store.NewUpload(ctx, tushandler.FileInfo{ID: file.StorageID, Size: file.Size, MetaData: tushandler.MetaData{}}); err != nil {
		return errors.WithStack(err)
	}
	return s.touch(ctx, s.db, upload, false)
}

// pendingBytes is what transfers already started still have to send, in
// every user's Uploads. A file taken out partway counts too: put back, it
// carries on without being admitted again.
func (s *Service) pendingBytes(ctx context.Context) (int64, error) {
	var files []*models.UploadFile
	err := s.db.NewSelect().Model(&files).
		Join("JOIN uploads AS u ON u.id = uf.upload_id").
		Where("u.status = ?", models.UploadStatusOpen).
		Where("uf.status IN (?)", bun.List([]string{models.UploadFileStatusWaiting, models.UploadFileStatusRemoved})).
		Scan(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	var pending int64
	for _, f := range files {
		received, started, err := s.received(f)
		if err != nil {
			return 0, err
		}
		if started && received < f.Size {
			pending += f.Size - received
		}
	}
	return pending, nil
}

// ServeTransfer answers the tus requests for one of the user's files: HEAD
// for how much has arrived, and PATCH for the next piece.
func (s *Service) ServeTransfer(w http.ResponseWriter, r *http.Request, user *models.User, storageID string) error {
	ctx := r.Context()
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return err
	}
	file := &models.UploadFile{}
	err = s.db.NewSelect().Model(file).Where("uf.storage_id = ?", storageID).Where("uf.upload_id = ?", upload.ID).Scan(ctx)
	if isNoRows(err) {
		return ErrFileNotFound
	}
	if err != nil {
		return errors.WithStack(err)
	}
	if file.Status != models.UploadFileStatusWaiting {
		return ErrTransferDone
	}
	if _, started, err := s.received(file); err != nil {
		return err
	} else if !started {
		return ErrFileNotFound
	}
	tr, err := s.tus()
	if err != nil {
		return err
	}
	serve := tr.handler.HeadFile
	if r.Method == http.MethodPatch {
		serve = tr.handler.PatchFile
		if s.now().Sub(upload.ActiveAt) > activeEvery {
			if err := s.touch(ctx, s.db, upload, false); err != nil {
				return err
			}
		}
	}
	// The handler reads the transfer's id from the whole path.
	req := r.Clone(ctx)
	req.URL.Path = storageID
	tr.handler.Middleware(http.HandlerFunc(serve)).ServeHTTP(w, req)
	return nil
}

// transferFinished runs when a file's last piece is written, before the
// browser hears. The file is checked in the background.
func (s *Service) transferFinished(hook tushandler.HookEvent) (tushandler.HTTPResponse, error) {
	ctx := s.ctx
	file := &models.UploadFile{}
	err := s.db.NewSelect().Model(file).Where("uf.storage_id = ?", hook.Upload.ID).Scan(ctx)
	if err != nil {
		logger.FromContext(ctx).Err(err).Error("failed to find an uploaded file that arrived")
		return tushandler.HTTPResponse{}, nil
	}
	if err := s.markArrived(ctx, file); err != nil {
		logger.FromContext(ctx).Err(err).Error("failed to record an uploaded file that arrived")
	}
	return tushandler.HTTPResponse{}, nil
}

// markArrived records that a file has fully arrived and starts checking it.
func (s *Service) markArrived(ctx context.Context, file *models.UploadFile) error {
	res, err := s.db.NewUpdate().Model((*models.UploadFile)(nil)).
		Set("status = ?", models.UploadFileStatusChecking).
		Set("updated_at = ?", s.now()).
		Where("id = ?", file.ID).
		Where("status = ?", models.UploadFileStatusWaiting).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	upload := &models.Upload{ID: file.UploadID}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		return errors.WithStack(err)
	}
	if err := s.touch(ctx, s.db, upload, false); err != nil {
		return err
	}
	s.publish(upload)
	s.background(func(ctx context.Context) { s.check(ctx, file.ID) })
	return nil
}
