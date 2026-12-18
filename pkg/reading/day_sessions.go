package reading

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// A Reading Session from Audible's export knows only its day (ADR 0039).
// Its day is the record: every figure that places Sessions on days uses it,
// whatever the user's time zone is now. It still has a start and an end,
// which other code and installed apps need. They're placeholders, stored as
// the times of day they stand for in UTC: the day's Sessions one after
// another from noon, or from earlier when the day's total wouldn't fit
// before midnight. Responses move them into the user's zone, so they always
// fall on the day.

// placeholderStart is the time of day a day's Sessions with no time begin
// at, unless they wouldn't fit before midnight.
const placeholderStart = 12 * time.Hour

// sessionParts is the time of a Session on each day it touched in loc: the
// whole of it on its day when it knows only its day, and otherwise split
// at local midnight.
func sessionParts(start, end time.Time, duration int, day *string, loc *time.Location) []daySeconds {
	if day != nil {
		return []daySeconds{{Day: *day, Seconds: float64(duration)}}
	}
	return splitByDay(start, end, duration, loc)
}

// mayTouchSession reports whether a Session may touch r in some time zone.
func (r dayRange) mayTouchSession(start, end time.Time, day *string) bool {
	if day != nil {
		return r.contains(day)
	}
	return r.mayTouch(start, end)
}

// InZone is t, a placeholder time of a Session that knows only its day, as
// the same time of day in loc, so it falls on the Session's day there.
func InZone(t time.Time, loc *time.Location) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)
}

// sessionTimes are a Session's start and end as a response sends them: its
// own, or for one that knows only its day, its placeholders in loc.
func sessionTimes(start, end time.Time, day *string, loc *time.Location) (time.Time, time.Time) {
	if day == nil {
		return start, end
	}
	return InZone(start, loc), InZone(end, loc)
}

// LayOutDays gives userID's Sessions that know only their day, on each of
// days, their placeholder times: one after another from noon, or from
// earlier when the day's total wouldn't fit before midnight. A book's
// Sessions follow one another by position, the only order the export gives
// (ADR 0039), so one brought back after a delete takes its place again.
func LayOutDays(ctx context.Context, db bun.IDB, userID int, days []string) error {
	days = slices.Clone(days)
	slices.Sort(days)
	days = slices.Compact(days)
	for batch := range slices.Chunk(days, 500) {
		var sessions []*models.ReadingSession
		err := db.NewSelect().Model(&sessions).
			Column("rs.id", "rs.session_day", "rs.duration").
			Where("rs.user_id = ? AND rs.session_day IN (?)", userID, bun.List(batch)).
			OrderExpr("rs.session_day, COALESCE(rs.file_id, 0), COALESCE(rs.read_through_id, 0), rs.start_percentage, rs.id").
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		byDay := map[string][]*models.ReadingSession{}
		for _, s := range sessions {
			byDay[*s.Day] = append(byDay[*s.Day], s)
		}
		for day, list := range byDay {
			midnight, err := time.Parse(time.DateOnly, day)
			if err != nil {
				continue
			}
			total := time.Duration(0)
			for _, s := range list {
				total += time.Duration(s.Duration) * time.Second
			}
			const dayEnd = 24*time.Hour - time.Second
			at := min(placeholderStart, max(0, dayEnd-total))
			for _, s := range list {
				start := min(at, dayEnd)
				end := min(start+time.Duration(s.Duration)*time.Second, dayEnd)
				_, err := db.NewUpdate().Model((*models.ReadingSession)(nil)).
					Set("started_at = ?", midnight.Add(start)).
					Set("ended_at = ?", midnight.Add(end)).
					Where("id = ?", s.ID).
					Exec(ctx)
				if err != nil {
					return errors.WithStack(err)
				}
				at = end
			}
		}
	}
	return nil
}

// StretchKey is the key a Session made of a stretch of Audible's listening
// history keeps, so importing the stretch again skips it: the title's ASIN,
// the day, the positions, and the time it took.
func StretchKey(asin string, s models.HistoryImportStretch) string {
	return fmt.Sprintf("audible:%s:%s:%d:%d:%d", asin, s.Day, s.StartMS, s.EndMS, s.DurationMS)
}

