package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"

	"github.com/shishobooks/shisho/tools/internal/apprelease"
)

const listingDir = "mobile/store/ios/listing"

// repo is the checkout a release is made from.
type repo struct{ apprelease.Repo }

func newRepo(root string) repo { return repo{apprelease.Repo{Root: root, Platform: apprelease.IOS}} }

// listing is the store's text, one file per field.
type listing struct {
	subtitle, description, keywords, promotionalText, supportURL, privacyURL string
	// marketingURL is the listing's Developer Website link: the description
	// is plain text, so it's the one place shishobooks.com can be tapped.
	marketingURL string
}

func (r repo) listing() (listing, error) {
	var l listing
	for _, f := range []struct {
		name  string
		limit int
		into  *string
	}{
		{"subtitle", 30, &l.subtitle},
		{"description", 4000, &l.description},
		{"keywords", 100, &l.keywords},
		{"promotional_text", 170, &l.promotionalText},
		{"support_url", 255, &l.supportURL},
		{"privacy_url", 255, &l.privacyURL},
		{"marketing_url", 255, &l.marketingURL},
	} {
		file := filepath.Join(listingDir, f.name+".txt")
		data, err := os.ReadFile(r.Path(file))
		if err != nil {
			return l, errors.WithStack(err)
		}
		text := strings.TrimSpace(string(data))
		if n := len([]rune(text)); n == 0 || n > f.limit {
			return l, errors.Errorf("%s has %d characters; App Store Connect takes 1 to %d", file, n, f.limit)
		}
		*f.into = text
	}
	return l, nil
}
