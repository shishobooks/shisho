package reading

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// The transitions return these when the Book's current Read-throughs don't
// allow them, which the handlers render as 422 invalid_state.
var (
	ErrAlreadyUnderway = errors.New("a read-through is already underway")
	ErrNothingUnderway = errors.New("no read-through is underway")
	ErrAlreadyPaused   = errors.New("the read-through is already paused")
	ErrNotPaused       = errors.New("the read-through is not paused")
)

// UpdateReadThroughDays returns these for days it rejects, which the
// handlers render as 422 validation_error.
var (
	ErrEndDayWhileUnderway = errors.New("a read-through underway has no end day")
	ErrEndBeforeBegin      = errors.New("the end day is before the begin day")
)

// ErrReadThroughNotFound is returned for a Read-through that doesn't exist
// or belongs to another user.
var ErrReadThroughNotFound = errors.New("read-through not found")

// ErrReadThroughEnded is returned for ending a Read-through that already
// ended, which the handlers render as 422 invalid_state.
var ErrReadThroughEnded = errors.New("the read-through has already ended")

// maxRatingUnits is five stars in quarter-star units.
const maxRatingUnits = 20

type Service struct {
	db *bun.DB
	// now is the update service's clock, which tests move to check its
	// time windows.
	now func() time.Time
}

func NewService(db *bun.DB) *Service {
	return newServiceWithClock(db, time.Now)
}

// newServiceWithClock is NewService on another clock, for tests of the
// position update service's time windows.
func newServiceWithClock(db *bun.DB, now func() time.Time) *Service {
	return &Service{db: db, now: now}
}

// StatusExpr is the SQL expression for userID's Reading Status of the Book
// whose id is in bookIDColumn, or NULL when there is none. bookIDColumn is
// interpolated into the SQL, so it must be a column name or an integer
// literal from code, never request input. It is the one
// place the status is derived (ADR 0013), so listings that show, filter, or
// sort on it use this expression:
//
//  1. A Read-through underway: currently_reading, or paused.
//  2. Otherwise, on To Read: to_read.
//  3. Otherwise, marked Reference: reference, whatever the ended
//     Read-throughs say (ADR 0028). Choosing Reference ends anything underway
//     and leaves To Read, so it never meets the first two.
//  4. Otherwise, the latest ended Read-through: read or did_not_finish.
//     Latest means the latest end day; undated ones rank below dated ones,
//     and ties go to the one recorded last.
func StatusExpr(userID int, bookIDColumn string) string {
	return fmt.Sprintf(`(CASE
		WHEN EXISTS (SELECT 1 FROM read_throughs rts WHERE rts.user_id = %[1]d AND rts.book_id = %[2]s AND rts.outcome = '%[3]s' AND NOT rts.paused) THEN '%[6]s'
		WHEN EXISTS (SELECT 1 FROM read_throughs rts WHERE rts.user_id = %[1]d AND rts.book_id = %[2]s AND rts.outcome = '%[3]s' AND rts.paused) THEN '%[7]s'
		WHEN EXISTS (SELECT 1 FROM user_books ubs WHERE ubs.user_id = %[1]d AND ubs.book_id = %[2]s AND ubs.to_read_position IS NOT NULL) THEN '%[8]s'
		WHEN EXISTS (SELECT 1 FROM user_books ubs WHERE ubs.user_id = %[1]d AND ubs.book_id = %[2]s AND ubs.reference) THEN '%[11]s'
		ELSE (
			SELECT CASE rts.outcome WHEN '%[4]s' THEN '%[9]s' WHEN '%[5]s' THEN '%[10]s' END
			FROM read_throughs rts
			WHERE rts.user_id = %[1]d AND rts.book_id = %[2]s AND rts.outcome != '%[3]s'
			ORDER BY rts.end_day IS NULL, rts.end_day DESC, rts.id DESC
			LIMIT 1
		)
	END)`,
		userID, bookIDColumn,
		models.ReadThroughOutcomeUnderway, models.ReadThroughOutcomeFinished, models.ReadThroughOutcomeAbandoned,
		models.ReadingStatusCurrentlyReading, models.ReadingStatusPaused, models.ReadingStatusToRead,
		models.ReadingStatusRead, models.ReadingStatusDidNotFinish, models.ReadingStatusReference,
	)
}

// StatusRankExpr is the SQL expression ranking userID's Reading Status of
// the Book whose id is in bookIDColumn, for sorting: Currently Reading 1,
// Paused 2, To Read 3, Read 4, Did Not Finish 5, Reference 6, and no status
// 7. bookIDColumn is interpolated as in StatusExpr.
func StatusRankExpr(userID int, bookIDColumn string) string {
	return fmt.Sprintf(`(CASE %s WHEN '%s' THEN 1 WHEN '%s' THEN 2 WHEN '%s' THEN 3 WHEN '%s' THEN 4 WHEN '%s' THEN 5 WHEN '%s' THEN 6 ELSE 7 END)`,
		StatusExpr(userID, bookIDColumn),
		models.ReadingStatusCurrentlyReading, models.ReadingStatusPaused, models.ReadingStatusToRead,
		models.ReadingStatusRead, models.ReadingStatusDidNotFinish, models.ReadingStatusReference)
}

// RatingUnitsExpr is the SQL expression for userID's Rating, in
// quarter-star units, of the Book whose id is in bookIDColumn, or NULL when
// unrated. bookIDColumn is interpolated as in StatusExpr.
func RatingUnitsExpr(userID int, bookIDColumn string) string {
	return fmt.Sprintf(`(SELECT ubr.rating FROM user_books ubr WHERE ubr.user_id = %d AND ubr.book_id = %s)`, userID, bookIDColumn)
}

// LastFinishedDayExpr is the SQL expression for the end day of userID's
// latest finished Read-through of the Book whose id is in bookIDColumn, or
// NULL when no finished Read-through has an end day. bookIDColumn is
// interpolated as in StatusExpr.
func LastFinishedDayExpr(userID int, bookIDColumn string) string {
	return fmt.Sprintf(`(SELECT MAX(rtf.end_day) FROM read_throughs rtf WHERE rtf.user_id = %d AND rtf.book_id = %s AND rtf.outcome = '%s')`,
		userID, bookIDColumn, models.ReadThroughOutcomeFinished)
}

