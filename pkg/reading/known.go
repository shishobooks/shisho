package reading

import (
	"context"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// A Read-through remembers what the user decided about it by hand, so
// importing the same history again adds only what isn't there (ADR 0034):
// the identities they matched to it (KnownAs), such as an import row whose
// title isn't its Book's, and the passes they said are it but whose days
// it didn't keep (MergedPasses).

// copyIdentity is what rt's copy says it's of, as KnownAs keeps one, or
// false when it says nothing.
func copyIdentity(rt *models.ReadThrough) (models.ReadThroughIdentity, bool) {
	identity := models.ReadThroughIdentity{
		Authors:     nonNil(rt.BookAuthors),
		Identifiers: nonNil(rt.BookIdentifiers),
	}
	if rt.BookTitle != nil {
		identity.Title = *rt.BookTitle
	}
	return identity, identity.Title != "" || len(identity.Identifiers) > 0
}

// importIdentity is an import row's identity as KnownAs keeps it.
func importIdentity(item ImportItem) models.ReadThroughIdentity {
	return models.ReadThroughIdentity{Title: item.Title, Authors: nonNil(item.Authors), Identifiers: nonNil(item.Identifiers), Format: item.Format}
}

func sameIdentity(a, b models.ReadThroughIdentity) bool {
	return a.Title == b.Title && slices.Equal(a.Authors, b.Authors) && slices.Equal(a.Identifiers, b.Identifiers) && a.Format == b.Format
}

// withKnown is known with each of more it lacks added, and whether it
// added any.
func withKnown(known []models.ReadThroughIdentity, more ...models.ReadThroughIdentity) ([]models.ReadThroughIdentity, bool) {
	out := slices.Clone(known)
	added := false
	for _, identity := range more {
		if !slices.ContainsFunc(out, func(k models.ReadThroughIdentity) bool { return sameIdentity(k, identity) }) {
			out = append(out, identity)
			added = true
		}
	}
	return out, added
}

// withMerged is merged with each of more it lacks added.
func withMerged(merged []models.ReadThroughPass, more []models.ReadThroughPass) []models.ReadThroughPass {
	out := slices.Clone(merged)
	for _, m := range more {
		if !hasMergedPass(out, Pass{Outcome: m.Outcome, BeginDay: m.BeginDay, EndDay: m.EndDay}) {
			out = append(out, m)
		}
	}
	return out
}

// rememberIdentities adds identities to rt's KnownAs, writing it when
// that changes it.
func rememberIdentities(ctx context.Context, tx bun.IDB, rt *models.ReadThrough, identities ...models.ReadThroughIdentity) error {
	known, added := withKnown(rt.KnownAs, identities...)
	if !added {
		return nil
	}
	rt.KnownAs = known
	_, err := tx.NewUpdate().Model(rt).Column("known_as").WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// KnownBook is a Book the user matched an identity to by hand, by way of
// one of their Read-throughs of it.
type KnownBook struct {
	BookID   int
	Identity models.ReadThroughIdentity
}

// KnownBooks are the Books userID matched an identity to by hand, each
// with the identity, from their Read-throughs of them.
func (svc *Service) KnownBooks(ctx context.Context, userID int) ([]KnownBook, error) {
	var rts []*models.ReadThrough
	err := svc.db.NewSelect().
		Model(&rts).
		Column("rt.book_id", "rt.known_as").
		Where("rt.user_id = ? AND rt.book_id IS NOT NULL AND rt.known_as IS NOT NULL", userID).
		OrderExpr("rt.id").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var out []KnownBook
	for _, rt := range rts {
		for _, identity := range rt.KnownAs {
			out = append(out, KnownBook{BookID: *rt.BookID, Identity: identity})
		}
	}
	return out, nil
}
