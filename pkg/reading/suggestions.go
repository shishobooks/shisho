package reading

import (
	"context"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/models"
)

// maxSuggestions is how many Books Reading History shows for one Unlinked
// Read-through. A bare series title by a prolific author can match dozens;
// Change book finds the rest.
const maxSuggestions = 5

// ErrNotUnlinked refuses a suggestion request for a Read-through that has a
// Book, which nothing is suggested for.
var ErrNotUnlinked = errors.New("the read-through isn't unlinked")

// identityOf is what an Unlinked Read-through's copy says about which book
// it's of.
func identityOf(title string, authors []string, ids []models.ReadThroughIdentifier) bookmatch.Identity {
	identity := bookmatch.Identity{Title: title, Authors: authors}
	for _, id := range ids {
		identity.Identifiers = append(identity.Identifiers, bookmatch.Identifier{Type: id.Type, Value: id.Value})
	}
	return identity
}

func readThroughKey(rt *models.ReadThrough) bookmatch.Key {
	title := ""
	if rt.BookTitle != nil {
		title = *rt.BookTitle
	}
	return bookmatch.Prepare(identityOf(title, rt.BookAuthors, rt.BookIdentifiers))
}

// knownKeys are the keys of the identities the user matched rt to by hand
// (KnownAs).
func knownKeys(rt *models.ReadThrough) []bookmatch.Key {
	keys := make([]bookmatch.Key, len(rt.KnownAs))
	for i, known := range rt.KnownAs {
		keys[i] = bookmatch.Prepare(identityOf(known.Title, known.Authors, known.Identifiers))
	}
	return keys
}

// groupReadThroughs numbers Unlinked Read-throughs rts, then the records
// whose keys are extra, into identities, as bookmatch.Group does, except
// that a Read-through is also each identity it's known as: two records are
// one identity when a key of one joins a key of the other. It returns the
// identity of each of rts, then of each of extra.
func groupReadThroughs(rts []*models.ReadThrough, extra []bookmatch.Key) []int {
	var keys []bookmatch.Key
	var owners []int
	for i, rt := range rts {
		keys = append(keys, readThroughKey(rt))
		owners = append(owners, i)
		for _, key := range knownKeys(rt) {
			keys = append(keys, key)
			owners = append(owners, i)
		}
	}
	for i, key := range extra {
		keys = append(keys, key)
		owners = append(owners, len(rts)+i)
	}
	parent := make([]int, len(rts)+len(extra))
	for i := range parent {
		parent[i] = i
	}
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	first := map[int]int{}
	for i, group := range bookmatch.Group(keys) {
		owner := owners[i]
		if other, ok := first[group]; ok {
			a, b := root(owner), root(other)
			parent[max(a, b)] = min(a, b)
			continue
		}
		first[group] = owner
	}
	out := make([]int, len(parent))
	for i := range out {
		out[i] = root(i)
	}
	return out
}

// suggestionSet is what's suggested for a user's Unlinked Read-throughs.
type suggestionSet struct {
	// byReadThrough are the ids of the Books suggested for each Unlinked
	// Read-through that has any, by Read-through id.
	byReadThrough map[int][]int
	// identities is how many identities have a Book suggested.
	identities int
}

// suggest works out what's suggested for every one of user's Unlinked
// Read-throughs: the Books in libraries user can reach that are of the same
// book (bookmatch), by its own identity or one it's known as (KnownAs),
// less those user said "Not this Book" to for a Read-through of the same
// identity. Read-throughs are grouped into identities with
// groupReadThroughs, and a rejection holds for every
// identity with a Read-through of the same book as the one it was made
// for, rereads included. It's worked out when asked; nothing runs in the
// background.
func (svc *Service) suggest(ctx context.Context, user *models.User) (suggestionSet, error) {
	set := suggestionSet{byReadThrough: map[int][]int{}}
	rts, err := svc.unlinkedReadThroughs(ctx, user.ID)
	if err != nil || len(rts) == 0 {
		return set, err
	}
	var rejections []*models.RejectedSuggestion
	err = svc.db.NewSelect().Model(&rejections).Where("rjs.user_id = ?", user.ID).Scan(ctx)
	if err != nil {
		return set, errors.WithStack(err)
	}

	// Each Read-through is looked for by its own identity and by those it's
	// known as, such as an import's a KOReader copy paired with.
	var keys []bookmatch.Key
	var owners []int
	for i, rt := range rts {
		keys = append(keys, readThroughKey(rt))
		owners = append(owners, i)
		for _, key := range knownKeys(rt) {
			keys = append(keys, key)
			owners = append(owners, i)
		}
	}
	found, err := bookmatch.Find(ctx, svc.db, user.GetAccessibleLibraryIDs(), keys)
	if err != nil {
		return set, errors.WithStack(err)
	}
	groups := groupReadThroughs(rts, nil)
	rejected := map[int]map[int]bool{}
	for _, r := range rejections {
		rejection := bookmatch.Prepare(identityOf(r.Title, r.Authors, r.Identifiers))
		for j, key := range keys {
			if !key.Same(rejection) {
				continue
			}
			group := groups[owners[j]]
			if rejected[group] == nil {
				rejected[group] = map[int]bool{}
			}
			rejected[group][r.BookID] = true
		}
	}

	suggested := map[int]bool{}
	for j, match := range found {
		i := owners[j]
		rt := rts[i]
		for _, bookID := range match.BookIDs {
			if !rejected[groups[i]][bookID] && !slices.Contains(set.byReadThrough[rt.ID], bookID) {
				set.byReadThrough[rt.ID] = append(set.byReadThrough[rt.ID], bookID)
				suggested[groups[i]] = true
			}
		}
	}
	set.identities = len(suggested)
	return set, nil
}