// UnderwayOrderExpr is the SQL ORDER BY for userID's Books underway, the
// Book whose id is in bookIDColumn: the ones being read before the paused
// ones, each most recently begun first. bookIDColumn is interpolated as in
// StatusExpr.
func UnderwayOrderExpr(userID int, bookIDColumn string) string {
	underway := func(column string) string {
		return fmt.Sprintf(`(SELECT rtu.%s FROM read_throughs rtu WHERE rtu.user_id = %d AND rtu.book_id = %s AND rtu.outcome = '%s')`,
			column, userID, bookIDColumn, models.ReadThroughOutcomeUnderway)
	}
	return fmt.Sprintf("%[1]s ASC, %[2]s IS NULL, %[2]s DESC, %[3]s DESC", underway("paused"), underway("begin_day"), underway("id"))
}

// UnderwayFilterExpr is the SQL condition that userID has a Read-through
// underway on the Book whose id is in bookIDColumn, interpolated as in
// StatusExpr.
func UnderwayFilterExpr(userID int, bookIDColumn string) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM read_throughs rtu WHERE rtu.user_id = %d AND rtu.book_id = %s AND rtu.outcome = '%s')`,
		userID, bookIDColumn, models.ReadThroughOutcomeUnderway)
}

// Filter keeps the Books whose reader's Reading Status is any of Statuses,
// where models.ReadingStatusFilterNone matches Books with none, and that the
// reader rated within RatingMin and RatingMax stars, both ends included.
// Empty fields don't filter.
type Filter struct {
	Statuses  []string
	RatingMin *float64
	RatingMax *float64
}

// Validate refuses a rating range whose minimum is above its maximum.
func (f Filter) Validate() error {
	if f.RatingMin != nil && f.RatingMax != nil && *f.RatingMin > *f.RatingMax {
		return errcodes.ValidationError("The minimum rating is above the maximum.")
	}
	return nil
}

// Apply adds f, read from readerID's reading data, to q, whose Book id is
// in bookIDColumn, interpolated as in StatusExpr.
func (f Filter) Apply(q *bun.SelectQuery, readerID int, bookIDColumn string) *bun.SelectQuery {
	if len(f.Statuses) > 0 {
		// No status reads as "none", so one IN matches any mix of values
		// and the status is derived once per row.
		q = q.Where(fmt.Sprintf("COALESCE(%s, '%s') IN (?)", StatusExpr(readerID, bookIDColumn), models.ReadingStatusFilterNone), bun.List(f.Statuses))
	}
	rating := RatingUnitsExpr(readerID, bookIDColumn)
	if f.RatingMin != nil {
		q = q.Where(rating+" >= ?", *f.RatingMin*4)
	}
	if f.RatingMax != nil {
		q = q.Where(rating+" <= ?", *f.RatingMax*4)
	}
	return q
}

// progressExpr is the SQL expression for how far through the Book in
// bookIDColumn userID is: the furthest of its main Files' positions in the
// Read-through underway. A File merged or moved in keeps its place from
// elsewhere, and a link can open a place in a File, neither of which is progress
// in this read until the File is read here.
// bookIDColumn is interpolated as in StatusExpr.
func progressExpr(userID int, bookIDColumn string) string {
	return fmt.Sprintf(`(SELECT MAX(rp.percentage) FROM reading_positions AS rp
		JOIN files AS f ON f.id = rp.file_id
		WHERE rp.user_id = %[1]d AND f.book_id = %[2]s AND f.file_role = '%[3]s'
		AND EXISTS (SELECT 1 FROM reading_position_updates AS rpu
			JOIN read_throughs AS rt ON rt.id = rpu.read_through_id
			WHERE rpu.file_id = rp.file_id AND NOT rpu.opened AND rt.user_id = %[1]d AND rt.book_id = %[2]s AND rt.outcome = '%[4]s'))`,
		userID, bookIDColumn, models.FileRoleMain, models.ReadThroughOutcomeUnderway)
}

// LastReadExpr is the SQL expression for when userID last read the Book in
// bookIDColumn: the latest reading on the Read-through underway, or NULL with
// none, so activity from an earlier read or a look back at a finished Book
// doesn't count. That's its latest logged update, or the latest of its
// Sessions that know only their day (ADR 0039), whichever is later. Neither
// a place a link opened nor reading a supplement counts, since neither is
// reading the Book. A File since deleted leaves its update's File empty, and
// that reading still happened. bookIDColumn is interpolated as in StatusExpr.
//
// It compares a day-only Session's stored placeholder, the time of day it
// stands for in UTC, so the order needs no time zone and the Shisho app,
// which sorts on ReadThroughsLastRead, agrees with it. That can misorder one
// against an update on the day before or after it, by the user's offset from
// UTC. Responses that show Last read go by lastReadOf, which compares them in
// the user's zone.
func LastReadExpr(userID int, bookIDColumn string) string {
	underway := underwayOf(userID, bookIDColumn)
	return fmt.Sprintf(`NULLIF(MAX(COALESCE(%s, ''), COALESCE(%s, '')), '')`,
		lastUpdateExpr(underway), lastDayOnlyExpr(underway))
}

// underwayOf is the SQL condition that the Read-through rt is userID's
// underway one of the Book in bookIDColumn, interpolated as in StatusExpr.
func underwayOf(userID int, bookIDColumn string) string {
	return fmt.Sprintf("rt.user_id = %d AND rt.book_id = %s AND rt.outcome = '%s'",
		userID, bookIDColumn, models.ReadThroughOutcomeUnderway)
}

// lastUpdateExpr is the SQL expression for the latest update logged on the
// Read-throughs rt that readThroughs, a condition, selects. See LastReadExpr.
func lastUpdateExpr(readThroughs string) string {
	return fmt.Sprintf(`(SELECT MAX(rpu.occurred_at) FROM reading_position_updates AS rpu
		JOIN read_throughs AS rt ON rt.id = rpu.read_through_id
		WHERE %s AND NOT rpu.opened
		AND NOT EXISTS (SELECT 1 FROM files AS f WHERE f.id = rpu.file_id AND f.file_role = '%s'))`,
		readThroughs, models.FileRoleSupplement)
}

// lastDayOnlyExpr is the SQL expression for the latest placeholder end of
// the Sessions that know only their day on the Read-throughs rt that
// readThroughs, a condition, selects. A placeholder falls on its Session's
// day in UTC, so the latest is on the latest day.
func lastDayOnlyExpr(readThroughs string) string {
	return fmt.Sprintf(`(SELECT MAX(rs.ended_at) FROM reading_sessions AS rs
		JOIN read_throughs AS rt ON rt.id = rs.read_through_id
		WHERE %s AND rs.session_day IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM files AS f WHERE f.id = rs.file_id AND f.file_role = '%s'))`,
		readThroughs, models.FileRoleSupplement)
}

// lastRead is when a Book or Read-through was last read, as responses send
// it.
type lastRead struct {
	// At is the time, or for a Session that knows only its day, its
	// placeholder in the user's zone.
	At *time.Time
	// Day is the Session's day when the latest reading knows only its day,
	// and nil otherwise.
	Day *string
}

// lastReadOf picks the later of update, the latest update logged, and
// dayOnly, the latest placeholder of a Session that knows only its day. The
// one on the later day in loc wins. On the same day the placeholder, placed in
// loc, breaks the tie, and an update at the same moment wins, since its time
// is known.
func lastReadOf(update, dayOnly *time.Time, loc *time.Location) lastRead {
	if dayOnly == nil {
		return lastRead{At: update}
	}
	// The placeholder stands for a time of day on the Session's day in UTC.
	// Placed in loc it can land on the next day, where loc skipped that time,
	// so the day comes from the placeholder as stored.
	day := dayOnly.UTC().Format(time.DateOnly)
	placed := InZone(*dayOnly, loc)
	if update != nil {
		// Days are YYYY-MM-DD, so they compare as strings.
		updateDay := update.In(loc).Format(time.DateOnly)
		if updateDay > day || (updateDay == day && !placed.After(*update)) {
			return lastRead{At: update}
		}
	}
	return lastRead{At: &placed, Day: &day}
}

// lastReadLocation is userID's zone when any of times is set, and UTC,
// without looking it up, when none is, since then nothing is placed in it.
func lastReadLocation(ctx context.Context, db bun.IDB, userID int, times ...*time.Time) (*time.Location, error) {
	for _, at := range times {
		if at != nil {
			return userLocation(ctx, db, userID)
		}
	}
	return time.UTC, nil
}

// ReadThroughsLastRead is when each of userID's Read-throughs among ids was
// last read, as LastReadExpr sorts the one underway: its latest update, or
// the latest of its Sessions that know only their day, compared and given as
// the stored placeholder, the time of day it stands for in UTC. Those Sessions
// only ever count on their day, so the value is for ordering, and it doesn't
// change with the user's zone. One never read is left out.
func ReadThroughsLastRead(ctx context.Context, db bun.IDB, userID int, ids []int) (map[int]time.Time, error) {
	out := map[int]time.Time{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ReadThroughID int       `bun:"read_through_id"`
		At            time.Time `bun:"at"`
	}
	err := db.NewRaw(`SELECT rpu.read_through_id, MAX(rpu.occurred_at) AS at FROM reading_position_updates AS rpu
		WHERE rpu.user_id = ? AND rpu.read_through_id IN (?) AND NOT rpu.opened
		AND NOT EXISTS (SELECT 1 FROM files AS f WHERE f.id = rpu.file_id AND f.file_role = ?)
		GROUP BY rpu.read_through_id
		UNION ALL
		SELECT rs.read_through_id, MAX(rs.ended_at) AS at FROM reading_sessions AS rs
		WHERE rs.user_id = ? AND rs.read_through_id IN (?) AND rs.session_day IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM files AS f WHERE f.id = rs.file_id AND f.file_role = ?)
		GROUP BY rs.read_through_id`,
		userID, bun.List(ids), models.FileRoleSupplement, userID, bun.List(ids), models.FileRoleSupplement).
		Scan(ctx, &rows)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for _, r := range rows {
		if at, ok := out[r.ReadThroughID]; !ok || r.At.After(at) {
			out[r.ReadThroughID] = r.At
		}
	}
	return out, nil
}

// AttachReading sets ReadingStatus, Rating, ReadingProgress, LastReadAt, and LastReadDay on
// each Book to userID's. Only a listing served to userID may call it, since all
// are private.
func AttachReading(ctx context.Context, db bun.IDB, userID int, books []*models.Book) error {
	if len(books) == 0 {
		return nil
	}
	ids := make([]int, 0, len(books))
	for _, b := range books {
		ids = append(ids, b.ID)
	}
	type row struct {
		ID          int        `bun:"id"`
		Status      *string    `bun:"status"`
		RatingUnits *int       `bun:"rating"`
		Progress    *float64   `bun:"progress"`
		LastUpdate  *time.Time `bun:"last_update_at"`
		LastDayOnly *time.Time `bun:"last_day_only_at"`
	}
	var rows []row
	err := db.NewSelect().
		TableExpr("books AS b").
		Column("b.id").
		ColumnExpr(StatusExpr(userID, "b.id")+" AS status").
		ColumnExpr("ub.rating").
		ColumnExpr(progressExpr(userID, "b.id")+" AS progress").
		ColumnExpr(lastUpdateExpr(underwayOf(userID, "b.id"))+" AS last_update_at").
		ColumnExpr(lastDayOnlyExpr(underwayOf(userID, "b.id"))+" AS last_day_only_at").
		Join("LEFT JOIN user_books AS ub ON ub.book_id = b.id AND ub.user_id = ?", userID).
		Where("b.id IN (?)", bun.List(ids)).
		Scan(ctx, &rows)
	if err != nil {
		return errors.WithStack(err)
	}
	byID := make(map[int]row, len(rows))
	dayOnly := make([]*time.Time, 0, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
		dayOnly = append(dayOnly, r.LastDayOnly)
	}
	loc, err := lastReadLocation(ctx, db, userID, dayOnly...)
	if err != nil {
		return err
	}
	for _, b := range books {
		r := byID[b.ID]
		b.ReadingStatus = r.Status
		b.Rating = RatingStars(r.RatingUnits)
		b.ReadingProgress = r.Progress
		last := lastReadOf(r.LastUpdate, r.LastDayOnly, loc)
		b.LastReadAt = last.At
		b.LastReadDay = last.Day
	}
	return nil
}

// BookReading is one user's reading record for one Book.
type BookReading struct {
	Status       *string
	RatingUnits  *int
	OnToRead     bool
	PageFlow     *string
	ReadThroughs []*models.ReadThrough
	// Positions holds the Reading Position of each of the Book's Files that has one.
	Positions []*models.ReadingPosition
	// Progress is the Book's: see progressExpr.
	Progress *float64
	// LastReadAt is the Book's: see LastReadExpr.
	LastReadAt *time.Time
	// LastReadDay is the day of the latest reading when it knows only its
	// day, and nil otherwise.
	LastReadDay *string
}

// BookLibraryID returns the library of bookID, or sql.ErrNoRows when there
// is no such Book.
func (svc *Service) BookLibraryID(ctx context.Context, bookID int) (int, error) {
	var libraryID int
	err := svc.db.NewSelect().
		Model((*models.Book)(nil)).
		Column("b.library_id").
		Where("b.id = ?", bookID).
		Scan(ctx, &libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return libraryID, errors.WithStack(err)
}

// RetrieveBookReading loads userID's reading record for bookID.
func (svc *Service) RetrieveBookReading(ctx context.Context, userID, bookID int) (*BookReading, error) {
	result := &BookReading{ReadThroughs: []*models.ReadThrough{}, Positions: []*models.ReadingPosition{}}

	underway := underwayOf(userID, strconv.Itoa(bookID))
	var lastUpdate, lastDayOnly *time.Time
	err := svc.db.NewSelect().
		ColumnExpr(StatusExpr(userID, strconv.Itoa(bookID))+" AS status").
		ColumnExpr(progressExpr(userID, strconv.Itoa(bookID))+" AS progress").
		ColumnExpr(lastUpdateExpr(underway)+" AS last_update_at").
		ColumnExpr(lastDayOnlyExpr(underway)+" AS last_day_only_at").
		Scan(ctx, &result.Status, &result.Progress, &lastUpdate, &lastDayOnly)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	loc, err := lastReadLocation(ctx, svc.db, userID, lastDayOnly)
	if err != nil {
		return nil, err
	}
	last := lastReadOf(lastUpdate, lastDayOnly, loc)
	result.LastReadAt, result.LastReadDay = last.At, last.Day

	err = svc.db.NewSelect().
		Model(&result.ReadThroughs).
		Where("rt.user_id = ? AND rt.book_id = ?", userID, bookID).
		OrderExpr("rt.outcome = ? DESC, rt.end_day IS NULL, rt.end_day DESC, rt.id DESC", models.ReadThroughOutcomeUnderway).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	userBook := &models.UserBook{}
	err = svc.db.NewSelect().
		Model(userBook).
		Where("ub.user_id = ? AND ub.book_id = ?", userID, bookID).
		Scan(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.WithStack(err)
	}
	if err == nil {
		result.RatingUnits = userBook.Rating
		result.OnToRead = userBook.ToReadPosition != nil
		result.PageFlow = userBook.PageFlow
	}

	err = svc.db.NewSelect().
		Model(&result.Positions).
		Where("rp.user_id = ?", userID).
		Where("rp.file_id IN (SELECT id FROM files WHERE book_id = ?)", bookID).
		OrderExpr("rp.file_id").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return result, nil
}

// ToReadPlace returns bookID's 1-based place on userID's To Read, counting
// only Books in libraryIDs (nil for every library), as the To Read page
// lists them. Call it only for a Book on To Read.
func (svc *Service) ToReadPlace(ctx context.Context, userID, bookID int, libraryIDs []int) (int, error) {
	q := svc.db.NewSelect().
		TableExpr("user_books AS other").
		Join("JOIN user_books AS this ON this.user_id = other.user_id AND this.book_id = ?", bookID).
		Where("other.user_id = ? AND other.to_read_position IS NOT NULL", userID).
		// The To Read listing orders by position, then book id.
		Where("(other.to_read_position < this.to_read_position OR (other.to_read_position = this.to_read_position AND other.book_id < this.book_id))")
	if libraryIDs != nil {
		q = q.Where("other.book_id IN (SELECT id FROM books WHERE library_id IN (?))", bun.List(libraryIDs))
	}
	ahead, err := q.Count(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	return int(ahead) + 1, nil
}

// Start begins a new Read-through on today, takes the Book off To Read, and
// resets the Book's Reading Positions so its readers open at the start.
// Reading a finished or abandoned Book again is the same transition. It's the
// user's explicit choice, so it clears Reference.
func (svc *Service) Start(ctx context.Context, userID, bookID int, today string) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		now := svc.now()
		if _, err := startReadThrough(ctx, tx, userID, bookID, today, now, now, 0); err != nil {
			return err
		}
		return chooseStatus(ctx, tx, userID, bookID, false, now)
	})
}

// startReadThrough inserts a Read-through underway begun on day, at began,
// takes the Book off To Read, and resets the Book's Reading Positions saved
// by then except on keepFileID (0 keeps none), whose update started it.
func startReadThrough(ctx context.Context, tx bun.Tx, userID, bookID int, day string, now, began time.Time, keepFileID int) (*models.ReadThrough, error) {
	var leftPosition *int
	err := tx.NewSelect().
		Model((*models.UserBook)(nil)).
		Column("ub.to_read_position").
		Where("ub.user_id = ? AND ub.book_id = ?", userID, bookID).
		Scan(ctx, &leftPosition)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.WithStack(err)
	}
	rt := &models.ReadThrough{
		CreatedAt:          now,
		UpdatedAt:          now,
		UserID:             userID,
		BookID:             &bookID,
		BeginDay:           &day,
		Outcome:            models.ReadThroughOutcomeUnderway,
		LeftToReadPosition: leftPosition,
		BeganAt:            &began,
		StateChangedAt:     &began,
	}
	_, err = tx.NewInsert().Model(rt).Exec(ctx)
	if database.IsUniqueViolation(err) {
		return nil, ErrAlreadyUnderway
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if err := resetPositions(ctx, tx, userID, bookID, keepFileID, began); err != nil {
		return nil, err
	}
	return rt, leaveToRead(ctx, tx, userID, bookID, began)
}

// leaveToRead takes bookID off userID's To Read, if it's there.
func leaveToRead(ctx context.Context, db bun.IDB, userID, bookID int, now time.Time) error {
	_, err := db.NewUpdate().
		Model((*models.UserBook)(nil)).
		Set("to_read_position = NULL").
		Set("updated_at = ?", now).
		Set("to_read_changed_at = ?", now).
		Where("user_id = ? AND book_id = ? AND to_read_position IS NOT NULL", userID, bookID).
		Exec(ctx)
	return errors.WithStack(err)
}

// SetPaused pauses or resumes the Read-through underway.
func (svc *Service) SetPaused(ctx context.Context, userID, bookID int, paused bool) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		underway, err := retrieveUnderway(ctx, tx, userID, bookID)
		if err != nil {
			return err
		}
		if underway == nil {
			return ErrNothingUnderway
		}
		if underway.Paused == paused {
			if paused {
				return ErrAlreadyPaused
			}
			return ErrNotPaused
		}
		underway.Paused = paused
		underway.UpdatedAt = svc.now()
		underway.StateChangedAt = &underway.UpdatedAt
		_, err = tx.NewUpdate().Model(underway).Column("paused", "updated_at", "state_changed_at").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// End ends the Read-through underway with outcome, dated the day the user
// last read it, in their time zone, or today when it has no activity.
// Finishing with nothing underway records a finished Read-through with no
// begin day ending today, for a Book read before the user tracked it;
// abandoning needs one underway. Either way the Book leaves To Read, so a
// queued Book marked read shows Read; adding it again afterwards plans a
// reread. It's the user's explicit choice, so it clears Reference.
func (svc *Service) End(ctx context.Context, userID, bookID int, outcome, today string) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		now := svc.now()
		return end(ctx, tx, userID, bookID, outcome, today, now, now)
	})
}

// end is End inside the caller's transaction, chosen at at.
func end(ctx context.Context, tx bun.Tx, userID, bookID int, outcome, today string, now, at time.Time) error {
	_, err := endMaking(ctx, tx, userID, bookID, outcome, today, now, at)
	return err
}

// endMaking is end, returning the finished Read-through it made when
// nothing was underway, or nil.
func endMaking(ctx context.Context, tx bun.Tx, userID, bookID int, outcome, today string, now, at time.Time) (*models.ReadThrough, error) {
	underway, err := retrieveUnderway(ctx, tx, userID, bookID)
	if err != nil {
		return nil, err
	}
	if underway == nil {
		if outcome != models.ReadThroughOutcomeFinished {
			return nil, ErrNothingUnderway
		}
		rt, err := insertFinishedReadThrough(ctx, tx, userID, bookID, today, now, at)
		if err != nil {
			return nil, err
		}
		return rt, chooseStatus(ctx, tx, userID, bookID, false, at)
	}

	endDay, err := manualEndDay(ctx, tx, underway, today)
	if err != nil {
		return nil, err
	}
	underway.Outcome = outcome
	underway.Paused = false
	underway.EndDay = &endDay
	underway.UpdatedAt = now
	underway.StateChangedAt = &at
	_, err = tx.NewUpdate().
		Model(underway).
		Column("outcome", "paused", "end_day", "updated_at", "state_changed_at").
		WherePK().
		Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if err := leaveToRead(ctx, tx, userID, bookID, at); err != nil {
		return nil, err
	}
	return nil, chooseStatus(ctx, tx, userID, bookID, false, at)
}

// insertFinishedReadThrough records a finished Read-through of bookID ending
// on day, at at, with no begin day, for a Book read before Shisho saw it
// begin, and takes the Book off To Read.
func insertFinishedReadThrough(ctx context.Context, tx bun.Tx, userID, bookID int, day string, now, at time.Time) (*models.ReadThrough, error) {
	rt := &models.ReadThrough{
		CreatedAt:      now,
		UpdatedAt:      now,
		UserID:         userID,
		BookID:         &bookID,
		EndDay:         &day,
		Outcome:        models.ReadThroughOutcomeFinished,
		StateChangedAt: &at,
	}
	if _, err := tx.NewInsert().Model(rt).Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	return rt, leaveToRead(ctx, tx, userID, bookID, at)
}

// manualEndDay is the day ending rt by hand dates it: the day it was last
// read, or today with no activity. An edited begin day, or a change of time
// zone since, can put that before the begin day, which an end day can't be. With
// no time zone set yet, it can also be after the user's today. Listening that
// knows only its day dates it by that day (ADR 0039).
func manualEndDay(ctx context.Context, db bun.IDB, rt *models.ReadThrough, today string) (string, error) {
	// An Unlinked Read-through's Files are gone, so its own log says when it
	// was last read.
	readThroughs := fmt.Sprintf("rt.id = %d", rt.ID)
	if rt.BookID != nil {
		readThroughs = underwayOf(rt.UserID, strconv.Itoa(*rt.BookID))
	}
	var lastUpdate, lastDayOnly *time.Time
	err := db.NewSelect().
		ColumnExpr(lastUpdateExpr(readThroughs)).
		ColumnExpr(lastDayOnlyExpr(readThroughs)).
		Scan(ctx, &lastUpdate, &lastDayOnly)
	if err != nil {
		return "", errors.WithStack(err)
	}
	loc, err := lastReadLocation(ctx, db, rt.UserID, lastUpdate, lastDayOnly)
	if err != nil {
		return "", err
	}
	last := lastReadOf(lastUpdate, lastDayOnly, loc)
	if last.At == nil {
		return today, nil
	}
	day := last.At.In(loc).Format(time.DateOnly)
	if last.Day != nil {
		day = *last.Day
	}
	// Days are YYYY-MM-DD, so they compare as strings.
	if day > today {
		day = today
	}
	if rt.BeginDay != nil && day < *rt.BeginDay {
		return *rt.BeginDay, nil
	}
	return day, nil
}

func retrieveUnderway(ctx context.Context, db bun.IDB, userID, bookID int) (*models.ReadThrough, error) {
	rt := &models.ReadThrough{}
	err := db.NewSelect().
		Model(rt).
		Where("rt.user_id = ? AND rt.book_id = ? AND rt.outcome = ?", userID, bookID, models.ReadThroughOutcomeUnderway).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return rt, nil
}

// RetrieveReadThrough loads one of userID's Read-throughs, returning
// ErrReadThroughNotFound when it doesn't exist or belongs to someone else.
func (svc *Service) RetrieveReadThrough(ctx context.Context, userID, id int) (*models.ReadThrough, error) {
	return retrieveReadThrough(ctx, svc.db, userID, id)
}

func retrieveReadThrough(ctx context.Context, db bun.IDB, userID, id int) (*models.ReadThrough, error) {
	rt := &models.ReadThrough{}
	err := db.NewSelect().
		Model(rt).
		Where("rt.id = ? AND rt.user_id = ?", id, userID).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrReadThroughNotFound
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return rt, nil
}

// UpdateReadThroughDays replaces both days of rt. Nil clears a day. The
// days it had aren't kept: a reader's correction leaves a later import of
// them to be asked about, as it may be a pass of its own.
func (svc *Service) UpdateReadThroughDays(ctx context.Context, rt *models.ReadThrough, beginDay, endDay *string) error {
	if endDay != nil && rt.Outcome == models.ReadThroughOutcomeUnderway {
		return ErrEndDayWhileUnderway
	}
	// Days are YYYY-MM-DD, so they compare as strings.
	if beginDay != nil && endDay != nil && *endDay < *beginDay {
		return ErrEndBeforeBegin
	}
	rt.BeginDay = beginDay
	rt.EndDay = endDay
	rt.UpdatedAt = time.Now()
	_, err := svc.db.NewUpdate().
		Model(rt).
		Column("begin_day", "end_day", "updated_at").
		WherePK().
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteReadThrough deletes rt: the Read-through no longer counts. Its
// position updates and Reading Sessions go with it. Deleting the one
// underway takes the Book back to before it started: its Reading Positions
// reset, and a Book that left To Read to start it returns to its place. An
// Unlinked Read-through has no Book to take back.
func (svc *Service) DeleteReadThrough(ctx context.Context, rt *models.ReadThrough) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		_, err := deleteReadThrough(ctx, tx, rt, svc.now())
		return err
	})
}

// deleteReadThrough is DeleteReadThrough inside the caller's transaction,
// reporting whether it reset the Book's Reading Positions. rt may have been
// loaded before another change deleted it, as marking its Book Reference
// does, or moved it to another Book, as Change Book does, so it's loaded
// again and the Book it's on now is the one taken back.
func deleteReadThrough(ctx context.Context, tx bun.Tx, rt *models.ReadThrough, now time.Time) (bool, error) {
	err := tx.NewSelect().Model(rt).WherePK().Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, errors.WithStack(err)
	}
	if _, err := tx.NewDelete().Model(rt).WherePK().Exec(ctx); err != nil {
		return false, errors.WithStack(err)
	}
	if rt.Outcome != models.ReadThroughOutcomeUnderway || rt.BookID == nil {
		return false, nil
	}
	if err := resetPositions(ctx, tx, rt.UserID, *rt.BookID, 0, now); err != nil {
		return false, err
	}
	if rt.LeftToReadPosition == nil {
		return true, nil
	}
	return true, returnToRead(ctx, tx, rt.UserID, *rt.BookID, *rt.LeftToReadPosition, now)
}

// EndReadThrough ends rt, which must be underway, with outcome, by the
// rules End follows: dated the day it was last read, or today. An Unlinked
// Read-through has no Book to take off To Read. It refuses with
// ErrReadThroughEnded a Read-through that already ended.
func (svc *Service) EndReadThrough(ctx context.Context, rt *models.ReadThrough, outcome, today string) error {
	if rt.Outcome != models.ReadThroughOutcomeUnderway {
		return ErrReadThroughEnded
	}
	if rt.BookID != nil {
		return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
			// rt may have ended or been deleted since it was loaded, as marking
			// its Book Reference does, so end it only if it's still the one
			// underway.
			underway, err := retrieveUnderway(ctx, tx, rt.UserID, *rt.BookID)
			if err != nil {
				return err
			}
			if underway == nil || underway.ID != rt.ID {
				return ErrReadThroughEnded
			}
			now := svc.now()
			return end(ctx, tx, rt.UserID, *rt.BookID, outcome, today, now, now)
		})
	}
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		endDay, err := manualEndDay(ctx, tx, rt, today)
		if err != nil {
			return err
		}
		rt.Outcome = outcome
		rt.Paused = false
		rt.EndDay = &endDay
		rt.UpdatedAt = svc.now()
		rt.StateChangedAt = &rt.UpdatedAt
		res, err := tx.NewUpdate().
			Model(rt).
			Column("outcome", "paused", "end_day", "updated_at", "state_changed_at").
			WherePK().
			Where("outcome = ?", models.ReadThroughOutcomeUnderway).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		// Another request may have ended it since rt was loaded.
		if n, err := res.RowsAffected(); err != nil {
			return errors.WithStack(err)
		} else if n == 0 {
			return ErrReadThroughEnded
		}
		return nil
	})
}

// AddToRead puts bookID at the end of userID's To Read. A Book already on
// To Read keeps its place. A Book with a Read-through underway is refused
// with ErrAlreadyUnderway: starting takes a Book off To Read, and its status
// would stay Currently Reading or Paused.
func (svc *Service) AddToRead(ctx context.Context, userID, bookID int) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		underway, err := retrieveUnderway(ctx, tx, userID, bookID)
		if err != nil {
			return err
		}
		if underway != nil {
			return ErrAlreadyUnderway
		}
		_, err = appendToRead(ctx, tx, userID, []int{bookID}, svc.now())
		return err
	})
}

// AppendToRead puts bookIDs at the end of userID's To Read in their order,
// skipping Books already on it and Books with a Read-through underway, and
// returns how many it added. The caller checks the user can reach each Book.
func (svc *Service) AppendToRead(ctx context.Context, userID int, bookIDs []int) (int, error) {
	added := 0
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var err error
		added, err = appendToRead(ctx, tx, userID, bookIDs, svc.now())
		return err
	})
	return added, err
}

// appendToRead puts bookIDs after the last Book on userID's To Read, in
// their order, skipping any already on it or with a Read-through underway,
// and returns how many it added. It reads the last position once, so run
// it in a transaction; the server's one database connection runs
// transactions one at a time, so a concurrent add can't take the same
// positions.
func appendToRead(ctx context.Context, tx bun.Tx, userID int, bookIDs []int, now time.Time) (int, error) {
	var last int
	err := tx.NewSelect().
		Model((*models.UserBook)(nil)).
		ColumnExpr("COALESCE(MAX(to_read_position), 0)").
		Where("user_id = ?", userID).
		Scan(ctx, &last)
	if err != nil {
		return 0, errors.WithStack(err)
	}

	added := 0
	for _, bookID := range bookIDs {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO user_books (user_id, book_id, created_at, updated_at, to_read_position, to_read_changed_at)
			SELECT ?, ?, ?, ?, ?, ?
			WHERE NOT EXISTS (SELECT 1 FROM read_throughs WHERE user_id = ? AND book_id = ? AND outcome = ?)
			ON CONFLICT (user_id, book_id) DO UPDATE
				SET to_read_position = EXCLUDED.to_read_position, updated_at = EXCLUDED.updated_at,
					to_read_changed_at = EXCLUDED.to_read_changed_at
				WHERE user_books.to_read_position IS NULL`,
			userID, bookID, now, now, last+added+1, now,
			userID, bookID, models.ReadThroughOutcomeUnderway,
		)
		if err != nil {
			return 0, errors.WithStack(err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, errors.WithStack(err)
		}
		if n == 0 {
			continue
		}
		// Joining To Read plans a read from the start, so a Book read before
		// doesn't open at the old last page.
		if err := resetPositions(ctx, tx, userID, bookID, 0, now); err != nil {
			return 0, err
		}
		// Adding is the user's explicit choice, so it clears Reference.
		if err := chooseStatus(ctx, tx, userID, bookID, false, now); err != nil {
			return 0, err
		}
		added += int(n)
	}
	return added, nil
}