// KnownStretch is a Session userID has of a stretch, and the Read-through
// it's on, if any.
type KnownStretch struct {
	ReadThroughID *int
	// Outcome is the Read-through's.
	Outcome string
	// BookID is the Book the Session is of, by its Read-through or its
	// File, nil for an Unlinked Read-through's.
	BookID *int
	// FileID is the Session's File, nil when it has none.
	FileID *int
}

// On reports whether the Session counts as of bookID, nil for an Unlinked
// Read-through. One on an Unlinked Read-through counts for any Book, as
// importing links that Read-through first. One of another Book is of an
// earlier import that matched the title elsewhere: importing it to bookID
// records it again there.
func (k KnownStretch) On(bookID *int) bool {
	if k.BookID == nil {
		return true
	}
	return bookID != nil && *k.BookID == *bookID
}

// KnownStretches are the Sessions userID has of any of keys, by key.
func (svc *Service) KnownStretches(ctx context.Context, userID int, keys []string) (map[string]KnownStretch, error) {
	return knownStretches(ctx, svc.db, userID, keys)
}

func knownStretches(ctx context.Context, db bun.IDB, userID int, keys []string) (map[string]KnownStretch, error) {
	out := map[string]KnownStretch{}
	for batch := range slices.Chunk(keys, 500) {
		var rows []struct {
			ImportKey     string  `bun:"import_key"`
			ReadThroughID *int    `bun:"read_through_id"`
			Outcome       *string `bun:"outcome"`
			BookID        *int    `bun:"book_id"`
			FileID        *int    `bun:"file_id"`
		}
		err := db.NewSelect().
			TableExpr("reading_sessions AS rs").
			ColumnExpr("rs.import_key, rs.read_through_id, rs.file_id, rt.outcome, COALESCE(rt.book_id, f.book_id) AS book_id").
			Join("LEFT JOIN read_throughs AS rt ON rt.id = rs.read_through_id").
			Join("LEFT JOIN files AS f ON f.id = rs.file_id").
			Where("rs.user_id = ? AND rs.import_key IN (?)", userID, bun.List(batch)).
			Scan(ctx, &rows)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, r := range rows {
			k := KnownStretch{ReadThroughID: r.ReadThroughID, BookID: r.BookID, FileID: r.FileID}
			if r.Outcome != nil {
				k.Outcome = *r.Outcome
			}
			out[r.ImportKey] = k
		}
	}
	return out, nil
}

// EndedOutcomeOverlapping is the outcome of userID's ended Read-through of
// bookID whose days overlap from begin to end, or empty for none. An
// Audible pass that stopped partway takes it rather than asking.
func (svc *Service) EndedOutcomeOverlapping(ctx context.Context, userID, bookID int, begin, end string) (string, error) {
	var rts []*models.ReadThrough
	err := svc.db.NewSelect().Model(&rts).
		Where("rt.user_id = ? AND rt.book_id = ? AND rt.outcome IN (?)", userID, bookID,
			bun.List([]string{models.ReadThroughOutcomeFinished, models.ReadThroughOutcomeAbandoned})).
		OrderExpr("rt.id").
		Scan(ctx)
	if err != nil {
		return "", errors.WithStack(err)
	}
	for _, rt := range rts {
		low, high, dated := span(PassOf(rt))
		// Days are YYYY-MM-DD, so they compare as strings.
		if dated && low <= end && high >= begin {
			return rt.Outcome, nil
		}
	}
	return "", nil
}

// ImportListening is an Audible title's listening, which applying makes a
// Reading Session of each stretch of.
type ImportListening struct {
	ASIN          string
	LengthSeconds int
	// Parts is how many numbered parts the book was sold in, 0 for one not
	// sold in parts, and OffsetSeconds where this part begins in the whole
	// book, from the lengths of the parts before it.
	Parts         int
	OffsetSeconds int
	Stretches     []models.HistoryImportStretch
}

