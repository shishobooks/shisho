package plugins

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
)

// canonicalizeSearchResultNames replaces each person, series, genre, tag, and
// publisher name in the results with the name of the library entity it refers
// to, by a different spelling or an Alias, so the review form shows what
// applying the result would attach. Without it, an Alias the apply resolves
// to an entity the book already has shows as a change. A name that matches
// nothing keeps the plugin's spelling, trimmed as the apply trims it. Entries
// left with the same name (and author role) collapse into the first, ignoring
// ASCII case as the apply's lookups do.
// A failed lookup fails the search rather than showing the plugin's names as
// changes the apply wouldn't make.
func canonicalizeSearchResultNames(ctx context.Context, resolver nameResolver, libraryID int, results []EnrichSearchResult) error {
	type key struct {
		cfg  aliases.ResourceConfig
		name string
	}
	memo := make(map[key]string)
	canonical := func(cfg aliases.ResourceConfig, name string) (string, error) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return name, nil
		}
		k := key{cfg, trimmed}
		if resolved, ok := memo[k]; ok {
			return resolved, nil
		}
		resolved := trimmed
		_, found, err := resolver.FindCanonical(ctx, cfg, trimmed, libraryID)
		switch {
		case err == nil:
			resolved = found
		case !errors.Is(err, sql.ErrNoRows):
			return "", errors.Wrapf(err, "failed to resolve %s name", cfg.ResourceTable)
		}
		memo[k] = resolved
		return resolved, nil
	}
	canonicalNames := func(cfg aliases.ResourceConfig, names []string) ([]string, error) {
		if names == nil {
			return nil, nil
		}
		out := make([]string, 0, len(names))
		seen := make(map[string]struct{}, len(names))
		for _, name := range names {
			resolved, err := canonical(cfg, name)
			if err != nil {
				return nil, err
			}
			if _, dup := seen[foldASCII(resolved)]; dup {
				continue
			}
			seen[foldASCII(resolved)] = struct{}{}
			out = append(out, resolved)
		}
		return out, nil
	}

	for i := range results {
		md := &results[i].ParsedMetadata
		if md.Authors != nil {
			authors := make([]mediafile.ParsedAuthor, 0, len(md.Authors))
			seen := make(map[mediafile.ParsedAuthor]struct{}, len(md.Authors))
			for _, author := range md.Authors {
				name, err := canonical(aliases.PersonConfig, author.Name)
				if err != nil {
					return err
				}
				author.Name = name
				author.Role = strings.TrimSpace(author.Role)
				k := mediafile.ParsedAuthor{Name: foldASCII(name), Role: author.Role}
				if _, dup := seen[k]; dup {
					continue
				}
				seen[k] = struct{}{}
				authors = append(authors, author)
			}
			md.Authors = authors
		}
		var err error
		if md.Narrators, err = canonicalNames(aliases.PersonConfig, md.Narrators); err != nil {
			return err
		}
		if md.Series, err = canonical(aliases.SeriesConfig, md.Series); err != nil {
			return err
		}
		if md.Genres, err = canonicalNames(aliases.GenreConfig, md.Genres); err != nil {
			return err
		}
		if md.Tags, err = canonicalNames(aliases.TagConfig, md.Tags); err != nil {
			return err
		}
		if md.Publisher, err = canonical(aliases.PublisherConfig, md.Publisher); err != nil {
			return err
		}
	}
	return nil
}

// foldASCII lowercases A-Z only, matching SQLite's NOCASE collation, which
// the name lookups use, so names it equates are the ones the apply resolves
// to one entity.
func foldASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}

// canonicalizeSearchResultIdentifiers puts each result's identifier types and
// values in the form a Scan or an apply stores them, so the
// review form doesn't show "978-0-316-76948-8" against a stored
// "9780316769488" as a change.
func canonicalizeSearchResultIdentifiers(results []EnrichSearchResult) {
	for i := range results {
		for j := range results[i].Identifiers {
			id := &results[i].Identifiers[j]
			id.Type = strings.TrimSpace(id.Type)
			id.Value = identifiers.NormalizeValue(id.Type, id.Value)
		}
	}
}