// RemoveFromToRead takes bookID off userID's To Read, if it's there.
func (svc *Service) RemoveFromToRead(ctx context.Context, userID, bookID int) error {
	return leaveToRead(ctx, svc.db, userID, bookID, time.Now())
}

// ReorderToRead puts bookIDs in this order on userID's To Read. The Books
// it names move among the places they held, so Books it leaves out (in a
// library the user can no longer reach) keep theirs; ids not on To Read are
// ignored. Positions are renumbered from 1.
func (svc *Service) ReorderToRead(ctx context.Context, userID int, bookIDs []int) error {
	return svc.ReorderToReadMoving(ctx, userID, bookIDs, nil)
}

// ReorderToReadMoving is ReorderToRead for a reorder that names the Book
// the user moved, which alone is marked moved; nil works it out from the
// orders (MovedInReorder).
func (svc *Service) ReorderToReadMoving(ctx context.Context, userID int, bookIDs []int, movedBookID *int) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var current []*models.UserBook
		err := tx.NewSelect().
			Model(&current).
			Where("ub.user_id = ? AND ub.to_read_position IS NOT NULL", userID).
			Order("ub.to_read_position ASC", "ub.book_id ASC").
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		queued := make(map[int]bool, len(current))
		for _, ub := range current {
			queued[ub.BookID] = true
		}
		named := make([]int, 0, len(bookIDs))
		seen := make(map[int]bool, len(bookIDs))
		for _, id := range bookIDs {
			if queued[id] && !seen[id] {
				named = append(named, id)
				seen[id] = true
			}
		}

		order := make([]int, len(current))
		next := 0
		for i, ub := range current {
			if seen[ub.BookID] {
				order[i] = named[next]
				next++
			} else {
				order[i] = ub.BookID
			}
		}

		// The Books the reorder moved, rather than shifted, are the ones the
		// user moved, which order the app's late moves (ADR 0024).
		before := make([]int, len(current))
		for i, ub := range current {
			before[i] = ub.BookID
		}
		moved := MovedInReorder(before, order)
		if movedBookID != nil {
			moved = map[int]bool{*movedBookID: true}
		}
		now := time.Now()
		for i, bookID := range order {
			position := i + 1
			if current[i].BookID == bookID && *current[i].ToReadPosition == position && !moved[bookID] {
				continue
			}
			q := tx.NewUpdate().
				Model((*models.UserBook)(nil)).
				Set("to_read_position = ?", position).
				Set("updated_at = ?", now).
				Where("user_id = ? AND book_id = ?", userID, bookID)
			if moved[bookID] {
				q = q.Set("to_read_changed_at = ?", now)
			}
			_, err := q.Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}