func (svc *Service) unlinkedReadThroughs(ctx context.Context, userID int) ([]*models.ReadThrough, error) {
	var rts []*models.ReadThrough
	err := svc.db.NewSelect().Model(&rts).Where("rt.user_id = ? AND rt.book_id IS NULL", userID).OrderExpr("rt.id").Scan(ctx)
	return rts, errors.WithStack(err)
}

// SuggestionCount is how many identities among user's Unlinked
// Read-throughs have a Book suggested: rereads of one Book count once.
func (svc *Service) SuggestionCount(ctx context.Context, user *models.User) (int, error) {
	set, err := svc.suggest(ctx, user)
	return set.identities, err
}

// RejectSuggestion stores that rt's user said "Not this Book" to bookID for
// it. The rejection is of rt's identity, so no Read-through of that identity
// is suggested bookID again. It keeps the identifiers of every Read-through
// of the identity, so it still holds when the reread that joined the
// identity together goes, and is of each identity those Read-throughs are
// known as too (KnownAs), which suggest Books and match import rows as well. Saying it again changes nothing. It refuses with
// ErrNotUnlinked a Read-through with a Book.
func (svc *Service) RejectSuggestion(ctx context.Context, rt *models.ReadThrough, bookID int) error {
	if rt.BookID != nil {
		return ErrNotUnlinked
	}
	rejection := &models.RejectedSuggestion{
		CreatedAt:   svc.now(),
		UserID:      rt.UserID,
		BookID:      bookID,
		Authors:     rt.BookAuthors,
		Identifiers: []models.ReadThroughIdentifier{},
	}
	if rt.BookTitle != nil {
		rejection.Title = *rt.BookTitle
	}
	if rejection.Authors == nil {
		rejection.Authors = []string{}
	}
	rts, err := svc.unlinkedReadThroughs(ctx, rt.UserID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(rts, func(other *models.ReadThrough) bool { return other.ID == rt.ID })
	if at < 0 {
		rts, at = append(rts, rt), len(rts)
	}
	groups := groupReadThroughs(rts, nil)
	var known []models.ReadThroughIdentity
	for i, other := range rts {
		if groups[i] != groups[at] {
			continue
		}
		for _, id := range other.BookIdentifiers {
			if !slices.Contains(rejection.Identifiers, id) {
				rejection.Identifiers = append(rejection.Identifiers, id)
			}
		}
		known, _ = withKnown(known, other.KnownAs...)
	}
	rejections := []*models.RejectedSuggestion{rejection}
	for _, identity := range known {
		rejections = append(rejections, &models.RejectedSuggestion{
			CreatedAt:   rejection.CreatedAt,
			UserID:      rt.UserID,
			BookID:      bookID,
			Title:       identity.Title,
			Authors:     nonNil(identity.Authors),
			Identifiers: nonNil(identity.Identifiers),
		})
	}
	_, err = svc.db.NewInsert().Model(&rejections).On("CONFLICT DO NOTHING").Exec(ctx)
	return errors.WithStack(err)
}

// describeSuggestions describes the Books suggested for each of
// readThroughs as Reading History shows them, up to maxSuggestions each, by
// Read-through id, every one getting a list, empty when nothing is
// suggested for it.
func (svc *Service) describeSuggestions(ctx context.Context, user *models.User, readThroughs []*models.ReadThrough, set suggestionSet) (map[int][]*ReadThroughSuggestion, error) {
	described := make(map[int][]*ReadThroughSuggestion, len(readThroughs))
	var bookIDs []int
	for _, rt := range readThroughs {
		described[rt.ID] = []*ReadThroughSuggestion{}
		if rt.BookID != nil {
			// Linked since the suggestions were worked out.
			continue
		}
		ids := set.byReadThrough[rt.ID]
		bookIDs = append(bookIDs, ids[:min(len(ids), maxSuggestions)]...)
	}
	if len(bookIDs) == 0 {
		return described, nil
	}
	books, err := svc.loadBooks(ctx, bookIDs)
	if err != nil {
		return nil, err
	}
	authors, err := authorNames(ctx, svc.db, bookIDs)
	if err != nil {
		return nil, err
	}
	for _, rt := range readThroughs {
		if rt.BookID != nil {
			continue
		}
		for _, id := range set.byReadThrough[rt.ID] {
			book := books[id]
			if book == nil || len(described[rt.ID]) == maxSuggestions {
				continue
			}
			link := bookLink(user, book)
			if link == nil {
				continue
			}
			s := &ReadThroughSuggestion{Book: *link, Title: book.Title, Subtitle: subtitleOf(book.Subtitle), Authors: authors[id]}
			if s.Authors == nil {
				s.Authors = []string{}
			}
			if book.Library != nil {
				s.LibraryName = book.Library.Name
			}
			described[rt.ID] = append(described[rt.ID], s)
		}
	}
	return described, nil
}

// fullTitle is a Book's title with its subtitle after a colon, which tells
// volumes of a series apart.
// subtitleOf is subtitle, nil when it's empty.
func subtitleOf(subtitle *string) *string {
	if subtitle == nil || *subtitle == "" {
		return nil
	}
	return subtitle
}

func fullTitle(title string, subtitle *string) string {
	if subtitle == nil || *subtitle == "" {
		return title
	}
	return title + ": " + *subtitle
}