// importFile is the audiobook File a Book's imported Sessions go to.
type importFile struct {
	id      int
	seconds float64
}

// audiobookFile is bookID's audiobook File the Sessions of listening go
// to: the one with the title's ASIN, or else the one closest in length.
// False when the Book has none.
func audiobookFile(ctx context.Context, db bun.IDB, bookID int, listening *ImportListening) (importFile, bool, error) {
	var files []struct {
		ID      int      `bun:"id"`
		Seconds *float64 `bun:"audiobook_duration_seconds"`
		ASIN    bool     `bun:"asin"`
	}
	err := db.NewSelect().
		TableExpr("files AS f").
		ColumnExpr("f.id, f.audiobook_duration_seconds").
		ColumnExpr("EXISTS (SELECT 1 FROM file_identifiers AS fi WHERE fi.file_id = f.id AND fi.type = ? AND UPPER(fi.value) = ?) AS asin",
			models.IdentifierTypeASIN, listening.ASIN).
		Where("f.book_id = ? AND f.file_role = ? AND f.file_type IN (?)", bookID, models.FileRoleMain, bun.List(models.AudiobookFileTypes)).
		OrderExpr("f.id").
		Scan(ctx, &files)
	if err != nil {
		return importFile{}, false, errors.WithStack(err)
	}
	best := -1
	for i, f := range files {
		switch {
		case best < 0:
			best = i
		case f.ASIN != files[best].ASIN:
			if f.ASIN {
				best = i
			}
		case !files[best].ASIN && lengthGap(f.Seconds, listening) < lengthGap(files[best].Seconds, listening):
			best = i
		}
	}
	if best < 0 {
		return importFile{}, false, nil
	}
	out := importFile{id: files[best].ID}
	if files[best].Seconds != nil {
		out.seconds = *files[best].Seconds
	}
	return out, true, nil
}

func lengthGap(seconds *float64, listening *ImportListening) float64 {
	if seconds == nil {
		return math.Inf(1)
	}
	return math.Abs(*seconds - float64(listening.LengthSeconds))
}

// stretchProgress is how far through file, or through the title when
// there's no File, a stretch began and ended. A part of a book sold in
// parts that lands on a File holding the whole book is placed within it by
// the lengths of the parts before it.
func stretchProgress(s models.HistoryImportStretch, listening *ImportListening, file *importFile) (float64, float64) {
	length := float64(listening.LengthSeconds)
	offset := 0.0
	if file != nil && file.seconds > 0 && listening.Parts > 1 && file.seconds > length*1.2 {
		offset = float64(listening.OffsetSeconds)
		length = file.seconds
	}
	if length <= 0 {
		return 0, 0
	}
	at := func(ms int64) float64 {
		return min(1, max(0, (offset+float64(ms)/1000)/length))
	}
	return at(s.StartMS), at(s.EndMS)
}

