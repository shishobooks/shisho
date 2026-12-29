package main

import (
	"context"
	"os"

	"github.com/shishobooks/shisho/tools/internal/apprelease"
)

// submittedSource looks up the version last sent to App Review with the API
// key, or is nil when neither of its variables is set, which leaves
// `changes` the last release's tag. Half a key fails, as a broken one does.
func submittedSource() func(context.Context) (string, string, string, error) {
	if os.Getenv("APP_STORE_CONNECT_KEY_ID") == "" && os.Getenv("APP_STORE_CONNECT_ISSUER_ID") == "" {
		return nil
	}
	return func(ctx context.Context) (string, string, string, error) {
		c, err := newClient()
		if err != nil {
			return "", "", "", err
		}
		s, err := openStore(ctx, c)
		if err != nil {
			return "", "", "", err
		}
		version, number, err := s.submittedBuild(ctx)
		if number == "" || err != nil {
			return "", "", "", err
		}
		commit, err := apprelease.IOS.BuildCommit(ctx, number)
		return version, number, commit, err
	}
}
