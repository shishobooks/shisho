package uploads

import (
	"cmp"
	"context"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// The audiobooks an Upload proposes: audio files of one File Type and
// narrators that share an album tag or a folder make one audiobook File,
// whose Tracks they are (ADR 0035). Shisho asks the user to check the order
// when neither tags nor names number every Track, and asks whether Tracks
// join an audiobook File of the same File Type and narrators that the Book
// already has.

// Keys of the Tracks in an order the user gives to an audiobook joining a
// library's File: the File's own Tracks, and the Upload's files.
const (
	trackKeyPrefix = "track:"
	fileKeyPrefix  = "file:"
)

func trackKey(id int) string { return trackKeyPrefix + strconv.Itoa(id) }
func fileKey(id int) string  { return fileKeyPrefix + strconv.Itoa(id) }

// slotKey is the key of a slot, false for one that names neither or both.
func slotKey(slot UploadTrackSlot) (string, bool) {
	switch {
	case slot.TrackID != nil && slot.FileID == nil:
		return trackKey(*slot.TrackID), true
	case slot.FileID != nil && slot.TrackID == nil:
		return fileKey(*slot.FileID), true
	}
	return "", false
}

// keySlot is the slot a key names, false for one that isn't a key.
func keySlot(key string) (UploadTrackSlot, bool) {
	for prefix, slot := range map[string]func(int) UploadTrackSlot{
		trackKeyPrefix: func(id int) UploadTrackSlot { return UploadTrackSlot{TrackID: &id} },
		fileKeyPrefix:  func(id int) UploadTrackSlot { return UploadTrackSlot{FileID: &id} },
	} {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			id, err := strconv.Atoi(rest)
			if err != nil || id < 1 {
				return UploadTrackSlot{}, false
			}
			return slot(id), true
		}
	}
	return UploadTrackSlot{}, false
}

// isAudio reports whether f is added as an audiobook's Track: an audio file
// that's one of its Book's main files.
func isAudio(f *models.UploadFile) bool {
	return !f.Supplement && models.IsAudiobookFileType(mainType(f))
}

