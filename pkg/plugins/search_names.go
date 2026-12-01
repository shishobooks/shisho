package plugins

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/mediafile"
)

// canonicalizeSearchResultNames replaces each person, series, genre, tag, and
// publisher name in the results with the name of the library entity it refers
// to, by a different spelling or an Alias, so the review form shows what
// applying the result would attach. Without it, an Alias the apply resolves
// to an entity the book already has shows as a change. A name that matches
// nothing, or whose lookup fails, is left as the plugin wrote it. Entries that
// resolve to the same entity collapse into the first.
func canonicalizeSearchResultNames(ctx context.Context, resolver nameResolver, libraryID int, results []EnrichSearchResult, log logger.Logger) {
	type key struct {
		table string
		name  string
	}
	memo := make(map[key]string)
	canonical := func(cfg aliases.ResourceConfig, name string) string {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" || ctx.Err() != nil {
			return name
		}
		k := key{cfg.ResourceTable, trimmed}
		if resolved, ok := memo[k]; ok {
			return resolved
		}
		resolved := name
		_, found, err := resolver.FindCanonical(ctx, cfg, trimmed, libraryID)
		switch {
		case err == nil:
			resolved = found
		case !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil:
			log.Warn("failed to resolve search result name", logger.Data{"table": cfg.ResourceTable, "name": trimmed, "error": err.Error()})
		}
		memo[k] = resolved
		return resolved
	}
	canonicalNames := func(cfg aliases.ResourceConfig, names []string) []string {
		if names == nil {
			return nil
		}
		out := make([]string, 0, len(names))
		seen := make(map[string]struct{}, len(names))
		for _, name := range names {
			resolved := canonical(cfg, name)
			if _, dup := seen[resolved]; dup {
				continue
			}
			seen[resolved] = struct{}{}
			out = append(out, resolved)
		}
		return out
	}

	for i := range results {
		md := &results[i].ParsedMetadata
		if md.Authors != nil {
			authors := make([]mediafile.ParsedAuthor, 0, len(md.Authors))
			seen := make(map[mediafile.ParsedAuthor]struct{}, len(md.Authors))
			for _, author := range md.Authors {
				author.Name = canonical(aliases.PersonConfig, author.Name)
				if _, dup := seen[author]; dup {
					continue
				}
				seen[author] = struct{}{}
				authors = append(authors, author)
			}
			md.Authors = authors
		}
		md.Narrators = canonicalNames(aliases.PersonConfig, md.Narrators)
		md.Series = canonical(aliases.SeriesConfig, md.Series)
		md.Genres = canonicalNames(aliases.GenreConfig, md.Genres)
		md.Tags = canonicalNames(aliases.TagConfig, md.Tags)
		md.Publisher = canonical(aliases.PublisherConfig, md.Publisher)
	}
}