// addSessions records item's stretches the user doesn't have yet as
// Reading Sessions that know only their day, each on the Read-through of
// its pass (passRT, by its place in Passes). Listening after a finish is on
// no Read-through when it has a File to go to, as dipping into a finished
// Book is, and otherwise on the finished pass before it. It returns the
// days it added Sessions on.
func (run *importRun) addSessions(ctx context.Context, tx bun.Tx, item ImportItem, passRT map[int]int, counts *ImportCounts) ([]string, error) {
	listening := item.Listening
	if listening == nil || len(listening.Stretches) == 0 {
		return nil, nil
	}
	keys := make([]string, len(listening.Stretches))
	for i, s := range listening.Stretches {
		keys[i] = StretchKey(listening.ASIN, s)
	}
	known, err := knownStretches(ctx, tx, run.userID, keys)
	if err != nil {
		return nil, err
	}
	// Sessions an earlier import recorded on another Book come over to
	// this one, recorded again against its File.
	var elsewhere []string
	for key, k := range known {
		if !k.On(item.BookID) {
			elsewhere = append(elsewhere, key)
			delete(known, key)
		}
	}
	for batch := range slices.Chunk(elsewhere, 500) {
		_, err := tx.NewDelete().Model((*models.ReadingSession)(nil)).
			Where("user_id = ? AND import_key IN (?)", run.userID, bun.List(batch)).
			Exec(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
	}
	var file *importFile
	if item.BookID != nil {
		f, ok, err := audiobookFile(ctx, tx, *item.BookID, listening)
		if err != nil {
			return nil, err
		}
		if ok {
			file = &f
		}
	}
	var sessions []*models.ReadingSession
	var days []string
	// Stretches an earlier import held on no Read-through, on another of
	// this title's, or on an Unlinked Read-through the title no longer goes
	// to, that are now in a pass move to its Read-through, as listening
	// after a finish that has since become a reread does.
	ours := map[int]bool{}
	for _, id := range passRT {
		ours[id] = true
	}
	moves := map[int][]string{}
	for i, s := range listening.Stretches {
		k, ok := known[keys[i]]
		if !ok {
			continue
		}
		if id, inPass := passRT[s.Pass]; s.Pass >= 0 && inPass && (k.ReadThroughID == nil || *k.ReadThroughID != id && (ours[*k.ReadThroughID] || k.BookID == nil)) {
			moves[id] = append(moves[id], keys[i])
		}
	}
	for id, moved := range moves {
		for batch := range slices.Chunk(moved, 500) {
			_, err := tx.NewUpdate().Model((*models.ReadingSession)(nil)).
				Set("read_through_id = ?", id).
				Where("user_id = ? AND import_key IN (?)", run.userID, bun.List(batch)).
				Exec(ctx)
			if err != nil {
				return nil, errors.WithStack(err)
			}
		}
	}
	// Sessions an earlier import kept with no File, as it does on an
	// Unlinked Read-through, go to the audiobook File the Book has now.
	if file != nil {
		for i, s := range listening.Stretches {
			if k, ok := known[keys[i]]; !ok || k.FileID != nil {
				continue
			}
			start, end := stretchProgress(s, listening, file)
			_, err := tx.NewUpdate().Model((*models.ReadingSession)(nil)).
				Set("file_id = ?", file.id).
				Set("start_percentage = ?", start).
				Set("end_percentage = ?", end).
				Where("user_id = ? AND import_key = ?", run.userID, keys[i]).
				Exec(ctx)
			if err != nil {
				return nil, errors.WithStack(err)
			}
		}
	}
	for i, s := range listening.Stretches {
		if _, ok := known[keys[i]]; ok {
			continue
		}
		// Two rows the same in all but columns Shisho doesn't read are one
		// stretch.
		known[keys[i]] = KnownStretch{}
		var rtID *int
		switch {
		case s.Pass >= 0:
			if id, ok := passRT[s.Pass]; ok {
				rtID = &id
			}
		case file == nil && s.Holder >= 0:
			if id, ok := passRT[s.Holder]; ok {
				rtID = &id
			}
		}
		if rtID == nil && file == nil {
			// Nothing can hold it: its pass came to nothing here.
			continue
		}
		start, end := stretchProgress(s, listening, file)
		day := s.Day
		key := keys[i]
		midnight, err := time.Parse(time.DateOnly, day)
		if err != nil {
			continue
		}
		session := &models.ReadingSession{
			CreatedAt:       run.now,
			UserID:          run.userID,
			ReadThroughID:   rtID,
			Source:          models.ReadingSourceAudible,
			StartedAt:       midnight,
			EndedAt:         midnight,
			StartPercentage: start,
			EndPercentage:   end,
			Measured:        true,
			Kind:            models.ReadingKindListening,
			Duration:        int(math.Round(float64(s.DurationMS) / 1000)),
			Day:             &day,
			ImportKey:       &key,
		}
		if file != nil {
			session.FileID = &file.id
		}
		sessions = append(sessions, session)
		days = append(days, day)
	}
	for batch := range slices.Chunk(sessions, 200) {
		if _, err := tx.NewInsert().Model(&batch).Exec(ctx); err != nil {
			return nil, errors.WithStack(err)
		}
	}
	counts.Sessions += len(sessions)
	return days, nil
}
