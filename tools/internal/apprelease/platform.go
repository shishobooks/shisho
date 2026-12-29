// Package apprelease is what releasing the Shisho app has in common between
// the App Store (tools/appstore) and Google Play (tools/playstore): the
// version in development, the release tags, the app's commits since a
// release with the notes Claude drafts from them, and the store builds'
// commits, which are their workflow runs'. docs/agents/releases.md has the
// process.
package apprelease

import "regexp"

// Platform is one app's release facts.
type Platform struct {
	// Name is what scripts/upload-changes.sh calls the app: ios or android.
	Name string
	// TagPrefix starts each release's tag, such as ios-v0.1.0. Server
	// tooling only reads v tags, so these never pass for a server release.
	TagPrefix string
	// VersionFile holds the version in development, the first group of
	// Version.
	VersionFile string
	Version     *regexp.Regexp
	// InstallFile holds the oldest server the app works with, the first
	// group of MinimumServer.
	InstallFile   string
	MinimumServer *regexp.Regexp
	// AppPaths are the paths the store's upload builds the app from, less
	// its tests: the commits release notes cover. scripts/upload-changes.sh
	// has the list each upload goes by.
	AppPaths []string
	// NotesDir holds each release's notes, as <version>.txt, and DraftDir
	// the drafts a release hasn't sent yet.
	NotesDir, DraftDir string
	// MaxNotes is the store's limit on the notes, in characters.
	MaxNotes int
	// Store, Notes, and Builds name the store, its release notes, and the
	// builds a number names, in messages.
	Store, Notes, Builds string
	// App describes the app to Claude, which drafts the notes, and Layout
	// how to lay them out.
	App, Layout string
	// Workflow uploads each build, whose run number is the build's number,
	// in a step UploadStep of a job UploadJob.
	Workflow, UploadJob, UploadStep string
	// Review is where `release` sends a version, in messages.
	Review string
	// ReleaseTask is the mise task that sends a version to review.
	ReleaseTask string
}

// IOS is the iPhone and iPad app, on the App Store.
var IOS = Platform{
	Name:          "ios",
	TagPrefix:     "ios-v",
	VersionFile:   "mobile/ios/Config/Shisho.xcconfig",
	Version:       regexp.MustCompile(`(?m)^MARKETING_VERSION = (\d+\.\d+\.\d+)$`),
	InstallFile:   "mobile/ios/Shisho/Core/Installation.swift",
	MinimumServer: regexp.MustCompile(`minimumServerVersion = "(\d+\.\d+\.\d+)"`),
	AppPaths:      []string{"mobile/ios", ":!mobile/ios/ShishoTests", ":!mobile/ios/ShishoAPI/Tests", "app/libraries/foliate", "app/assets/fonts"},
	NotesDir:      "mobile/store/ios/whats-new",
	DraftDir:      "tmp/app-store",
	MaxNotes:      4000,
	Store:         "App Store Connect",
	Notes:         "What's New",
	Builds:        "TestFlight",
	App:           `the App Store "What's New" text for a release of the Shisho app, an iPhone and iPad app`,
	Layout:        `Group the lines by the area of the app they're about, under a short heading naming it the way someone using the app thinks of it, such as "Audiobooks", "Downloads", or "Reading Stats", never by kind of change such as "New" or "Fixed". Pick areas that fit this release's changes, and split one that runs long. A line that doesn't clearly belong to an area, or would be its area's only line, goes in a last group headed "Other" instead. Put the area that matters most first, with Other always last, and the line that matters most first in each group, new things before fixes. Write each heading alone on its line, each item as one short sentence on a line starting with "- ", and a blank line between groups. When there would be only one group, as in a release with a few lines, leave out the headings and write the lines alone.`,
	Workflow:      "testflight.yml",
	UploadJob:     "Upload to TestFlight",
	UploadStep:    "Sign and upload",
	Review:        "App Review",
	ReleaseTask:   "mise ios:release",
}

// Android is the Android app, on Google Play.
var Android = Platform{
	Name:          "android",
	TagPrefix:     "android-v",
	VersionFile:   "mobile/android/app/build.gradle.kts",
	Version:       regexp.MustCompile(`(?m)^[ \t]*versionName = "(\d+\.\d+\.\d+)"$`),
	InstallFile:   "mobile/android/core/src/main/kotlin/com/shishobooks/shisho/core/Installation.kt",
	MinimumServer: regexp.MustCompile(`MINIMUM_SERVER_VERSION = "(\d+\.\d+\.\d+)"`),
	AppPaths: []string{
		"mobile/android", ":!mobile/android/*/src/test/*", ":!mobile/android/app/src/debug",
		"app/libraries/foliate", "app/assets/fonts",
		// What the Android build copies from the iOS app.
		"mobile/ios/Shisho/Resources/Fonts", "mobile/ios/Shisho/Resources/Assets.xcassets/Logo.imageset", "mobile/ios/Shisho/Reader/ReaderWeb",
	},
	NotesDir: "mobile/store/android/whats-new",
	DraftDir: "tmp/play-store",
	// Per language.
	MaxNotes: 500,
	Store:    "Google Play",
	Notes:    "release notes",
	Builds:   "Google Play",
	App:      `the Google Play "What's new" release notes for a release of the Shisho app, an Android app for phones, tablets, and Android Auto,`,
	// Too short for headings: Play shows a few lines.
	Layout:      `Write each item as one short sentence on a line starting with "- ", with no headings, the line that matters most first and new things before fixes. The limit fits only a handful of lines, so when there are more changes, keep the ones most people will notice and fold or leave out the rest.`,
	Workflow:    "play.yml",
	UploadJob:   "Upload to Google Play",
	UploadStep:  "Upload",
	Review:      "production",
	ReleaseTask: "mise android:release",
}