// RatingStars converts quarter-star units to stars, keeping nil as nil.
func RatingStars(units *int) *float64 {
	if units == nil {
		return nil
	}
	stars := float64(*units) / 4
	return &stars
}

// RatingUnits converts stars to quarter-star units, reporting false for a
// value that isn't a quarter step from 0.25 to 5.
func RatingUnits(stars float64) (int, bool) {
	units := stars * 4
	rounded := math.Round(units)
	if math.Abs(units-rounded) > 1e-9 || rounded < 1 || rounded > maxRatingUnits {
		return 0, false
	}
	return int(rounded), true
}

// SetRating sets userID's Rating of bookID in quarter-star units, or clears
// it when units is nil.
func (svc *Service) SetRating(ctx context.Context, userID, bookID int, units *int) error {
	return setRating(ctx, svc.db, userID, bookID, units, time.Now())
}

func setRating(ctx context.Context, db bun.IDB, userID, bookID int, units *int, now time.Time) error {
	_, err := db.NewInsert().
		Model(&models.UserBook{
			UserID:          userID,
			BookID:          bookID,
			CreatedAt:       now,
			UpdatedAt:       now,
			Rating:          units,
			RatingUpdatedAt: &now,
		}).
		On("CONFLICT (user_id, book_id) DO UPDATE").
		Set("rating = EXCLUDED.rating").
		Set("rating_updated_at = EXCLUDED.rating_updated_at").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	return errors.WithStack(err)
}

