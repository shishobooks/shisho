package main

import (
	"context"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestMoveCorpusMedia(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "data.sqlite")
	db, err := openServerDB(path)
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE library_paths (id INTEGER PRIMARY KEY, filepath TEXT NOT NULL)`,
		`CREATE TABLE files (id INTEGER PRIMARY KEY, filepath TEXT NOT NULL, name TEXT, pages INTEGER)`,
		`CREATE VIRTUAL TABLE files_fts USING fts5(filepath)`,
		`INSERT INTO library_paths VALUES (1, '/media')`,
		`INSERT INTO files VALUES (1, '/media/Oz/Oz.epub', 'About /media/files', 3), (2, '/mediator/b.epub', NULL, NULL)`,
		`INSERT INTO files_fts VALUES ('/media/Oz/Oz.epub')`,
	} {
		_, err := db.ExecContext(ctx, statement)
		require.NoError(t, err)
	}

	require.NoError(t, moveCorpusMedia(ctx, db, "/tmp/run/library"))

	var got string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT filepath FROM library_paths`).Scan(&got))
	assert.Equal(t, "/tmp/run/library", got)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT filepath FROM files WHERE id = 1`).Scan(&got))
	assert.Equal(t, "/tmp/run/library/Oz/Oz.epub", got)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT name FROM files WHERE id = 1`).Scan(&got))
	assert.Equal(t, "About /media/files", got, "only a path that starts in the media folder moves")
	require.NoError(t, db.QueryRowContext(ctx, `SELECT filepath FROM files WHERE id = 2`).Scan(&got))
	assert.Equal(t, "/mediator/b.epub", got, "a folder that only shares its name's start stays")
}

func TestNewestRuntime(t *testing.T) {
	t.Parallel()
	listing := []byte(`{"runtimes":[
		{"identifier":"ios-26-5","platform":"iOS","version":"26.5","isAvailable":true,"supportedDeviceTypes":[{"name":"iPhone 17 Pro Max","identifier":"max"}]},
		{"identifier":"ios-27-2","platform":"iOS","version":"27.2","isAvailable":true,"supportedDeviceTypes":[{"name":"iPhone 17 Pro Max","identifier":"max"},{"name":"iPhone Duo","identifier":"duo"}]},
		{"identifier":"ios-28-0","platform":"iOS","version":"28.0","isAvailable":false,"supportedDeviceTypes":[{"name":"iPhone 17 Pro Max","identifier":"max"}]}
	]}`)
	deviceType, runtime, err := newestRuntime(listing, regexp.MustCompile("^iPhone 17 Pro Max$"))
	require.NoError(t, err)
	assert.Equal(t, "max", deviceType.Identifier)
	assert.Equal(t, "ios-27-2", runtime.Identifier)
	_, _, err = newestRuntime(listing, regexp.MustCompile("^iPhone 3G$"))
	require.Error(t, err)
}

// The flow isn't in the flows folder, whose checks would notice a subflow
// renamed under it.
func TestScreenshotsFlowRunsFlowsThatExist(t *testing.T) {
	t.Parallel()
	path := filepath.Join("../..", screenshotsFlow)
	ran := 0
	flowSteps(t, path, func(command *yaml.Node, _ bool) {
		if name, args := commandName(command); name == "runFlow" {
			file := argument(args, "file")
			if command.Content[1].Kind == yaml.ScalarNode {
				file = command.Content[1]
			}
			if file != nil {
				ran++
				assert.FileExists(t, filepath.Join(filepath.Dir(path), file.Value))
			}
		}
	})
	assert.Positive(t, ran)
}

func TestAbandonedScreenshotSimulator(t *testing.T) {
	t.Parallel()
	alive := func(pid int) bool { return pid == 42 }
	for name, want := range map[string]bool{
		screenshotSimulatorName(7):               true,
		screenshotSimulatorName(42):              false,
		"Shisho Screenshots 1764000000000000000": false, // No run to ask about.
		"Shisho Screenshots 7 archive":           false, // Named by hand.
		"Shisho Screenshots 7 1 2":               false,
		"Shisho Worktree flows 1 abc":            false,
		"iPhone 17 Pro":                          false,
	} {
		assert.Equal(t, want, abandonedScreenshotSimulator(name, alive), name)
	}
}
