# Breaking Changes, Notices, and Releases

## Breaking change upgrade notes and notices

Root `AGENTS.md` defines a breaking change, its two markers, and notices. Write one bullet per change for an operator or user who is upgrading. For a breaking change: what changed, what they must do, and what happens if they do not. For a notice: what they will see, in numbers where there are some, and why it needs nothing from them.

Pull requests squash-merge with the PR body as the commit message, so these bullets end up in git history and `scripts/release.sh` copies them into the changelog under the commit's subject, in a Breaking Changes or Notices block, and the release workflow copies both blocks onto the GitHub release. There is no way to add notes at release time. What the generator copies from the section is defined in `scripts/lib/changelog.sh` and pinned by `scripts/changelog_test.sh`; read those rather than guessing at the format.

## Releases

`mise release <version>` cuts a release (`--dry-run` prints the changelog entry and changes nothing); `scripts/release.sh` is the procedure. The comments in `.goreleaser.yaml` explain why breaking changes and notices appear only in the release header.

## App Store releases of the Shisho app

The app has versions of its own, apart from the server's. `MARKETING_VERSION` in `mobile/ios/Config/Shisho.xcconfig` is the version in development; TestFlight's builds carry it. The listing's text and the screenshots' captions are in `mobile/store/ios`; the API key's variables are the ones `mise ios:upload` takes, which `mise ios:release`, `mise ios:publish`, `mise ios:upload:check` and `mise ios:changes` also read from a `.env` at the checkout's root. `tools/appstore` is the procedure:

1. If a screen in the screenshots changed, `mise ios:screenshots`, with `DEMO_CORPUS_DIR` naming a demo-corpus clone. It captures each device in dark and light, a run apiece; `-- -device ipad -appearance light` takes one again, and `mise ios:screenshots:frame` lays them out again without capturing. Look at every image in `tmp/app-store/framed`: the pieces lifted off the screens are boxes measured on the captures (`mobile/store/ios/screenshots.mjs`), so a screen whose layout moved needs its boxes measured again.
2. `mise ios:release`, on a clean master, once TestFlight's workflow has uploaded its newest app change, or `mise ios:release -- -build N` to submit build N, such as the one tested when newer ones have landed since. It drafts What's New for the maintainer to edit, and asks before it sends anything to Apple. Add `-screenshots tmp/app-store/framed` after step 1, which the first release needs, after the same `--` as any other flag (`mise ios:release -- -build N -screenshots tmp/app-store/framed`): a later version starts with the last one's screenshots. After a rejection, run it again once the fix is merged and uploaded.
3. `mise ios:publish`, once Apple approves the version. It releases the version, tags the commit its build came from, such as `ios-v0.1.0`, and moves `MARKETING_VERSION` on.

- **`mise ios:changes` previews the next release**: the app's commits since the version last sent to App Review and the What's New they'd draft, to judge whether there's enough for one.
- **Publish soon after approval.** App Store Connect refuses builds under an approved version, so TestFlight's workflow fails at `mise ios:upload:check`, before it builds, until `MARKETING_VERSION` moves on.
- **What's New names the minimum server version only in a release that changes it**, which is `minimumServerVersion` in `Installation.swift`; the draft says so when it moved since the last release, and `mise ios:release` refuses notes that leave out a raise. The description never names it, since it would go stale between releases; the app itself says when a server is too old for it.
- **The description is plain text**: App Store Connect shows links in it as text. The listing's only tappable links are its URLs, such as `marketing_url.txt`, the Developer Website link.
- **App Privacy, the category, age rating, price, availability, copyright, and review notes are set in App Store Connect**, not by these tasks. The reviewer's password is never committed.
- **Server tooling only looks at `v` tags.** Anything new that reads tags has to, too, or an app release passes for a server's.

## TestFlight builds of the Shisho app

`.github/workflows/testflight.yml` uploads an iOS build to App Store Connect when a push to master finds the app changed since the last successful run, as `scripts/upload-changes.sh ios` decides, and on a manual run on master from the Actions tab. App Store Connect gives each processed build to the internal testing group, the maintainer and their partner, through the group's automatic distribution; internal testers need no Beta App Review. TestFlight's copy is the everyday Shisho on their phones. How the archive is signed, and why the API key in the repository secrets is an Admin key, is in the comments on `ios:archive` and `ios:upload` in `mise.toml`.

- **A failed upload goes out with the next push to master, whatever it changes.** To ship it sooner, start a manual run. Rerunning the failed run fails at once: a rerun keeps its run number, which is the build number, so it could land below a newer upload.
- **A change only to how the build is made, such as the tasks in `mise.toml`, uploads nothing by itself.** Start a manual run to ship it.
- **To check signing without uploading**, run `mise ios:archive`, then `mise ios:upload --export-only` with the API key in the environment it names. `codesign -d --entitlements -` on the app in the `.ipa` it writes should list CarPlay's. An export from an archive that lost them still succeeds, so look. `xcrun altool --validate-app` with the same key then runs App Store Connect's checks on the `.ipa` without using up a build number.