// SetPageFlow saves the Page flow userID chose for bookID now; nil clears
// it.
func (svc *Service) SetPageFlow(ctx context.Context, userID, bookID int, flow *string) error {
	_, err := SetPageFlowAt(ctx, svc.db, userID, bookID, flow, time.Now())
	return err
}

// SetPageFlowAt saves the Page flow userID chose for bookID at chosen, in
// db, unless they chose one later, as on the web while a phone that chose
// this was offline. It reports whether it saved it.
func SetPageFlowAt(ctx context.Context, db bun.IDB, userID, bookID int, flow *string, chosen time.Time) (bool, error) {
	now := time.Now()
	res, err := db.NewInsert().
		Model(&models.UserBook{
			UserID:            userID,
			BookID:            bookID,
			CreatedAt:         now,
			UpdatedAt:         now,
			PageFlow:          flow,
			PageFlowUpdatedAt: &chosen,
		}).
		On("CONFLICT (user_id, book_id) DO UPDATE").
		Set("page_flow = EXCLUDED.page_flow").
		Set("page_flow_updated_at = EXCLUDED.page_flow_updated_at").
		Set("updated_at = EXCLUDED.updated_at").
		Where("ub.page_flow_updated_at IS NULL OR ub.page_flow_updated_at <= EXCLUDED.page_flow_updated_at").
		Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	n, err := res.RowsAffected()
	return n > 0, errors.WithStack(err)
}

