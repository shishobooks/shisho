package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"
)

// filesFontName is the font the import flow picks in Files, a TTF from the
// web reader's own bundled fonts under a name of the harness's.
const filesFontName = "Harness Font.ttf"

// filesFontSource is the bundled font, from the repository's root, that the
// harness copies in under filesFontName.
const filesFontSource = "app/assets/fonts/noto-serif/NotoSerif-Variable.ttf"

// seedFiles puts the font the import flow picks into the simulator's Files,
// under On My iPhone, where the document picker's Browse tab opens. Flows
// can't add files themselves; Maestro adds only photos and videos.
func seedFiles(ctx context.Context, root, udid string) error {
	// Any installed app's listing names the system's groups; Files' local
	// storage is one of them.
	out, err := simctl(ctx, "get_app_container", udid, "com.apple.DocumentsApp", "groups")
	if err != nil {
		return err
	}
	home, err := simctl(ctx, "getenv", udid, "HOME")
	if err != nil {
		return err
	}
	dir, ok := localStorage(out, home)
	if !ok {
		return errors.New("the simulator has no Files storage on the device")
	}
	// The group's own folder must be there already: one made here would be
	// somewhere Files never reads.
	if _, err := os.Stat(filepath.Dir(dir)); err != nil {
		return errors.Wrap(err, "the simulator's Files storage isn't where its listing says")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	font, err := os.ReadFile(filepath.Join(root, filesFontSource))
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(filepath.Join(dir, filesFontName), font, 0o600))
}

// androidDownloads is where the import flow's font goes on Android: the
// Download folder, which the app's document picker opens in.
const androidDownloads = "/sdcard/Download/"

// seedAndroidFiles puts the font the import flow picks into the emulator's
// Download folder. The picker lists the folder's files from storage itself,
// so the file needs no media scan to show.
func seedAndroidFiles(ctx context.Context, root string, e *emulator) error {
	font := filepath.Join(root, filesFontSource)
	_, err := e.adb(ctx, "push", font, androidDownloads+filesFontName)
	return err
}

// localStorage finds the folder Files shows as On My iPhone, from simctl's
// listing of an app's group containers and the simulator's home. A cloned
// simulator's listing gives the paths in the device it was cloned from,
// such as the harness's base, which the flows must never change; the clone
// has the same folders under its own home.
func localStorage(groups, home string) (string, bool) {
	for _, line := range strings.Split(groups, "\n") {
		id, path, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && id == "group.com.apple.FileProvider.LocalStorage" {
			return filepath.Join(home, "Containers", "Shared", "AppGroup", filepath.Base(path), "File Provider Storage"), true
		}
	}
	return "", false
}