func (r *review) audiobook(id int) *models.UploadAudiobook {
	for _, a := range r.audiobooks {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// audiobookFiles are an audiobook's files in its Book, left-out copies
// included, in the order the Upload lists them.
func (r *review) audiobookFiles(id int) []*models.UploadFile {
	var out []*models.UploadFile
	for _, f := range r.files {
		if f.UploadAudiobookID != nil && *f.UploadAudiobookID == id && f.UploadBookID != nil && inBook(f) && isAudio(f) {
			out = append(out, f)
		}
	}
	return out
}

// tracks are the Tracks an audiobook adds, in the order they play: as the
// user put them, else as a Scan would.
func (r *review) tracks(a *models.UploadAudiobook) []*models.UploadFile {
	var files []*models.UploadFile
	for _, f := range r.audiobookFiles(a.ID) {
		if !leftOut(f) {
			files = append(files, f)
		}
	}
	return orderedTracks(a, files)
}

func orderedTracks(a *models.UploadAudiobook, files []*models.UploadFile) []*models.UploadFile {
	if a.Pinned {
		sorted := slices.Clone(files)
		slices.SortStableFunc(sorted, func(x, y *models.UploadFile) int {
			return cmp.Or(cmp.Compare(positionOf(x), positionOf(y)), cmp.Compare(x.Position, y.Position))
		})
		return sorted
	}
	infos := make([]trackInfo, len(files))
	for i, f := range files {
		infos[i] = trackOf(f)
	}
	order, _ := orderTracks(infos)
	out := make([]*models.UploadFile, len(order))
	for i, j := range order {
		out[i] = files[j]
	}
	return out
}

// positionOf is a Track's place in an audiobook the user ordered, last for
// one they didn't place.
func positionOf(f *models.UploadFile) int {
	if f.TrackPosition == nil {
		return math.MaxInt
	}
	return *f.TrackPosition
}

// numbered reports whether tags or names number every Track of an
// audiobook, so its order isn't a guess.
func (r *review) numbered(a *models.UploadAudiobook) bool {
	tracks := r.tracks(a)
	infos := make([]trackInfo, len(tracks))
	for i, f := range tracks {
		infos[i] = trackOf(f)
	}
	_, numbered := orderTracks(infos)
	return numbered
}

// audiobookBook is the Book an audiobook's Tracks are in.
func (r *review) audiobookBook(a *models.UploadAudiobook) *models.UploadBook {
	for _, f := range r.audiobookFiles(a.ID) {
		return r.book(*f.UploadBookID)
	}
	return nil
}

// audiobooksOf are the audiobooks of a Book, in the order the Upload lists
// their files.
func (r *review) audiobooksOf(bookID int) []*models.UploadAudiobook {
	var out []*models.UploadAudiobook
	seen := map[int]bool{}
	for _, f := range r.files {
		if f.UploadAudiobookID == nil || f.UploadBookID == nil || *f.UploadBookID != bookID || !inBook(f) || !isAudio(f) || seen[*f.UploadAudiobookID] {
			continue
		}
		seen[*f.UploadAudiobookID] = true
		if a := r.audiobook(*f.UploadAudiobookID); a != nil {
			out = append(out, a)
		}
	}
	return out
}

// libraryNarrators are the narrators that decide which File a library
// audiobook File's Tracks belong to, as a Scan reads them.
func libraryNarrators(f *models.File) []string {
	for _, t := range f.Tracks {
		if t.Narrators != nil {
			return *t.Narrators
		}
	}
	var names []string
	for _, n := range f.Narrators {
		if n.Person != nil {
			names = append(names, n.Person.Name)
		}
	}
	return names
}

// joinFile is the audiobook File of the same File Type and narrators, in
// the library Book an audiobook's Book is or goes to, that its Tracks could
// join, nil when there's none. A Book being added still has one. None is
// asked about until every file that could join the audiobook is in, and an
// audiobook that's a copy as a whole never joins one: added anyway, it's
// another recording.
func (r *review) joinFile(a *models.UploadAudiobook) *models.File {
	b := r.audiobookBook(a)
	if b == nil || b.Status == models.UploadBookStatusAdded || b.Status == models.UploadBookStatusRemoved {
		return nil
	}
	if b.Status == models.UploadBookStatusReview && r.audiobookArriving(a) {
		return nil
	}
	if r.audiobookCopyOf(r.audiobookFiles(a.ID)) != 0 {
		return nil
	}
	tracks := r.tracks(a)
	if len(tracks) == 0 {
		return nil
	}
	// A converted file is added as a File of its own, beside its original
	// when its converter keeps those, which Tracks have no place for.
	for _, f := range tracks {
		if f.ConvertedStorageID != nil {
			return nil
		}
	}
	subject := r.target(b)
	if subject == nil && b.MatchBookID != nil && !r.unreachable[*b.MatchBookID] &&
		(b.Answer == nil || *b.Answer == models.UploadBookAnswerNew) {
		subject = b.MatchBookID
	}
	if subject == nil {
		return nil
	}
	key := trackOf(tracks[0]).recordingKey()
	for _, f := range r.libraryAudio[*subject] {
		if f.FileType+"\x00"+narratorKey(libraryNarrators(f)) == key {
			return f
		}
	}
	return nil
}

// joinsAudio reports whether a Book has an audiobook Shisho asks about
// joining a library's File, which asks whether it's that Book too.
func (r *review) joinsAudio(b *models.UploadBook) bool {
	for _, a := range r.audiobooksOf(b.ID) {
		if r.joinFile(a) != nil {
			return true
		}
	}
	return false
}

// askingJoin reports whether Shisho is waiting for the user to say whether
// an audiobook's Tracks join its Book's audiobook File, go beside it, or
// make a new Book.
func (r *review) askingJoin(a *models.UploadAudiobook) bool {
	lf := r.joinFile(a)
	b := r.audiobookBook(a)
	if lf == nil || b.Status != models.UploadBookStatusReview {
		return false
	}
	switch {
	case b.Answer == nil:
		return true
	case *b.Answer == models.UploadBookAnswerNew:
		return false
	case r.target(b) == nil:
		return true
	case a.Answer == nil || a.JoinFileID == nil || *a.JoinFileID != lf.ID:
		return true
	}
	return *a.Answer == models.UploadAudiobookAnswerTracks && !r.validJoinOrder(a, lf, a.TrackOrder)
}

// joinsAsTracks reports whether an audiobook's Tracks are to join its
// Book's audiobook File.
func (r *review) joinsAsTracks(a *models.UploadAudiobook) bool {
	lf := r.joinFile(a)
	b := r.audiobookBook(a)
	return lf != nil && b.Answer != nil && *b.Answer == models.UploadBookAnswerExisting && r.target(b) != nil &&
		a.Answer != nil && *a.Answer == models.UploadAudiobookAnswerTracks && a.JoinFileID != nil && *a.JoinFileID == lf.ID
}

// joinChanged reports whether what the user answered about joining an
// audiobook to its Book's audiobook File no longer fits the library: the
// File is gone, another one matches, or its Tracks were reordered under
// the order the user gave. Adding it then would do what they didn't choose.
func (r *review) joinChanged(a *models.UploadAudiobook) bool {
	b := r.audiobookBook(a)
	if a.Answer == nil || b.Answer == nil || *b.Answer != models.UploadBookAnswerExisting || r.target(b) == nil {
		return false
	}
	lf := r.joinFile(a)
	if lf == nil {
		// One that's become a copy as a whole is another recording once
		// added anyway, whatever was answered before.
		return *a.Answer == models.UploadAudiobookAnswerTracks && r.audiobookCopyOf(r.audiobookFiles(a.ID)) == 0
	}
	if a.JoinFileID == nil || *a.JoinFileID != lf.ID {
		return true
	}
	return *a.Answer == models.UploadAudiobookAnswerTracks && len(a.TrackOrder) > 0 && !r.validJoinOrder(a, lf, a.TrackOrder)
}

// validJoinOrder reports whether order names each of lf's Tracks and the
// audiobook's once, with lf's in the order they play now: an Upload adds
// Tracks among a File's, and reordering the File's own needs Books Write.
// An order saved before the File was reordered is no longer valid.
func (r *review) validJoinOrder(a *models.UploadAudiobook, lf *models.File, order []string) bool {
	want := map[string]bool{}
	for _, f := range r.tracks(a) {
		want[fileKey(f.ID)] = true
	}
	if len(order) != len(want)+len(lf.Tracks) {
		return false
	}
	next := 0
	for _, key := range order {
		if strings.HasPrefix(key, trackKeyPrefix) {
			if next >= len(lf.Tracks) || key != trackKey(lf.Tracks[next].ID) {
				return false
			}
			next++
			continue
		}
		if !want[key] {
			return false
		}
		delete(want, key)
	}
	return next == len(lf.Tracks)
}

// joinOrder is where an audiobook's Tracks go among lf's: the user's
// order, else by disc and track number when every Track has them, as a
// Scan orders and when that keeps lf's in their order, else after lf's.
func (r *review) joinOrder(a *models.UploadAudiobook, lf *models.File) []string {
	if a.Answer != nil && *a.Answer == models.UploadAudiobookAnswerTracks && r.validJoinOrder(a, lf, a.TrackOrder) {
		return a.TrackOrder
	}
	existing := lf.Tracks
	tracks := r.tracks(a)
	keys := make([]string, 0, len(existing)+len(tracks))
	infos := make([]trackInfo, 0, len(existing)+len(tracks))
	for _, t := range existing {
		keys = append(keys, trackKey(t.ID))
		infos = append(infos, trackInfo{name: filepath.Base(t.Filepath), disc: t.DiscNumber, track: t.TrackNumber})
	}
	for _, f := range tracks {
		keys = append(keys, fileKey(f.ID))
		infos = append(infos, trackOf(f))
	}
	discs := make([]*int, len(infos))
	numbers := make([]*int, len(infos))
	paths := make([]string, len(infos))
	for i, t := range infos {
		discs[i], numbers[i], paths[i] = t.disc, t.track, relativeTrackPath(t)
	}
	order, byTags := books.TrackPlayOrder(discs, numbers, paths)
	if !byTags {
		return keys
	}
	out := make([]string, len(order))
	for i, j := range order {
		out[i] = keys[j]
	}
	if !r.validJoinOrder(a, lf, out) {
		return keys
	}
	return out
}

// asksOrder reports whether Shisho asks the user to check the order of an
// audiobook's Tracks: neither tags nor names number every one, and they
// don't join a library's File, whose order the user sets instead. A copy's
// order waits until the user says to add it.
func (r *review) asksOrder(a *models.UploadAudiobook) bool {
	return len(r.tracks(a)) > 1 && !r.numbered(a) && !r.joinsAsTracks(a) && !r.askingAudiobookCopy(a.ID)
}

// askingAudiobookCopy reports whether Shisho is asking whether to add an
// audiobook that's a copy, which is asked of one of its Tracks.
func (r *review) askingAudiobookCopy(id int) bool {
	a := r.audiobook(id)
	if a == nil {
		return false
	}
	asker := r.audiobookAsker(a)
	return asker != nil && r.copyOpen(asker)
}

// askingOrder is asked once no file that could join the audiobook is still
// arriving, since one could take a place among its Tracks.
func (r *review) askingOrder(a *models.UploadAudiobook) bool {
	b := r.audiobookBook(a)
	return b != nil && b.Status == models.UploadBookStatusReview && r.asksOrder(a) && !a.OrderConfirmed && !r.audiobookArriving(a)
}

// audiobookArriving reports whether files that could join an audiobook are
// still arriving: any in the folder at the top of one of its files. The
// user can't split, combine, or order it until they're in, since one pinned
// never takes another file.
func (r *review) audiobookArriving(a *models.UploadAudiobook) bool {
	tops := r.arrivingTops()
	if len(tops) == 0 {
		return false
	}
	for _, f := range r.audiobookFiles(a.ID) {
		if top, _, _ := strings.Cut(f.Folder, "/"); tops[top] {
			return true
		}
	}
	return false
}

// audiobookCopyOf is the library File every one of files is an exact copy
// of a Track of, 0 when one isn't: an audiobook is a copy only when every
// Track is.
func (r *review) audiobookCopyOf(files []*models.UploadFile) int {
	return copyOfAll(files, r.lostCopies)
}

// copyOfAll is the library File every one of files is an exact copy of a
// Track of, 0 when one isn't or none are given. A copy in a library the user
// lost isn't one, and a file chosen twice in the Upload, left out without
// asking, says nothing.
func copyOfAll(files []*models.UploadFile, lost map[int]bool) int {
	of := 0
	for _, f := range files {
		if f.CopyOfUploadFileID != nil {
			continue
		}
		if f.CopyOfFileID == nil || lost[*f.CopyOfFileID] || (of != 0 && *f.CopyOfFileID != of) {
			return 0
		}
		of = *f.CopyOfFileID
	}
	return of
}

// settleCopy points every file of an audiobook at one library File the user
// can reach that holds a copy of each of them, when they name different
// ones: a Track can be a copy of Tracks of several Files, and was found to
// copy the first of them.
func (s *Service) settleCopy(ctx context.Context, db bun.IDB, user *models.User, files []*models.UploadFile, lost map[int]bool) error {
	if user == nil || len(files) == 0 || copyOfAll(files, lost) != 0 {
		return nil
	}
	var common []int
	started := false
	for _, f := range files {
		if f.CopyOfUploadFileID != nil {
			continue
		}
		if f.CopyOfFileID == nil {
			return nil
		}
		if !started {
			common, started = slices.Clone(f.CopyOfFileIDs), true
			continue
		}
		common = slices.DeleteFunc(common, func(id int) bool { return !slices.Contains(f.CopyOfFileIDs, id) })
	}
	if len(common) == 0 {
		return nil
	}
	var rows []struct {
		ID        int `bun:"id"`
		LibraryID int `bun:"library_id"`
	}
	if err := db.NewSelect().Model((*models.File)(nil)).Column("id", "library_id").
		Where("id IN (?)", bun.List(common)).Order("id").Scan(ctx, &rows); err != nil {
		return errors.WithStack(err)
	}
	of := 0
	for _, row := range rows {
		if user.HasLibraryAccess(row.LibraryID) {
			of = row.ID
			break
		}
	}
	if of == 0 {
		return nil
	}
	for _, f := range files {
		if f.CopyOfUploadFileID != nil || *f.CopyOfFileID == of {
			continue
		}
		f.CopyOfFileID, f.UpdatedAt = &of, s.now()
		if _, err := db.NewUpdate().Model(f).Column("copy_of_file_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// copyAsker is the file that asks whether an exact copy is added: the file
// itself, or for an audiobook's Track, the audiobook's first file when the
// whole audiobook is a copy. Nil when nothing asks.
func (r *review) copyAsker(f *models.UploadFile) *models.UploadFile {
	if f.UploadAudiobookID == nil || !isAudio(f) {
		return f
	}
	a := r.audiobook(*f.UploadAudiobookID)
	if a == nil {
		return nil
	}
	if asker := r.audiobookAsker(a); asker != nil && asker.ID == f.ID {
		return f
	}
	return nil
}

// audiobookAsker is the Track that asks whether an audiobook that's a copy
// as a whole is added: its first that isn't chosen twice in the Upload,
// which is left out without asking, once every file that could join it is
// in. Nil when it isn't a copy.
func (r *review) audiobookAsker(a *models.UploadAudiobook) *models.UploadFile {
	// Asked of each Track, so what most audiobooks, which aren't copies,
	// answer comes first, before the Upload's files or the Tracks' order
	// are read.
	files := slices.DeleteFunc(r.audiobookFiles(a.ID), func(f *models.UploadFile) bool { return f.CopyOfUploadFileID != nil })
	if len(files) == 0 || r.audiobookCopyOf(files) == 0 || r.audiobookArriving(a) {
		return nil
	}
	return orderedTracks(a, files)[0]
}

// audiobookTitle is the title an audiobook gives its Book, as a Scan titles
// it (combineAudioMetadata, deriveInitialTitle), from the files it adds in
// the order they play: one file that isn't an MP3 by its own title, else
// its first Track's album (models.BookAlbum), else an M4B's first title,
// else the name of the folder its Tracks share, else its first file's
// title. While more of its folder may arrive (arriving), one file is
// titled as the first of several, so it doesn't name, and join, a Book
// that the rest won't.
func audiobookTitle(files []*models.UploadFile, arriving bool) string {
	// A file chosen twice is added once.
	if added := slices.DeleteFunc(slices.Clone(files), leftOut); len(added) > 0 {
		files = added
	}
	files = orderedTracks(&models.UploadAudiobook{Pinned: slices.ContainsFunc(files, func(f *models.UploadFile) bool { return f.TrackPosition != nil })}, files)
	first := files[0]
	mp3 := first.FileType != nil && *first.FileType == models.FileTypeMP3
	if len(files) == 1 && !arriving && !mp3 {
		return fileTitle(first)
	}
	albums := make([]string, len(files))
	for i, f := range files {
		if f.Album != nil {
			albums[i] = *f.Album
		}
	}
	if album := models.BookAlbum(albums); album != "" {
		return album
	}
	if !mp3 && first.Title != nil && strings.TrimSpace(*first.Title) != "" {
		return strings.TrimSpace(*first.Title)
	}
	if len(files) > 1 {
		folder := audioFolder(first.Folder)
		same := folder != ""
		for _, f := range files {
			same = same && audioFolder(f.Folder) == folder
		}
		if same {
			return path.Base(folder)
		}
	}
	return fileTitle(first)
}

// assignAudiobooks gives each ready audio file an audiobook. Audiobooks the
// user split, combined, ordered, moved, or answered a question about keep
// their files, and only those answered take new ones. The rest are proposed
// again from all their files, as grouping puts them in each Book, so what
// arrives later can join two of them.
func (s *Service) assignAudiobooks(ctx context.Context, db bun.IDB, upload *models.Upload) error {
	if err := s.proposeAudiobooks(ctx, db, upload); err != nil {
		return err
	}
	return s.settleCopies(ctx, db, upload)
}

// settleCopies points the Tracks of each audiobook that's a copy as a whole
// at the File it's a copy of (settleCopy), and forgets what the user
// answered about an audiobook's copies once it's no longer a copy as a
// whole, as when a file that isn't one arrived and joined it: a partial
// copy's Tracks are added, and nothing asks about them.
func (s *Service) settleCopies(ctx context.Context, db bun.IDB, upload *models.Upload) error {
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	for _, a := range r.audiobooks {
		files := r.audiobookFiles(a.ID)
		if err := s.settleCopy(ctx, db, r.user, files, r.lostCopies); err != nil {
			return err
		}
		if len(files) == 0 || r.audiobookCopyOf(files) != 0 {
			continue
		}
		for _, f := range files {
			if f.CopyOfUploadFileID != nil || f.CopyOfFileID == nil || f.CopyAnswer == nil {
				continue
			}
			f.CopyAnswer, f.UpdatedAt = nil, s.now()
			if _, err := db.NewUpdate().Model(f).Column("copy_answer", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
	}
	return nil
}

// proposeAudiobooks is assignAudiobooks without what it then does to the
// answers about copies.
func (s *Service) proposeAudiobooks(ctx context.Context, db bun.IDB, upload *models.Upload) error {
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	var pool []*models.UploadFile
	// redo are the files whose audiobook is proposed again, and old the
	// audiobooks they had.
	redo := map[int]bool{}
	old := map[int]bool{}
	for _, f := range r.files {
		if f.Status != models.UploadFileStatusReady || !isAudio(f) || !r.canBeMain(f) {
			continue
		}
		if f.UploadBookID != nil {
			if b := r.book(*f.UploadBookID); b == nil || b.Status != models.UploadBookStatusReview {
				continue
			}
		}
		var a *models.UploadAudiobook
		if f.UploadAudiobookID != nil {
			a = r.audiobook(*f.UploadAudiobookID)
		}
		switch {
		case a == nil:
			redo[f.ID] = true
		case a.Pinned:
			continue
		case a.Answer == nil:
			redo[f.ID] = true
			old[a.ID] = true
		}
		pool = append(pool, f)
	}
	if len(redo) == 0 {
		return nil
	}
	infos := make([]trackInfo, len(pool))
	for i, f := range pool {
		infos[i] = trackOf(f)
	}
	groups := groupTracks(infos)
	// Each audiobook a group has, with the Book it's in.
	type held struct {
		id     int
		bookID *int
	}
	byGroup := map[int][]*held{}
	for i, f := range pool {
		if redo[f.ID] {
			continue
		}
		id := *f.UploadAudiobookID
		if !slices.ContainsFunc(byGroup[groups[i]], func(h *held) bool { return h.id == id }) {
			byGroup[groups[i]] = append(byGroup[groups[i]], &held{id: id, bookID: f.UploadBookID})
		}
	}
	// Files in a Book first, so one without a Book joins the audiobook of
	// its group a Book already has.
	order := make([]int, 0, len(pool))
	for i, f := range pool {
		if redo[f.ID] && f.UploadBookID != nil {
			order = append(order, i)
		}
	}
	for i, f := range pool {
		if redo[f.ID] && f.UploadBookID == nil {
			order = append(order, i)
		}
	}
	// A Book Shisho made only of audio proposed again gives its files up to
	// another Book their audiobook is in, as when a file arriving later
	// shows they're one audiobook. Every file it lists must be one of them.
	refs, redoRefs := map[int]int{}, map[int]int{}
	for _, f := range r.files {
		if f.UploadBookID != nil {
			refs[*f.UploadBookID]++
			if redo[f.ID] {
				redoRefs[*f.UploadBookID]++
			}
		}
	}
	absorbable := func(id int) *models.UploadBook {
		b := r.book(id)
		if b == nil || b.Status != models.UploadBookStatusReview || b.Answer != nil || b.TargetBookID != nil || refs[id] != redoRefs[id] {
			return nil
		}
		return b
	}
	var emptied []int
	used := map[int]bool{}
	for _, i := range order {
		f := pool[i]
		var into *held
		for _, h := range byGroup[groups[i]] {
			if f.UploadBookID == nil || h.bookID == nil || *h.bookID == *f.UploadBookID {
				into = h
				break
			}
		}
		movedBook := false
		if from := (*models.UploadBook)(nil); into == nil && f.UploadBookID != nil {
			from = absorbable(*f.UploadBookID)
			for _, h := range byGroup[groups[i]] {
				if from == nil || h.bookID == nil {
					break
				}
				to := r.book(*h.bookID)
				if to != nil && to.Status == models.UploadBookStatusReview &&
					equalPtr(to.LibraryID, from.LibraryID) && equalPtr(to.LibraryPathID, from.LibraryPathID) {
					into, movedBook = h, true
					emptied = append(emptied, from.ID)
					bookID := *h.bookID
					f.UploadBookID = &bookID
					break
				}
			}
		}
		if into == nil {
			// The audiobook it had, when no other file took it, keeps its id.
			if f.UploadAudiobookID != nil && old[*f.UploadAudiobookID] && !used[*f.UploadAudiobookID] {
				into = &held{id: *f.UploadAudiobookID, bookID: f.UploadBookID}
			} else {
				now := s.now()
				a := &models.UploadAudiobook{CreatedAt: now, UpdatedAt: now, UploadID: upload.ID, TrackOrder: models.StringList{}}
				if _, err := db.NewInsert().Model(a).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
				into = &held{id: a.ID, bookID: f.UploadBookID}
			}
			used[into.id] = true
			byGroup[groups[i]] = append(byGroup[groups[i]], into)
		}
		if f.UploadBookID == nil {
			f.UploadBookID = into.bookID
		} else if into.bookID == nil {
			into.bookID = f.UploadBookID
		}
		if f.UploadAudiobookID != nil && *f.UploadAudiobookID == into.id && !movedBook {
			continue
		}
		f.UploadAudiobookID = &into.id
		f.UpdatedAt = s.now()
		if _, err := db.NewUpdate().Model(f).Column("upload_audiobook_id", "upload_book_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	if len(emptied) > 0 {
		if _, err := db.NewDelete().Model((*models.UploadBook)(nil)).
			Where("id IN (?)", bun.List(emptied)).
			Where("NOT EXISTS (SELECT 1 FROM upload_files WHERE upload_book_id = ub.id)").
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	var gone []int
	for id := range old {
		if !used[id] {
			gone = append(gone, id)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	// Only when no file is in one anymore, as a file left out or taken off.
	_, err = db.NewDelete().Model((*models.UploadAudiobook)(nil)).
		Where("id IN (?)", bun.List(gone)).
		Where("NOT EXISTS (SELECT 1 FROM upload_files WHERE upload_audiobook_id = ua.id)").
		Exec(ctx)
	return errors.WithStack(err)
}

// libraryAudioFiles are the main audiobook Files of the library Books
// bookIDs, with their Tracks and narrators, by Book.
func libraryAudioFiles(ctx context.Context, db bun.IDB, bookIDs []int) (map[int][]*models.File, error) {
	out := map[int][]*models.File{}
	if len(bookIDs) == 0 {
		return out, nil
	}
	var files []*models.File
	err := db.NewSelect().Model(&files).
		Relation("Tracks").
		Relation("Narrators", func(q *bun.SelectQuery) *bun.SelectQuery { return q.Order("n.sort_order") }).
		Relation("Narrators.Person").
		Where("f.book_id IN (?)", bun.List(bookIDs)).
		Where("f.file_role = ?", models.FileRoleMain).
		Order("f.id").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for _, f := range files {
		if !models.IsAudiobookFileType(f.FileType) {
			continue
		}
		models.SortTracks(f.Tracks)
		out[f.BookID] = append(out[f.BookID], f)
	}
	return out, nil
}

// audiobookResponse is an audiobook as the page shows it, false when it has
// no files in a Book.
func (r *review) audiobookResponse(a *models.UploadAudiobook) (UploadAudiobookResponse, bool) {
	files := r.audiobookFiles(a.ID)
	if len(files) == 0 {
		return UploadAudiobookResponse{}, false
	}
	item := UploadAudiobookResponse{
		UploadAudiobook: *a,
		UploadBookID:    *files[0].UploadBookID,
		FileIDs:         []int{},
		FileType:        mainType(files[0]),
		AsksOrder:       r.asksOrder(a),
		AskingOrder:     r.askingOrder(a),
		AskingJoin:      r.askingJoin(a),
		Joins:           r.joinsAsTracks(a) && !r.askingJoin(a),
		Arriving:        r.audiobookArriving(a),
		JoinOrder:       []UploadTrackSlot{},
		JoinPaths:       []string{},
	}
	tracks := r.tracks(a)
	if len(tracks) == 0 {
		// Left out as a copy: its files are listed in their Upload order.
		tracks = files
	}
	for _, f := range tracks {
		item.FileIDs = append(item.FileIDs, f.ID)
	}
	if lf := r.joinFile(a); lf != nil {
		join := &UploadJoinFile{ID: lf.ID, BookID: lf.BookID, FileType: lf.FileType, Narrators: libraryNarrators(lf), Tracks: []UploadJoinTrack{}}
		if join.Narrators == nil {
			join.Narrators = []string{}
		}
		paths := models.TrackPathsInBook(lf.Tracks)
		for i, t := range lf.Tracks {
			join.Tracks = append(join.Tracks, UploadJoinTrack{ID: t.ID, RelativePath: paths[i], Title: t.Title, DurationSeconds: t.DurationSeconds})
		}
		item.Join = join
		order := r.joinOrder(a, lf)
		for _, key := range order {
			if slot, ok := keySlot(key); ok {
				item.JoinOrder = append(item.JoinOrder, slot)
			}
		}
		if len(lf.Tracks) > 0 {
			item.JoinPaths = joinPaths(lf, tracks, order)
		}
	}
	item.Joined = r.joined(a, tracks)
	return item, true
}

// joinPaths are where tracks joining the library File lf go in its Book's
// folder, in the order of tracks, named as placing them in the join order
// names them: a name one placed before took, or one of lf's own Tracks has
// there, gets a number. A preview, since what's on disk by then can still
// take a name.
func joinPaths(lf *models.File, tracks []*models.UploadFile, order []string) []string {
	dir := fileutils.AudioBookDir(lf.Tracks[0].Filepath, nil)
	own := map[string]bool{}
	for _, t := range lf.Tracks {
		own[strings.ToLower(t.Filepath)] = true
	}
	byID := map[int]*models.UploadFile{}
	for _, f := range tracks {
		byID[f.ID] = f
	}
	taken := map[string]bool{}
	paths := map[int]string{}
	name := func(f *models.UploadFile) {
		if _, done := paths[f.ID]; done {
			return
		}
		folder := joinFolder(f, lf.Tracks, dir)
		n := uniqueName(placedName(f), taken)
		for range 1000 {
			if !own[strings.ToLower(filepath.Join(dir, folder, n))] {
				break
			}
			n = uniqueName(placedName(f), taken)
		}
		paths[f.ID] = path.Join(folder, n)
	}
	for _, key := range order {
		if slot, ok := keySlot(key); ok && slot.FileID != nil && byID[*slot.FileID] != nil {
			name(byID[*slot.FileID])
		}
	}
	out := make([]string, 0, len(tracks))
	for _, f := range tracks {
		name(f)
		out = append(out, paths[f.ID])
	}
	return out
}

// joined is where an added audiobook's tracks are in the library's File
// they joined, nil when they didn't join one or it no longer has them all.
func (r *review) joined(a *models.UploadAudiobook, tracks []*models.UploadFile) *UploadJoined {
	b := r.audiobookBook(a)
	// Nothing of a Book in a library the user can no longer reach.
	if b == nil || b.Status != models.UploadBookStatusAdded || r.target(b) == nil ||
		a.Answer == nil || *a.Answer != models.UploadAudiobookAnswerTracks || a.JoinFileID == nil {
		return nil
	}
	for _, lf := range r.libraryAudio[*r.target(b)] {
		if lf.ID != *a.JoinFileID {
			continue
		}
		out := &UploadJoined{Places: []int{}, Paths: []string{}, Of: len(lf.Tracks)}
		paths := models.TrackPathsInBook(lf.Tracks)
		for _, f := range tracks {
			place := slices.IndexFunc(lf.Tracks, func(t *models.FileTrack) bool { return f.TrackID != nil && t.ID == *f.TrackID })
			if place < 0 {
				return nil
			}
			out.Places = append(out.Places, place+1)
			out.Paths = append(out.Paths, paths[place])
		}
		return out
	}
	return nil
}

// joiningTracks reports whether an audiobook other than except is answered
// to add its files as Tracks of the library File fileID.
func (r *review) joiningTracks(fileID, except int) bool {
	for _, a := range r.audiobooks {
		// One taken out, or whose Book no longer goes there, adds nothing.
		if a.ID != except && r.joinsAsTracks(a) && *a.JoinFileID == fileID {
			return true
		}
	}
	return false
}