## Google Play builds of the Shisho app

`.github/workflows/play.yml` is TestFlight's workflow for Android: it uploads a release bundle to Google Play's internal test when a push to master finds the Android app changed since the last upload, as `scripts/upload-changes.sh android` decides, and on a manual run on master. The internal test usually reaches the maintainer's own phones within minutes, with no review; when testers can't install a build, Play Console's Publishing overview says what it's waiting on. `versionName` in `mobile/android/app/build.gradle.kts` is the version in development, and the run number is the version code. The secrets the workflow reads are the ones `mise android:bundle` and `mise android:upload` take, the keystore as base64. The listing's text is in `mobile/store/android/listing`, which Play Console's main store listing takes by hand.

- **The closed test gets a build when the maintainer promotes one** from the internal test in Play Console. Play reviews every closed release, and an upload never cancels a review in progress: one that finds a review going fails, and its build goes out with the next push once the review is over. Uploading to the closed test on every push would restart its review each time.
- **Personal Play accounts reach production through the closed test**, which needs a number of testers opted in for a number of days in a row (Play Console's dashboard shows the current rule and the count) before the app can apply for production access.
- **Play App Signing holds the app signing key.** The keystore in the secrets is the upload key, which Play Console can reset if it leaks or is lost. A copy of the app installed from Play is signed with Google's key, so a bundle or APK built with the upload key can't update it, or be updated by it, without uninstalling.
- **Play learns the app from its first bundle, uploaded by hand.** Until then the API can't find the app, and until a first release is rolled out on some track it takes only draft releases, so uploads fail until both are done. Take the bundle from a dry run, or from any run's artifacts, and roll it out on the internal test in Play Console. Play can review an app's first release, even on the internal test, so check the Publishing overview.
- **A dry run builds and signs without uploading.** Every run keeps the bundle and the APK as its artifacts. Locally, `mise android:bundle` does the same with the keystore in the environment. Either APK installs by sideloading, on a phone without Play's copy.
- **The listing, Data safety, content rating, target audience, app access, and the foreground service declarations are set in Play Console**, not by these tasks, and a closed release can't be sent for review while any of them is unfinished. The reviewer's password is never committed.
- **An upload sends everything waiting in Play Console for review with it**, such as a release promoted to the closed test or an edited listing. Finish Console changes before the next push to master uploads, or disable the workflow from the Actions tab while preparing ones that must wait. When Play wants changes sent by hand, as after a rejection, uploads fail until they're sent or discarded in Play Console.
- **The service account's permissions are granted on the app alone**, in Play Console's Users and permissions: "Release apps to testing tracks" for uploads, and "Release to production, exclude devices, and use Play App Signing" for `mise android:release`. `mise android:publish` and `mise android:changes` need nothing more.
- **Reruns, failed uploads, and changes to how the build is made work as TestFlight's do**: a rerun keeps its version code and fails at once, so start a new run; a failed upload goes out with the next push to master, whatever it changes; and a change only to how the build is made, such as `mise.toml` or `.github/actions/setup-android`, uploads nothing until a manual run.

## Google Play releases of the Shisho app

Play's builds carry `versionName`, the Android app's own version in development. The service account key is the one `mise android:upload` takes, `GOOGLE_PLAY_KEY_PATH`, which `mise android:release`, `mise android:publish`, and `mise android:changes` also read from a `.env` at the checkout's root. `tools/playstore` is the procedure, and shares how notes are drafted and releases are tagged with `tools/appstore` (`tools/internal/apprelease`):

1. `mise android:release`, on a clean master, once Google Play's workflow has uploaded its newest app change to the internal test, or `mise android:release -- -build N` to send version code N. It drafts the release notes for the maintainer to edit, commits them to `whats-new` beside `mobile/store/android/listing`, and asks before it puts the build on the production track for Play's review. Play publishes it once it's approved, unless Managed publishing is on in Play Console. After a refusal or a rejection, run it again: it picks up the committed notes.
2. `mise android:publish`, once Play has published the version. It tags the commit its build came from, such as `android-v0.1.0`, and moves `versionName` on.

- **`mise android:changes` previews the next release**, as `mise ios:changes` does, from the newest build sent to production.
- **Play's release notes take 500 characters**, so they're a few lines with no headings. They name the minimum server version (`MINIMUM_SERVER_VERSION` in `Installation.kt`) only in a release that changes it, as What's New does. The first release has none before it to draft from, so it starts from an empty file.
- **Sending a release sends whatever Play Console has ready for review with it**, as an upload does, so finish or discard Console changes first. It's refused while anything is in review, such as a closed test's release, and while production is in review, uploads fail and their build goes out with the next push.
- **Release while Google Play's workflow isn't uploading.** Play keeps one open edit per account, so the release's cancels an upload in progress, which then goes out with the next push. Reading releases needs no edit, so `-check`, `publish`, and `changes` never cancel one.
- **Countries, the production listing, and the review's other questions are set in Play Console.**