// MergeBooks moves every user's reading data from sourceBookID to
// targetBookID, for a merge that is about to delete the source. Run it in
// the transaction that deletes the source, before the delete cascades the
// source's rows away.
//
//   - The target keeps its Rating, To Read position, and Page flow, taking
//     the source's where it has none.
//   - The source's Read-throughs move to the target. When both have one
//     underway, they collapse into the target's, which takes the earlier
//     begin day, stays paused only if both were, and remembers a To Read
//     place either left.
//   - A user with a Read-through underway on the target afterwards has it
//     off To Read.
//   - The target keeps whichever Book's latest explicit status choice is
//     later, with its instant and whether it was Reference (ADR 0028). A
//     merge never deletes a Read-through to keep Reference, so a user left
//     with one underway or a place on To Read has Reference cleared, keeping
//     the instant.
func MergeBooks(ctx context.Context, db bun.IDB, sourceBookID, targetBookID int) error {
	if sourceBookID == targetBookID {
		return nil
	}
	statements := []struct {
		query string
		args  []any
	}{
		// Every SET reads the target's values from before the statement, so
		// the source's choice is judged against the target's own.
		{`UPDATE user_books AS t
			SET rating_updated_at = CASE WHEN t.rating IS NULL THEN s.rating_updated_at ELSE t.rating_updated_at END,
				rating = COALESCE(t.rating, s.rating),
				to_read_position = COALESCE(t.to_read_position, s.to_read_position),
				page_flow_updated_at = CASE WHEN t.page_flow IS NULL THEN s.page_flow_updated_at ELSE t.page_flow_updated_at END,
				page_flow = COALESCE(t.page_flow, s.page_flow),
				reference = CASE WHEN ` + sourceChoiceLater + ` THEN s.reference ELSE t.reference END,
				status_chosen_at = CASE WHEN ` + sourceChoiceLater + ` THEN s.status_chosen_at ELSE t.status_chosen_at END
			FROM user_books AS s
			WHERE s.book_id = ? AND t.book_id = ? AND s.user_id = t.user_id`,
			[]any{sourceBookID, targetBookID}},
		{`DELETE FROM user_books
			WHERE book_id = ? AND user_id IN (SELECT user_id FROM user_books WHERE book_id = ?)`,
			[]any{sourceBookID, targetBookID}},
		{`UPDATE user_books SET book_id = ? WHERE book_id = ?`,
			[]any{targetBookID, sourceBookID}},
		// A NULL begin day is unknown, so the earlier of two is the earlier
		// known one.
		{`UPDATE read_throughs AS t
			SET begin_day = CASE
					WHEN t.begin_day IS NULL THEN s.begin_day
					WHEN s.begin_day IS NULL THEN t.begin_day
					ELSE MIN(t.begin_day, s.begin_day)
				END,
				paused = t.paused AND s.paused,
				left_to_read_position = COALESCE(t.left_to_read_position, s.left_to_read_position)
			FROM read_throughs AS s
			WHERE s.book_id = ? AND t.book_id = ? AND s.user_id = t.user_id
				AND s.outcome = ? AND t.outcome = ?`,
			[]any{sourceBookID, targetBookID, models.ReadThroughOutcomeUnderway, models.ReadThroughOutcomeUnderway}},
		// The collapsed Read-through's history joins the one it collapses
		// into, so deleting it below doesn't cascade that history away.
		{collapsedHistoryUpdate("reading_position_updates"),
			[]any{targetBookID, models.ReadThroughOutcomeUnderway, sourceBookID, models.ReadThroughOutcomeUnderway}},
		{collapsedHistoryUpdate("reading_sessions"),
			[]any{targetBookID, models.ReadThroughOutcomeUnderway, sourceBookID, models.ReadThroughOutcomeUnderway}},
		{`DELETE FROM read_throughs
			WHERE book_id = ? AND outcome = ?
				AND user_id IN (SELECT user_id FROM read_throughs WHERE book_id = ? AND outcome = ?)`,
			[]any{sourceBookID, models.ReadThroughOutcomeUnderway, targetBookID, models.ReadThroughOutcomeUnderway}},
		{`UPDATE read_throughs SET book_id = ? WHERE book_id = ?`,
			[]any{targetBookID, sourceBookID}},
		// A Read-through underway takes the Book off To Read, as starting
		// one does.
		{`UPDATE user_books SET to_read_position = NULL
			WHERE book_id = ? AND to_read_position IS NOT NULL
				AND user_id IN (SELECT user_id FROM read_throughs WHERE book_id = ? AND outcome = ?)`,
			[]any{targetBookID, targetBookID, models.ReadThroughOutcomeUnderway}},
		// Reference never holds alongside a Read-through underway or a place on
		// To Read. The merge isn't the user's choice, so the instant of their
		// last one stays.
		{`UPDATE user_books SET reference = FALSE
			WHERE book_id = ? AND reference
				AND (to_read_position IS NOT NULL
					OR user_id IN (SELECT user_id FROM read_throughs WHERE book_id = ? AND outcome = ?))`,
			[]any{targetBookID, targetBookID, models.ReadThroughOutcomeUnderway}},
	}
	for _, s := range statements {
		if _, err := db.ExecContext(ctx, s.query, s.args...); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// sourceChoiceLater is MergeBooks' condition, on user_books rows s and t,
// that the source's latest explicit status choice came after the target's.
// A Book with none has the earlier one.
// julianday resolves only milliseconds, so instants within one compare as
// stored, which orders them when they're written in one zone.
const sourceChoiceLater = `(s.status_chosen_at IS NOT NULL
	AND (t.status_chosen_at IS NULL
		OR julianday(s.status_chosen_at) > julianday(t.status_chosen_at)
		OR (julianday(s.status_chosen_at) = julianday(t.status_chosen_at) AND s.status_chosen_at > t.status_chosen_at)))`

// collapsedHistoryUpdate is MergeBooks' statement moving table's rows from
// the source's Read-through underway to the target's, for users with one
// underway on both. Its arguments are the target Book id, the underway
// outcome, the source Book id, and the underway outcome again.
func collapsedHistoryUpdate(table string) string {
	return fmt.Sprintf(`UPDATE %[1]s
		SET read_through_id = t.id
		FROM read_throughs AS s
		JOIN read_throughs AS t ON t.user_id = s.user_id AND t.book_id = ? AND t.outcome = ?
		WHERE %[1]s.read_through_id = s.id AND s.book_id = ? AND s.outcome = ?`, table)
}

// FileLibraryID returns the library of fileID, or sql.ErrNoRows when there
// is no such File.
func (svc *Service) FileLibraryID(ctx context.Context, fileID int) (int, error) {
	var libraryID int
	err := svc.db.NewSelect().
		Model((*models.File)(nil)).
		Column("f.library_id").
		Where("f.id = ?", fileID).
		Scan(ctx, &libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return libraryID, errors.WithStack(err)
}

// returnToRead puts bookID back on userID's To Read at position, moving the
// Books from there on down one, so it's back among the Books it was queued
// between.
func returnToRead(ctx context.Context, tx bun.Tx, userID, bookID, position int, now time.Time) error {
	_, err := tx.NewUpdate().
		Model((*models.UserBook)(nil)).
		Set("to_read_position = to_read_position + 1").
		Set("updated_at = ?", now).
		Where("user_id = ? AND to_read_position >= ?", userID, position).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	_, err = tx.NewUpdate().
		Model((*models.UserBook)(nil)).
		Set("to_read_position = ?", position).
		Set("updated_at = ?", now).
		Set("to_read_changed_at = ?", now).
		Where("user_id = ? AND book_id = ?", userID, bookID).
		Exec(ctx)
	return errors.WithStack(err)
}
