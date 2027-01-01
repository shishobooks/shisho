# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.15.0] - 2027-01-01

### Breaking Changes
- **Make audiobook Files of Tracks and add MP3 audiobooks (#1110)**
  - MP3 files are now audiobook Files. MP3s an earlier version imported as
    supplements become main audiobook Files on the first Scan after
    upgrading, unless you made them supplements yourself. Nothing to do.
  - A Book's audio files of one File Type and narrators now join one
    audiobook File: a split M4B or a folder of per-chapter MP3s becomes one
    File on the first Scan. The joined File keeps each user's latest Reading
    Position, and every Bookmark, Reading Session and edited chapter,
    shifted to where its part now starts. The other Files are deleted, so
    their old download links (OPDS, the eReader browser, Share Links) stop
    working. Nothing to do; to keep two narrations apart, put `{Narrator}`
    in their names or give them different narrator tags.
  - Disc folders (`CD1`, `Disc 2`, and `Title (Disc 1)` in a folder named
    for the title) belong to the Book of the folder above them. Books an
    earlier Scan made per disc fold into that Book on the first Scan after
    upgrading, with their reading records.
  - Released Shisho apps on iOS and Android don't show multi-Track Files
    until app updates add support (#1104, #1105). Single-file audiobooks
    still show.

### Notices
- **Upload ebooks and comics from the web app (#1186)**
  - A custom role already named "librarian" (in any letter case) is
    renamed to "<name> (custom)" so the new built-in Librarian role can take
    the name. Its users and permissions are unchanged.
- **Fill in a File from one plugin's result, and keep a File's identifiers in Identify (#1183)**
  - New Books, and Files a Refresh rescans, are filled from one plugin's
    result. Details that only another plugin had no longer appear; apply
    that plugin's result in **Identify** to get them.
- **Recommend plugins for files Shisho can't open (#1145)**
  - After upgrading, Shisho scans every library once to count the files it
    can't open. A large library may show a scan running for a while after
    the first start.
- **Convert audiobooks between MP3 and M4B (#1135)**
  - Re-encoding an M4B whose files differ in format, and the new
    conversions to M4B, now use up to every CPU core but one (two on smaller
    servers) while they run, where they used one. Limiting the container's
    CPUs lowers this.
- **Add Split, Combine, and Organize for multi-Track audiobook Files (#1133)**
  - In libraries with **Organize file structure** on, MP3 audiobooks and
    audiobooks made of several files are renamed to `Title {Narrator} -
    01.mp3` and so on, and files in disc folders such as `CD1/` move up into
    the book folder, whose emptied disc folders are removed. This happens
    when a book or file is rescanned, its metadata is edited, or new files
    arrive in it, not on upgrade. Libraries with Organize off are left as
    they are.
- **Deliver MP3 and multi-Track Files with Shisho's metadata (#1128)**
  - The Docker image grows by about 110 MiB, because it now includes
    ffmpeg. Shisho uses it to write its metadata into MP3 audiobooks and to
    join audiobooks split across several M4B files. Nothing to do.
  - If you customized a Device's or your own Delivery Rules, the list
    gains "MP3 as MP3" at the end. MP3 audiobooks that are one file now
    reach that Device when nothing earlier in its list matches. Nothing to
    do. Remove the entry to keep MP3s off that Device.
- **Pad volume numbers to the series' width and sort titles by number value (#1129)**
  - Organized folder and file names on disk keep three digits, but a CBZ
    in no series whose title ends in a volume number, and a supplement or
    EPUB filed beside a CBZ, now pad that number too. The next organize may
    rename a few of them (`Saga v1/` to `Saga v001/`).

### Features
- Fill in uploaded Books with Identify or Automatic, with a review before adding them (#1223)
- Upload audiobooks (#1189)
- Correct what an Upload proposes, and add files to Books you already have (#1188)
- Upload ebooks and comics from the web app (#1186)
- Keep a Shisho app Device across sign-outs and reinstalls (#1185)
- Fill in a File from one plugin's result, and keep a File's identifiers in Identify (#1183)
- Reorder the Tracks of any audiobook File (#1181)
- Give every role a description (#1180)
- Run only the new plugin when enriching Books after an install (#1179)
- Show pace for each Read-through and session, to the hundredth (#1175)
- Hide reading progress in the Shisho app's reader footer (#1157)
- Pause and resume individual Downloads in the Shisho app (#1156)
- Pair undated Read-throughs in every import, and correct what an Audible import worked out (#1148)
- Show Audible's day-only sessions without a time in the app (#1146)
- Recommend plugins for files Shisho can't open (#1145)
- Add app protocol 2 and multi-Track listening to the Android app (#1144)
- Import listening history from Audible (#1141)
- Let admins have Shisho delete originals after converting (#1140)
- Server Addresses: probe each of an account's addresses and use the one that answers as its server (#1136)
- Convert audiobooks between MP3 and M4B (#1135)
- Add app protocol 2 and multi-Track listening to the iOS app (#1134)
- Add Split, Combine, and Organize for multi-Track audiobook Files (#1133)
- Let plugins read RAR archives and convert comics whose contents don't match their extension (#1131)
- Deliver MP3 and multi-Track Files with Shisho's metadata (#1128)
- Pad volume numbers to the series' width and sort titles by number value (#1129)
- Make audiobook Files of Tracks and add MP3 audiobooks (#1110)

### Bug Fixes
- Finish the Upload spec: consistent Track names and wording, split keeps play order (#1224)
- Allocate measured reading time across midnight using the actual page visits (#1193)
- Add the KOReader plugin's OPDS catalog on older KOReader, and from the menu (#1190)
- Scan PDFs that fail validation in parts Shisho doesn't read (#1191)
- Keep long values aligned across each mobile Reading Stats card (#1182)
- Stop the iOS reader flashing light when the app comes back in dark mode (#1178)
- Keep a swipe out of the iOS app from switching tabs (#1177)
- Wrap long Server Addresses evenly in the app's Account screen (#1176)
- Keep covers with Downloads in the Shisho app (#1174)
- Keep the reader's controls hidden on short scrolls in the iOS app (#1173)
- Keep KOReader syncs working when Bluetooth takes Wi-Fi, and stop sleep syncs freezing a Kobo (#1165)
- Stop the demo banner flashing before the login page (#1160)
- Show which providers searched when Identify finds no matches (#1159)
- Remove finished Books' Downloads wherever they were finished (#1158)
- Give each Server Address 5 seconds to answer, and use a less preferred one 2 seconds into the check (#1155)
- Delete the folders macOS leaves for deleted and stopped simulators in mise cleanup (#1150)
- Count Audible listening toward Last read, and close the Audible import spec's last gaps (#1153)
- Fix three leftovers from the CBR support rehearsal (#1152)
- Close the gaps left from multi-Track audiobooks (#1151)
- Fix what the CBR support rehearsal found (#1149)
- Keep a Book's title and author when an older File joins it (#1138)
- Keep cleared metadata fields out of generated downloads (#1137)

### Documentation
- Define Pocket readers and record offline reading history decisions (#1222)
- Record the ebook Annotations design in ADRs 0042 to 0045 (#1206)
- Say a Scan takes one enricher result in the data sources agent doc (#1184)
- Record how uploads from the web app will work (#1172)
- Record that imported sessions may know only their day (#1123)
- Record that CBRs are converted by a plugin and Shisho deletes originals (#1117)

### Testing
- Fix the flakes failing master's CI: Gradle plugin downloads, the Go caches' growth, and a converter timeout (#1154)
- Fix the flakes failing master's CI (#1124)

### CI/CD
- Release the Android app on Google Play from mise tasks (#1195)
- Limit local test builds and make coverage opt-in (#1142)
- Limit local Go concurrency and rerun focused checks before each push (#1139)
- Serialize local iOS signoffs and make hosted PR checks opt-in (#1132)
- Run iOS on GitHub, balance mobile tests and focus local checks (#1126)
- Add Notices to the release notes and leave out release commits (#1125)
- Add mise ios:changes to preview the iOS app's next What's New (#1109)

### Other
- Bump the minor-and-patch group across 1 directory with 9 updates (#1187)

## [0.14.2] - 2026-12-14

### Features
- Open Plugins on Discover when nothing is installed and keep Discover's order steady (#1108)

### Bug Fixes
- Change a Book's cover key when its File changes twice in one second (#1107)

## [0.14.1] - 2026-12-13

### Features
- Review each book's import entries together on one card (#1106)

### Testing
- Give flow scrolls room for a stall on each swipe (#1097)

### CI/CD
- Draft What's New by app area and name the server only when its minimum changes (#1098)
- Submit a chosen TestFlight build, stop TestFlight early on an approved version, and load the App Store key from .env (#1096)

## [0.14.0] - 2026-12-13

### Features
- Primary account in the iOS and Android apps (#1095)
- Show which files input converters skipped, and why (#1094)
- Finish History Import: remember choices across imports, pair with KOReader copies, choose per Read-through (#1093)
- Import To Read and shelves as Lists from a Goodreads or StoryGraph export (#1092)
- Download Currently Reading, To Read and Lists on cover menus, and reading and listening in heatmap tooltips (#1090)
- Bring the Android app in line with iOS, and remove accounts from either app (#1088)
- Import Read-throughs and Ratings from a Goodreads or StoryGraph export (#1086)
- Show skip back instead of skip forward in the app's mini player (#1083)

### Bug Fixes
- KOReader plugin checks for a newer place when woken right after its sleep sync (#1091)

### Testing
- Fix the Android Acknowledgements flow timing out on CI (#1087)
- Delete a worktree's iOS build in mise cleanup (#1085)
- Delete the temp folders and databases the app's unit tests make (#1084)

### CI/CD
- Upload the Android app to Google Play's internal test on master, as TestFlight does for iOS (#1082)

### Other
- Bump the minor-and-patch group across 1 directory with 7 updates (#1089)

## [0.13.0] - 2026-12-10

### Breaking Changes
- **Plugin SDK mock crypto and compress, direct installs from any HTTPS host, and Error objects from host APIs (#1052)**
  - Plugin host APIs throw `Error` objects instead of strings. The message
    is the same, starting with the API's name, except `shisho.config.get`
    and `getAll` (now `shisho.config.get: ...`), `shisho.html.querySelector`
    and `querySelectorAll` (now named instead of `shisho.html`), and
    `response.json()` (now `shisho.http.fetch: response.json(): ...`).
    Plugin code that checks `typeof e === "string"`, or compares `String(e)`
    to an exact message, must handle an `Error`: `e instanceof Error ?
    e.message : String(e)` works on every Shisho version. The official
    plugins and the plugins known to us already do this.

### Features
- Read comics and PDFs in the Android app, as the iOS app does (#1079)
- Show a dismissed KOReader copy's Read-throughs on Reading History (#1076)
- Suggest Books for Unlinked Read-throughs, with a count on Reading History (#1075)
- Extend the plugin API with load-time host APIs, converter deadlines and reasons, and PC1 (#1073)
- Keep a deleted Book's Read-throughs as Unlinked Read-throughs and link them with Change Book (#1072)
- Read EPUB, KePub, MOBI and AZW3 books in the Android app, and match the two apps (#1070)
- Have the server say what each Shisho app journal event made, so the app stops guessing (#1063)
- Add the reading record to the Shisho app for Android, and fix the offline reading record on both apps (#1060)
- Add Acknowledgements to the iOS app, and fail the build when either app ships something unacknowledged (#1057)
- Show an enricher's fields and a plugin's identifier types in the capability review (#1056)
- Plugin SDK mock crypto and compress, direct installs from any HTTPS host, and Error objects from host APIs (#1052)
- Bring the Android app's player to the iOS app's, and add Android Auto (#1053)
- Plugin HTTP to any public host, and plugin repositories on any HTTPS host (#1050)
- Add crypto, compression, and encoding host APIs for plugins (#1047)
- Remember and chain input converter conversions, run them from the watcher, and add targetTypes (#1044)
- Add listening and Downloads to the Shisho app for Android (#1035)
- Add the Shisho app for Android: sign in, browse, search, and accounts (#1033)

### Bug Fixes
- Keep Kobo markup when translating places in an EPUB that already carries it (#1080)
- Drop a converter's output of a type another converter already made from the file (#1078)
- Bring an Android reader page's accessibility tree up to date as it shows (#1077)
- Give each worktree its own Android emulator for QA, and remove replaced harness bases (#1074)
- Run the iOS unit tests in one time zone, and stop two reader flows flaking on a dropped input (#1062)
- Log each scan step line to the server once (#1061)
- Plugin and job follow-ups to plugin capabilities (#1058)
- Stop chapter dialogs flashing on Apply and explain chapters past the end of the file (#1051)
- Parse a coverless file once per rescan instead of twice (#1045)
- Turn down DRM-protected EPUB and PDF files like MOBI and KePub (#1043)
- Show every control in the Shisho app's full player on iPad (#1032)

### Documentation
- Drop the list of what the Android app can do from the Shisho App page (#1081)
- Note in ADRs 0020 and 0030 that the app ships without editing screens for now (#1049)
- Point to the Shisho app on the App Store (#1048)
- Record DRM detection for every File Type and plugin repositories on any HTTPS host (#1042)

### Testing
- Wait out a slow share sheet in the iOS download flow (#1054)

### CI/CD
- Release the Shisho app on the App Store from mise tasks (#1041)

### Other
- Upgrade Go to 1.26.11 everywhere (#1046)

## [0.12.0] - 2026-12-01

### Features
- Set a file's cover from a URL or the clipboard (#1028)

### Bug Fixes
- Retry dropped taps in the app flows, and finish an audiobook when playback ends at its last save (#1030)
- Open KOReader and Kobo places exactly in the Shisho app, and match percentages across readers (#1029)
- Store a person listed twice in Identify once, and show a failed re-search's error (#1027)
- Write covers next to the file and keep watching renamed folders (#1026)
- Clear the iOS build's warnings and notes (#1025)
- Show aliased names from Identify results as the entities they refer to (#1024)

### Documentation
- Cut implementation detail from the docs and tighten what belongs in them (#1031)

## [0.11.0] - 2026-12-01

### Features
- Pixel reader margins, iPad reader popovers and sheets, and fixes from iPad testing (#1021)
- Read born-digital PDFs' table of contents pages from their text layer and page labels (#1018)
- KOReader plugin syncs at every sleep and wake for reading on several devices (#1016)
- Make a CBZ or PDF's chapters from its table of contents page on the web (#1014)
- Turn Wi-Fi on for KOReader plugin syncs without KOReader's Turn on, and add a Sync now gesture (#1013)
- Places from another device reach the Shisho app promptly and in the right order (#1012)
- Browse and search publishers in the Shisho app, and find genres, tags, and publishers in the web's search (#1004)

### Bug Fixes
- Read EPUB elements written with a namespace prefix by their local name (#1023)
- Fix flaky CI: warm up the keyboard on fresh simulators, wait out search in Browse Books offline, and stop Go test plans flip-flopping (#1022)
- Carry Reading Positions at an image between KOReader and the Shisho reader as the image (#1020)
- Fix flaky CI: stale Go test timings, dropped taps in two iOS flows, and flows lost to a dead Maestro driver (#1017)
- Make the Shisho app's first sync fast and show its progress (#994)
- Confirm instant-save settings and ratings with a toast (#993)

### Documentation
- Add ADR 0030 and glossary terms for chapters from a Contents page (#1010)
- Add ADR 0029: a KOReader plugin setting that turns Wi-Fi on is the permission to turn it on (#1003)

### Testing
- Check the iOS app against the newest Shisho release in the signoff (#1011)

### CI/CD
- Build TestFlight uploads with Xcode 27 (#1000)
- Upload a TestFlight build when master changes the iOS app (#990)

### Other
- Bump @testing-library/jest-dom from 7.0.1 to 8.0.0 (#992)
- Bump the minor-and-patch group with 9 updates (#991)
- Bump the minor-and-patch group with 2 updates (#989)

## [0.10.0] - 2026-11-27

### Features
- Ready the Shisho app for its first release: avatars, To Read downloads, tag namespaces, and pre-release cleanup (#987)
- Manage your reading record offline in the Shisho app on iOS, with Reading Stats, a Calendar, and a Home tab (#985)
- Listen in the car with CarPlay, and make debug builds a separate Shisho Dev app (#981)
- Replace median days to finish with reading pace and words read (#977)
- Read comics and PDFs in the Shisho app on iOS (#978)
- Count the words in reflowable ebooks (#974)
- Download audiobooks and ebooks in the iOS app, and share a File out with current metadata (#973)
- Reader display settings, fonts, and in-book search on iOS (#971)
- Read an EPUB in the Shisho app on iOS (#968)
- Clear a file's saved position from the book and file pages (#964)
- The full audiobook player in the Shisho app on iOS, with Bookmarks that sync offline (#963)
- Self-host fonts, fix the Japanese font, and add Geist Mono on web and iOS (#959)
- Browse, search, and switch accounts offline in the Shisho app (#958)
- Listen to audiobooks in the Shisho app on iOS, and sync listening done offline (#957)
- Mark a Book as Reference for books you dip into (#956)
- Sign into the Shisho app on iOS and browse Books offline (#950)

### Bug Fixes
- Make plugin order settings fit and scroll on phones (#988)
- Stop the Shisho app crashing on iOS 26 when a Book's page shows its Rating (#986)
- Remove only the copy an open downloaded when it won't open in the iOS readers (#980)
- Count the Shisho app's comic and PDF pages as it saves them (#979)
- Go back to a tab's first screen on iOS 26 after a search, and require a shard timing for every flow (#975)
- Tell a server set up again apart from the one an app account was made on (#970)
- Read large ebooks a part at a time in the web reader (#960)
- Fix flaky tests and the reader and KOReader races behind them (#953)

### Documentation
- Require a capability for any app feature that needs something new from the server (#984)
- Add ADR 0028 and glossary entry for the Reference Reading Status (#955)
- List M4A and KePub on the docs homepage (#949)

### Testing
- Turn the fixed-layout book's pages one at a time, swiping again only while the page hasn't moved (#976)
- Stop the harness's simulators downloading iOS assets, and remove temp folders of killed runs (#969)
- Speed up the iOS checks: sign in without typing, poll the server, cached fixtures, and a simulator per worktree (#965)
- Make the iOS harness flows tolerate CI simulator stalls (#961)

### CI/CD
- Gate the iOS unit tests and flows on a local signoff, trim the suite to 13 flows, and run it in parallel (#972)
- Speed up the iOS flows on GitHub's runners and fix flaky flows (#966)

### Other
- Bump the minor-and-patch group with 9 updates (#952)
- Bump the minor-and-patch group with 5 updates (#951)

## [0.9.0] - 2026-11-19

### Breaking Changes
- **Scan, play, and download single-file M4A audiobooks as M4B (#891)**
  - Shisho now parses `.m4a` audiobooks itself, as M4B, and the set of
    extensions it parses itself can now grow in any release without counting
    as a breaking change. A plugin file parser that declares `m4a` is no
    longer used for those files; Shisho's own parser reads them, and each
    scan's job log names the plugin it skipped. A metadata enricher that
    lists `m4a` in `fileTypes` no longer matches them either: list `m4b`
    instead.
  - On the first scan after upgrading, every `.m4a` file Shisho already
    tracks becomes an audiobook File of its Book, keeping its ID, and its
    title, narrators, chapters, and cover are read from the file. Values a
    plugin parser or a sidecar already set keep taking priority. If a bonus
    track, such as an interview or a sample, should stay a supplement,
    demote it in **Edit File**, which clears its file metadata. With
    **Organize file structure during scans** on, the scan renames it like
    any audiobook, and demoting it does not restore the old name. A `.m4a`
    that is not a valid audio file shows a scan error until you demote or
    delete it. An audiobook split into several `.m4a` parts gets one
    audiobook File per part, as split `.m4b` audiobooks already do.
  - Input converters still run on `.m4a` files. If a plugin converted
    `.m4a` into `.m4b`, remove it, because both files now become audiobook
    Files of the Book. Delete the `.m4b` copies it made, or demote them in
    **Edit File**.

### Features
- Recommend metadata plugins on Discover, and finish the onboarding spec (#948)
- Warn when shared links are copied at localhost, and match the destructive badge (#946)
- Connect a device: a guided flow that waits for the device (#945)
- Search inside the web ebook reader, with back and forward (#944)
- Invite Links and Add User cleanup (#943)
- Setup: a guided first-run flow from the admin account to the first scan (#942)
- Web reader display settings, chapter marks, and book-styled footnotes (#940)
- Scan progress on the library page, and a library-wide Scan for new metadata (#939)
- Add Getting Started: a per-user list of first steps (#937)
- Reading Direction on Page-based Files (#936)
- Bookmarks and per-Book speed in the web audiobook player (#935)
- KOReader plugin and server agree on capabilities (#933)
- Explain every empty page and add a no-library-access state (#932)
- Show admins when a newer Shisho release is out (#895)
- KOReader onboarding: keep dismissed books' history, bulk reading status, clearer pairing (#894)
- Scan, play, and download single-file M4A audiobooks as M4B (#891)
- Warn before playback that ALAC audiobooks play only in Safari (#890)

### Bug Fixes
- Match usernames in any letter case, not only English letters (#947)
- Show heatmap day stats on tap, and long totals in days (#941)
- Recover browser tabs left open across an upgrade (#934)
- Stop KOReader Devices from listing audiobooks they can't open (#893)
- Show the plugin a job log line came from (#892)

### Documentation
- Add ADRs and glossary terms for the Shisho app (#931)
- Add Invite Link and Getting Started to the glossary (#903)
- Add ADRs for M4A support and growing built-in extensions (#888)

### Testing
- Keep the KOReader harness from running daily sync's timer early (#889)

### CI/CD
- Pin the demo authoring image to 0.8.0 (#884)

## [0.8.0] - 2026-11-14

### Breaking Changes
- **Remove Libraries Read from the built-in viewer role (#867)**
  - The built-in viewer role no longer has Libraries Read, so viewers no
    longer see Administration > Libraries or library folder paths. To keep
    them, grant Libraries Read to the viewer role in Administration > Users.

### Features
- KOReader plugin: several servers and unrecognized books (#882)
- Cap reading time per page in the web reader, as KOReader does (#881)
- KOReader plugin: send existing KOReader history on first sign-in (#880)
- KOReader plugin: status and Ratings both ways (#879)
- Keep the Public Demo current with a daily date shift (#878)
- KOReader plugin: reading time and positions sync, offline first (#874)
- Add the Reading Stats heatmap, month calendar, and session delete (#873)
- Add Reading Stats (#870)
- Add Server Stats admin page (#869)
- KOReader plugin: install, sign in, and self-update (#866)
- Keep Read-throughs when their Book is deleted, and add Reading History (#865)

### Bug Fixes
- Keep syncing KOReader reading after its statistics are reset (#883)
- Keep page reader swipes, settings, focus, and scroll steady while pages load (#872)
- Stop the web reader reopening books on tab return and quick reopen (#868)
- Remove Libraries Read from the built-in viewer role (#867)

### Documentation
- Add KOReader plugin glossary term and ADRs 0016 and 0017 (#863)
- Add Reading Stats and Server Stats glossary terms and ADR 0015 (#856)

### Testing
- Fix wall-clock flakes, check:quiet races, and test order dependence (#871)

### Other
- Bump jsdom from 30.1.3 to 31.0.0 (#877)
- Bump the minor-and-patch group with 9 updates (#876)
- Bump the minor-and-patch group with 5 updates (#875)

## [0.7.0] - 2026-11-10

### Features
- Share pkg/kepub's tokenizer and KePub markup checks with pkg/reflowable (#849)
- Kobo reading state syncs with Shisho (#848)
- Switch between KOReader and the web reader without losing your place (#847)
- KOReader syncs its own position, verified with a KOReader harness (#842)
- Currently Reading page and last read (#841)
- Comics, PDFs, and audiobooks resume where you left off (#840)
- Delete tags and genres that are still in use (#839)
- Ebook reader resumes where you left off and keeps Read-throughs current (#834)

### Bug Fixes
- Footer page buttons are announced backwards in right-to-left books (#844)
- Swipe to turn pages anywhere in the ebook, comic, and PDF readers (#838)
- Stop saying there are no lists right below To Read (#835)
- Add every tag typed before its search answers (#836)
- Keep the first combobox option highlighted so Enter picks it (#832)
- Stop offering the Favorites list template once you have a Favorites list (#831)
- Return to the previous page after deleting a book (#830)
- Keep gallery and list results on screen during background refetches (#829)
- Return a validation error instead of a 500 for a duplicate list name (#828)

### CI/CD
- Create the GitHub release after Docker images and npm package are published (#825)

### Other
- build(deps): bump the minor-and-patch group across 1 directory with 12 updates (#846)
- build(deps): bump the minor-and-patch group across 1 directory with 7 updates (#845)
- Stop other projects' golangci-lint runs failing ours (#837)

## [0.6.0] - 2026-10-30

### Features
- Find books by Reading Status and Rating (#824)
- Scrolled flow for webtoons in the CBZ and PDF reader (#823)
- To Read queue, replacing the To Be Read List template (#822)
- Collapse long tag and genre rows on the book page (#818)
- Track reading from the book page: Read-throughs, Reading Status, and Rating (#815)

### Bug Fixes
- Store library paths cleaned and keep scans safe across library path edge cases (#821)
- Credit each author once with all their roles in identify results (#820)
- Allow splitting a file into a new book when organize is off (#819)
- Refuse future reading dates on the server and use Tailwind v4 CSS variables (#817)
- Rank plugin search results by confidence in identify and scans (#816)
- Show the placeholder cover in the related panel (#814)

### Documentation
- Add reading tracking ADRs and glossary terms (#813)

## [0.5.0] - 2026-10-28

### Breaking Changes
- **KePub becomes a File Type, delivered as itself (#763)**
  - `.kepub.epub` and `.kepub` files are now the KePub File Type, and
    existing `.kepub.epub` Files are retyped on upgrade with no rescan. A
    user's or Device's customized Delivery Rules with no KePub rule stop
    delivering books whose only file is a KePub, and a Kobo on such a list
    removes those books at its next sync. Add a KePub rule (Preferences >
    Delivery Rules, or the Device's page) to keep them. Lists that follow
    Shisho's defaults or the Kobo preset need nothing.
  - Under the Kobo preset, a book with both an EPUB and a `.kepub.epub`
    now syncs only the KePub, so the copy made from the EPUB is removed from
    the Kobo at its next sync.
  - `.kepub` files an earlier version attached to a book as supplements
    stay supplements. Set **File Role** to **Main File** in the file's
    **Edit File** dialog to make one a KePub main File; new `.kepub` files
    import as main Files.
  - Plugins: metadata enricher search contexts report `fileType: "kepub"`
    for these files instead of `"epub"`. Enrichers that declare `epub` still
    run on them, but code that branches on the value sees the new one.
    `kepub` is now a reserved built-in extension, so a file parser that
    declared it is ignored for it.
  - API: `file_type` is `"kepub"` for these files, and the
    `file_types=epub` book filter no longer matches books whose only file is
    a KePub.
  - Every cached download is regenerated once on first request after
    upgrade, since cache fingerprints now include the File's own File Type.
- **Kobo sync follows a Kobo Device's Delivery Rules, and users see what each Device gets (#757)**
  - A book that synced to a Kobo as both an EPUB and a CBZ keeps only the
    entry its Device's rules select. Under the Kobo preset, its CBZ copy is
    removed from the Kobo at the next sync. Nothing else on the Kobo
    changes: existing books keep their ids, RevisionIds, and reading
    positions.
- **Devices get their own Delivery Rules in OPDS and the eReader browser (#755)**
  - The eReader browser no longer reads the User-Agent to decide what to
    offer; each Device's type and Delivery Rules do. An API key that had
    only eReader browser access became a **Browser** Device, so on a Kindle
    it now offers every File the rules deliver instead of only MOBI and
    AZW3. Open the Device under **Devices** and use **Change Type** to make
    it a **Kindle** Device; until then the Kindle shows a banner saying so.
  - Existing Kobo Devices follow the **Kobo preset**, so their eReader
    browser offers EPUB and CBZ as KePub and nothing else. Books with only a
    PDF, M4B, MOBI, or AZW3 no longer appear there. To get them back, choose
    **Custom** under the Device's **Delivery Rules** (a Kobo can receive
    EPUB and KePub), or switch to **My default**.
  - An eReader browser download delivered through a Conversion, such as
    EPUB as KePub, now returns an error when the Conversion fails, instead
    of sending the Original File. A File delivered as its own File Type
    still falls back to the original.
  - An old eReader browser `/file/<id>/kepub` link for a File that can't
    become KePub, such as a PDF, now returns an error instead of the
    Original File. Shisho no longer generates such links, so only old
    bookmarks are affected; open the book's page again to get a working
    link.
- **User default Delivery Rules drive the web UI and OPDS (#754)**
  - The per-library **Download Format Preference** setting (Original,
    KePub, Ask) is removed, along with the `download_format_preference`
    field of the library API. Each user's Delivery Rules under **User
    Settings > Delivery Rules** decide which File Type the download button
    sends. If a library used KePub, add rules delivering EPUB as KePub and
    CBZ as KePub. Otherwise downloads come in each File's own type.
  - OPDS catalog URLs no longer carry a File Type segment, and the KePub
    catalog is gone, with no redirects. `/opds/v1/{types}/...`,
    `/opds/v1/kepub/{types}/...`, and `/opds/download/{id}/kepub` return
  - Re-add the catalog in each reading app as
    `https://your-server/opds/v1/catalog`, and pick File Types with Delivery
    Rules.
  - OPDS now lists only what the signed-in user's Delivery Rules deliver.
    With the default rules, a book offers its EPUB, or else its earliest
    other ebook type in the order AZW3, MOBI, CBZ, PDF, plus its M4B. A book
    with an EPUB and a PDF no longer offers the PDF. To get a File Type
    back, reorder or edit the rules. The web app's **Download as** menu
    still offers every File Type.
  - An OPDS download delivered through a Conversion, such as EPUB as
    KePub, returns an error when the Conversion fails, instead of sending
    the Original File. A File delivered as its own File Type still falls
    back to the original.
- **Devices replace API keys for Kobo sync and the eReader browser (#753)**
  - Several Kobos that shared one API key with different scope URLs now
    share one scope, set by whichever Kobo syncs first after the upgrade.
    Add a Kobo Device for each of the others under **Devices**, choose its
    scope, and replace its `api_endpoint` with the new **Kobo sync URL**.
  - A Kobo's scope is now set on its Device page. The scope segment in an
    existing sync URL is read once, on the Kobo's first sync after upgrading
    (unless a scope is chosen in Shisho first), and ignored after that.
    Editing the scope in `api_endpoint` no longer changes what syncs.
  - Rolling back to an earlier release turns Devices back into API keys
    and keeps migrated URLs working, but a Kobo set up with a new
    `/kobo/<credential>` URL stops syncing until it is reconfigured.

### Features
- Finish Kindle Conversions: covers, whole comic pages, and kept reading positions (#788)
- Group tags into per-library namespaces (#783)
- Full EPUB to AZW3: links, fonts, guide, and large books (#782)
- EPUB-only books reach a Kindle: EPUB to AZW3 (#781)
- Every Kindle file reaches EPUB readers: KF7, HUFF/CDIC, and fonts (#779)
- Serve page thumbnails from the shared thumbnail cache (#778)
- Redesign the file page to match the book page (#777)
- Let a book or file go back to the automatic review state (#776)
- Kindle-only books reach EPUB readers: KF8 to EPUB (#775)
- Redesign the book page and the Share Link page (#772)
- Make download filenames consistent, sortable, and safe (#765)
- Add a KePub to EPUB Conversion (#764)
- KePub becomes a File Type, delivered as itself (#763)
- Show book covers on people, genre, tag, and publisher list entries (#761)
- Lay resource lists out in columns that fill the page (#760)
- Fill galleries edge to edge with whole pages of full rows (#759)
- Move Administration into the user menu and fold Security into Preferences (#758)
- Kobo sync follows a Kobo Device's Delivery Rules, and users see what each Device gets (#757)
- Devices get their own Delivery Rules in OPDS and the eReader browser (#755)
- User default Delivery Rules drive the web UI and OPDS (#754)
- Devices replace API keys for Kobo sync and the eReader browser (#753)
- Download any File as any File Type it can become, with CBZ to EPUB (#752)

### Bug Fixes
- Show filter pills for tags and genres outside the dropdown's first page (#780)
- Give the book page header and the narrow Related panel their own keys (#774)
- Filter the eReader browser by the File Type each book is delivered as (#767)
- Convert EPUB to KePub from tokens so other markup is kept as it was (#766)
- Count a person's authored books once per book, not once per role (#762)

### Other
- Refresh transitive npm dependencies to clear security alerts (#787)
- Bump qs from 6.16.0 to 6.16.1 (#786)
- Bump echo from 4.16.0 to 4.16.1 (#784)
- Bump the minor-and-patch group with 31 updates (#769)
- Bump vitest from 4.1.11 to 5.0.5 (#770)
- Bump mimetype, koanf, pdfcpu, and x/net (#768)
- Bump vite from 8.3.0 to 8.3.3 (#756)

## [0.4.0] - 2026-10-19

### Features
- Let users choose the default library the home page opens (#723)
- Add a page picker and thousands separators for large libraries (#720)
- Sort the books on series, person, genre, and tag pages (#719)
- Sort book genres and tags alphabetically (#717)
- Add sort options to the series, people, genre, tag, and publisher lists (#716)

### Bug Fixes
- Label OPDS download links and make KePub links downloadable in KOReader (#751)
- Show the File's name as the title on Kobo and in the in-app readers, through one shared helper (#750)
- Kobo downloads and covers work when Shisho is reached directly on a non-default port (#749)
- Make migration rollback safe on a database with rows (#748)
- Keep one copy on a Kobo when a synced file is moved, renamed, or rewritten (#747)
- Stop saying newer Kindle firmware refuses AZW3 downloads (#745)
- Group thousands in counts across the app and label merge dialog counts by entity (#722)
- Match sidecar genre and tag order to the UI and pin the EPUB OPF test's modified date (#718)

### Documentation
- Add Devices and Delivery Rules to the glossary and record ADRs 0011 and 0012 (#725)

### Other
- Bump the minor-and-patch group across 1 directory with 9 updates (#724)

## [0.3.1] - 2026-10-14

### Features
- Write CBZ chapters as folders so KOReader shows them (#715)

### Bug Fixes
- Open the page picker on the start page entered since it last opened (#713)
- Stop the log viewer's own requests from filling the server log (#712)

### Testing
- Fix race in TestCache_SourceChangedDuringCopy (#709)

### CI/CD
- Cut CI time with a migrated template test database and restructure CI jobs (#710)
- Pin demo authoring to v0.3.0 (#711)

## [0.3.0] - 2026-10-13

### Breaking Changes
- **Add per-cache size limits with a No limit option (#706)**
  - `download_cache_max_size_gb` (`DOWNLOAD_CACHE_MAX_SIZE_GB`) is
    removed. The download cache now defaults to a 5 GiB limit, set under
    **Settings > Cache > Downloads**. If you set a different value, save it
    there after upgrading; until then the server logs a warning while the
    old setting is still present.

### Features
- Speed up cover thumbnail generation within a memory budget (#708)
- Add per-cache size limits with a No limit option (#706)
- Add MOBI and AZW3 to the homepage and pin demo authoring to v0.2.0 (#703)
- Bound CBZ page memory and keep page tones and color (#702)

### Bug Fixes
- Let a book's oldest main file own its embedded book-level metadata (#705)
- Show images in AZW3 books converted from EPUB in the reader (#704)

### Other
- Bump bun to 1.3.0 (#700)
- Bump koanf, echo, go-pdfium, and pdfcpu (#698)
- Bump jdx/mise-action from 4 to 5 (#618)

## [0.2.0] - 2026-10-13

### Breaking Changes
- **Remove the plugin output generator hook (#688)**
  - The plugin `outputGenerator` hook is removed from the plugin contract.
    Plugins that declare `outputGenerator` in their manifest or export it
    from `main.js` still load, but the hook is ignored and never runs (it
    never ran before either). Plugin authors should remove it from their
    manifest and code. Its hook-order settings are deleted on upgrade.
- **Order CBZ pages naturally in every consumer (#645)**
  - CBZ pages are now counted in natural file name order (`page2.jpg` before `page10.jpg`), and macOS metadata (`._*` files and anything under `__MACOSX/`) is no longer counted as a page. Cover pages, chapter start pages and page counts recorded by earlier scans are not remapped, and a library scan skips files that have not changed on disk, so those old values stay as they are.
    - **Affected files:** CBZ files already in a library whose page or folder numbers are not zero-padded, or that contain `._` files or a `__MACOSX` folder.
    - **If you do nothing:** the reader shows pages in the correct order right away, and the cover image shown in the library does not change. But on affected files:
      - chapter links open the wrong pages
      - **Select page** highlights a page other than the cover
      - KePub downloads and the `ComicInfo.xml` cover index in CBZ downloads can use a different image than the cover Shisho shows
      - files that contained macOS metadata show a broken or blank image for their last pages
    - **To fix a file:** on the book page, open the file's actions menu and choose **Rescan file**.
      - **Scan for new metadata** corrects the page count and keeps manual edits, but leaves chapters unchanged.
      - **Refresh all metadata** also detects chapters again. It replaces chapters edited by hand, so edit those again afterward. It does not change the cover page.
      - To correct the cover page, open **Edit** on the file, choose **Select page**, and pick the cover again.
      - **Reset to file metadata** recomputes both the cover page and the chapters, but removes the file's manual edits and plugin metadata.
    - Reader pages cached on the server under the old order are no longer served. They stay on disk until the file's page cache is invalidated or an admin clears the cache.
- **Improve cover thumbnails with configurable lazy caching**
  - The web interface now stores generated cover thumbnails under the cache directory, with a 1 GiB default limit. Operators with a smaller disk budget should set Maximum size (GiB) under Settings > Cache after upgrading. Otherwise Shisho can retain up to 1 GiB of generated thumbnails. Set 0 to disable disk retention. Original cover files remain in the library.

### Features
- Stream KePub-from-CBZ downloads and make generated EPUBs pass epubcheck (#697)
- Write metadata into permission-restricted PDFs (#696)
- Stream EPUB and KePub-from-EPUB downloads (#694)
- Stream PDF downloads as an incremental update (#693)
- Stream CBZ downloads (#695)
- Stream M4B, MOBI, and AZW3 downloads (#692)
- Handle mid-stream Generated File failures and an unwritable download cache (#691)
- Remove the plugin output generator hook (#688)
- MOBI and AZW3 chapters, with edits written into downloads (#687)
- Stream Generated File downloads from the cache while they are built (#686)
- Browse and search lists over OPDS (#673)
- Serve MOBI and AZW3 over OPDS and to Kindles in the eReader browser (#670)
- Read MOBI and AZW3 in the web reader (#669)
- Download MOBI and AZW3 with current metadata (#668)
- Write EPUB chapter edits into downloads (#667)
- Import MOBI and AZW3 books in a library scan (#666)
- Type list query hooks with generated response envelopes (#647)
- Replace raw buttons with shared Button variants and ban them with ESLint (#646)
- Let several worktrees run the dev servers at once (#637)

### Bug Fixes
- Keep one history entry per search so back returns to the page you were on (#672)
- Show the docs site's mobile nav drawer (#671)
- Expose groups, toggle state, current page, validation errors, and search results to screen readers (#658)
- Name every form control and keyboard-reachable tooltip and enforce names with lint (#657)
- Make the library and list picker usable from the keyboard (#656)
- Name every icon-only and phone-hidden control and enforce it with lint (#650)
- Order CBZ pages naturally in every consumer (#645)
- Make resource, series, and list detail headers responsive (#644)
- Improve cover thumbnails with configurable lazy caching

### Documentation
- Add MOBI ADR, Reflowable glossary terms, and narrow the breaking-change rule (#655)
- Cut agent instructions to cross-cutting guidance and enforce mechanical rules with checks (#642)

### Testing
- Keep in-memory test databases alive when a canceled query drops a connection (#685)

### CI/CD
- Split any Go test package too large to finish well inside the timeout (#690)
- Keep nested bullets in breaking-change notes in the changelog (#649)

## [0.1.1] - 2026-10-05

### Bug Fixes
- Drop setuid, setgid, and sticky bits when extracting ZIP entries (#635)
- Store a size of 0 for empty files instead of failing on NOT NULL (#634)
- Remove supplements whose files are missing during a full scan (#633)
- Retry directory watches that fail because a file vanished mid-add (#632)
- Rewrite nested Books' paths when organizing renames a Book folder (#630)
- Create M4B downloads and plugin-written files with the right mode (#629)
- Apply SQLite pragmas on every connection, repair orphaned rows, and keep organized files and the database in step (#627)
- Create files with their mode instead of chmodding them after creation (#623)
- Preserve docs headline text clipping on Display P3 screens (#616)

### CI/CD
- Improve Docker cache reuse and verify images on both architectures

## [0.1.0] - 2026-10-01

### Breaking Changes
- **Make every config option behave as documented: validation, env list splitting, a working database_debug, and the test-mode key (#605)**
  - **Placeholder JWT secret.** The example placeholder `jwt_secret` now
    stops startup. Generate a new one with `openssl rand -hex 32`. Changing
    the secret logs everyone out.
  - **Invalid values stop startup.** Durations without a unit or under 1
    ms, `worker_processes` below 1, negative retry counts, and an enrichment
    threshold outside 0 to 1 now stop startup with an error naming the
    setting.
  - **Test routes need their own key.** Hosts that set the generic
    `ENVIRONMENT=test` no longer get the unauthenticated `/api/test` routes.
    Those routes now require `SHISHO_TEST_MODE`.
  - **Directory cleanup uses a fixed junk list.** Users with a custom
    `supplement_exclude_patterns` list now have dotfiles, `Thumbs.db` and
    `desktop.ini` removed along with emptied book directories. Cleanup uses
    a fixed junk list and never a user pattern.
  - **Old PDF page renders linger.** PDF pages rendered at old settings
    stay on disk until the PDF cache is cleared.
- **Converge API response shapes, status codes and error handling on the documented rules (#595)**
  - `/api/user/api-keys` responses now use snake_case keys: `user_id`,
    `created_at`, `updated_at`, `last_accessed_at`, `api_key_id`,
    `short_code`, `expires_at`. External callers that read the old camelCase
    names must update.

### Features
- Report every failed query through QueryError, catch silent merge and delete failures, and lint uncaught mutateAsync (#603)
- Build cover and download URLs through helpers, derive request error toasts once, and unify loading, read-only, and gallery-size handling (#599)
- Type every permission check through useCan, let query hooks own their gates, and quiet closed-dialog queries (#596)
- Converge API response shapes, status codes and error handling on the documented rules (#595)
- Deduplicate backend helpers, delete dead code, share test database setup, and index remaining foreign keys (#594)
- Gate every query hook on its route's permission and add a test that catches ungated or misgated hooks (#584)
- Align route permissions with the pages that call them and add a user-scoped libraries listing (#582)
- Finish Share Links: revoke while off, Kobo list-scope access, settings toasts (#568)
- Revoke and delete Share Links, count their use, and pause links whose creator lost access (#566)
- Create a Share Link and open it without an account (#560)
- Consistency pass: inject shared services, unify error construction, dedupe orphan cleanup, fix stale docs (#558)
- Index foreign key columns and make name lookups use the NOCASE indexes (#556)
- Prefactor Book Detail so its body renders from a supplied payload (#547)
- Add Sharing settings page and the shares permission (#545)
- Inject the books service into series and chapters routes and share the missing-file 404 check (#543)
- Allow bulk download with Books Read (#527)
- Hide mutating controls from users without write permission (#524)
- Extract the book detail file download control into one component (#512)

### Bug Fixes
- Serve every file through httputil.ServeFile: 500 on filesystem faults, headers only after the open, Go Range handling, and correct download types and names (#613)
- Keep plugin rows, files, runtimes, and hook tables consistent across install, update, reload, enable, and uninstall (#608) (#612)
- Escape metadata in the eReader HTML pages and stop StripTags reviving entity-encoded tags (#610)
- Make every config option behave as documented: validation, env list splitting, a working database_debug, and the test-mode key (#605)
- Stop mapping server faults to 4xx, share the repeated error messages, and settle the state-check status (#604)
- Use snake_case API key fields in the SecuritySettings permissions test fixture (#597)
- Require Books Read on OPDS and fail closed when a handler has no authenticated user (#593)
- Guard every resource merge against self, cross-library and inaccessible sources, dedupe shared rows, and reject Series and People rename collisions (#583)
- Reindex every FTS row a mutation touches through one ReindexAffected helper called after commit (#581)
- Limit Kobo download, cover and metadata to the sync scope, and check the API key owner on device routes (#580)
- Add a cache key to page image URLs and drop cached pages when a file changes (#574)
- Land roles without Libraries Read on a usable page, stop the language picker 403, and share one plugin service (#573)
- Swap EPUB 3 cover-image covers and write OPF creator and identifier attributes per EPUB version (#572)
- Reject invalid People merges, dedupe shared rows, reindex series on person changes, and clean up orphaned narrators on file delete (#571)
- Apply list visibility to the Kobo list sync scope (#570)
- Share Links QA follow-ups: preserve OPF attributes, clipboard fallback, and small UI drift (#561)
- Restore the files.library_id foreign key, make users.role_id RESTRICT, and fix the library_paths.library_id type (#557)
- Hide the closed mobile drawer's shadow and highlight one item on settings pages (#555)
- Return typed 404s from the page and file cover routes and share the series cover helper (#554)
- Recompute Reviewed after Publisher delete and refresh search after People merge and File delete (#553)
- Key FTS rows by entity id so per-entity deletes are rowid lookups (#546)
- Close the remaining Public Demo gaps (#542)
- Recompute Reviewed and refresh book search after deleting a Genre, Tag, or Person (#533)
- Send live log events only to users with Config Read (#532)
- Stop doubling "not found" in missing-file error messages (#531)
- Map non-JSON API error responses to ShishoAPIError (#526)
- Let non-admin roles read plugin identifier types and hook order (#525)
- Stamp a manual collection source when a Genre, Tag, Series, or Person is deleted (#521)
- Drop plugin chapters with a negative start page on scan (#520)
- Set timestamps on user, role, library path, and review job inserts (#516)
- Log dropped PDF covers and chapters, and give Scans a longer PDFium wait (#515)
- Stamp a manual empty Publisher on files when a Publisher is deleted (#514)
- Skip PDF bookmarks without a page instead of storing them as chapters at page -1 (#513)

### Documentation
- Correct device URL lifetime, jobs and plugin permissions, UI labels, and duplicated facts across the website docs (#598)
- Correct stale AGENTS.md statements, remove em-dashes, amend ADR 0004, and fold UserDirectoryEntry into UserRef (#592)
- Rename CLAUDE.md files to AGENTS.md (#569)
- Add Share Link glossary entries and ADR 0008 (#541)
- Link the demo button directly and remove the useDocPath hook (#511)

### Testing
- Share one plugin environment across the unsafe id cases so pkg/plugins fits the CI timeout (#614)
- Close the mutation lint bypasses and assert both states of every gated save button (#611)

### CI/CD
- Generate breaking-change notes from PR bodies in the changelog and release page, and replace deprecated mise task arguments (#615)

## [0.0.52] - 2026-09-25

### Features
- Refine the shelf icon and splash, add Patreon assets (#510)

### Bug Fixes
- Keep writing PDF keywords with pdfcpu 0.15 (#502)

### Documentation
- Add the Public Demo page, docs homepage button, and README link (#509)
- Pin the demo authoring image to 0.0.51 and explain CBZ covers (#505)

### CI/CD
- Add the Public Demo image, Fly.io config, and deploy workflow (#498)

### Other
- Bump the minor-and-patch group with 14 updates (#504)
- Upgrade Go to 1.26.8 everywhere (#501)
- Bump jsdom from 29.1.1 to 30.1.1 (#452)
- Bump Node to 24.21.0 everywhere (#499)
- Bump the minor-and-patch group with 27 updates (#500)
- Bump vitest from 4.1.10 to 4.1.11 (#470)


## [0.0.51] - 2026-09-24

### Features
- Keep Identifier collection and entry provenance consistent through Identify (#493)
- Track Series membership provenance through Identify and Scan (#491)
- Attribute Identify relationship collections by final value (#490)
- Serve embedded frontend from a single Go binary (#489)
- Add Demo Mode interface (#486)
- Attribute scalar Identify metadata by final value (#485)
- Add read-only Demo Mode and action error feedback (#481)

### Bug Fixes
- Close the Identify attribution gaps from the #448 review and make cover writes failure-safe (#497)
- Attribute each Scan identifier to the source that supplied it (#496)
- Unify Identify Cover provenance across file formats (#494)
- Flag unreadable files and accept M4B-branded audiobooks during scans (#482)
- Persist explicitly selected Identify clears (#453)
- Normalize Identify file Name source attribution (#450)
- Reorganize files after Identify path changes (#449)

### Documentation
- Define Demo Mode, Public Demo, and Demo Corpus (#480)
- Define Identify provenance terminology (#459)


## [0.0.50] - 2026-07-31

### Features
- Add omnibus ranges to plugin metadata (#414)
- Round-trip M4B omnibus ranges (#413)
- Round-trip CBZ omnibus ranges (#412)
- Add omnibus series range editing (#411)
- Add omnibus series ranges (#408)

### Bug Fixes
- Stream large M4B metadata rewrites (#425)
- Remove unnecessary gallery scrollbar (#421)
- Show file cover in audiobook player (#420)
- Regenerate favicons with transparent corners and full-bleed apple-touch-icon (#397)
- Prevent horizontal overflow on the book detail page on mobile (#399)

### Documentation
- Define public demo terminology (#444)
- Adopt Aurora documentation theme (#409)
- Define omnibus series range architecture (#407)

### Other
- Reorganize end-user documentation (#426)
- Bump the minor-and-patch group across 1 directory with 42 updates
- Bump the minor-and-patch group with 43 updates
- Bump the minor-and-patch group with 3 updates
- Bump @eslint/js from 9.39.4 to 9.39.5
- Bump @testing-library/jest-dom from 6.9.1 to 7.0.0
- Bump fast-xml-parser from 5.9.3 to 5.10.1
- Switch from claude to pi (#410)
- Bump the minor-and-patch group across 1 directory with 8 updates
- Bump the minor-and-patch group across 1 directory with 28 updates
- Bump actions/setup-node from 6 to 7
- Bump actions/setup-go from 6 to 7
- Bump actions/cache from 5 to 6
- Bump actions/checkout from 6 to 7


## [0.0.49] - 2026-06-25

### Bug Fixes
- Write edited M4B chapters to the QuickTime chapter track (#394)

### Testing
- Stub Audnexus HTTP transport to fix flaky service tests (#395)


## [0.0.48] - 2026-06-24

### Bug Fixes
- Patch M4B chunk offsets when moov is rewritten ahead of mdat (#393)


## [0.0.47] - 2026-06-11

### Features
- Resolve tygo type-boundary stragglers from the #341 audit (#387)
- Generate the plugin HTTP API surface from Go via tygo (#386)
- Handle unplayable xHE-AAC audiobooks gracefully in the M4B player (#385)
- Add persisted playback speed to the M4B player (#381)
- Close remaining tygo type-boundary gaps from the #341 audit (#380)
- Add chapter navigation to the M4B player (#379)
- Add in-app M4B audiobook player with basic playback (#378)
- Take settings and search response types end-to-end via tygo (#376)
- Take Lists response types end-to-end via tygo (#374)
- Take Jobs and logs response types end-to-end via tygo (#375)
- Take Users, Roles, Libraries response types end-to-end via tygo (#373)
- Take Books response types end-to-end via tygo (#372)
- Take Publishers response types end-to-end via tygo (#371)
- Take People response types end-to-end via tygo (#370)
- Take Series response types end-to-end via tygo (#369)
- Take Tags response types end-to-end via tygo (#368)
- Take Genres response types end-to-end via tygo and establish the convention (#365)
- Rename per-package validators.go files to types.go (#354)

### Bug Fixes
- Identify search cancels superseded requests so newest query wins (#377)
- Disable pdfcpu on-disk config to stop cross-process CI race (#367)
- Run e2e API via exec'd binary so Playwright can kill it (#356)

### Documentation
- Record plugin API surface decision in ADR 0004 and add Resync to glossary (#382)
- Add ADR 0004 for tygo-generated API types (#353)

### CI/CD
- Add per-attempt timeout and hang retry to e2e steps (#355)

### Other
- Bump the minor-and-patch group with 26 updates (#359)
- Bump the minor-and-patch group with 2 updates (#357)
- Bump nick-fields/retry from 3 to 4 (#358)
- Bump the minor-and-patch group with 4 updates (#340)
- Bump github.com/go-playground/validator/v10 from 10.30.2 to 10.30.3 in the minor-and-patch group (#339)


## [0.0.46] - 2026-05-30

### Features
- Add backend-computed cover_cache_key for immutable cover caching (#338)
- Add per-file preferred cover selection (#337)
- Remove primary file concept from backend and database (#335)
- Mention alias creation in merge dialogs (#332)
- Add file-type selection to batch download (#331)
- Remove primary-file metadata priority from OPDS entries (#330)
- Show all main files on eReader book download page (#329)
- Remove primary file concept from frontend (#328)
- Sync all Kobo-compatible files per book instead of just the primary (#327)
- Replace isPrimaryFile gate with source-priority check in identify review defaults (#326)
- Use newest file instead of primary file for sort coalesce queries (#325)
- Allow creating new parent publisher from edit dialog (#319)
- Make publisher name a clickable link in file detail views (#318)
- Consolidate useDebouncedSearch into useDebounce with immediate option (#313)
- Show author names instead of book title in file list subtitle (#280)
- Redesign publisher merge dialog with radio button selection (#279)

### Bug Fixes
- Add PDF to supplement-to-main-file promotion paths (#334)
- Hide ReviewPanel when file role is changed to supplement in edit dialog (#333)
- Fold pending alias input into save payload without requiring Enter (#321)
- Clean up orphaned file and book children when parent book row is missing (#317)
- Move alias auto-add-on-rename to frontend and fix SyncAliases duplicate conflict (#316)
- File type badges overflow instead of wrapping on book cards (#311)
- Invalidate publisher hierarchy cache on delete and merge mutations (#310)
- Mark migrations applied after success (#300)

### Documentation
- Add Preferred Cover term to domain glossary (#323)
- Add ADR 0003: remove primary file concept (#299)

### Testing
- Parallelize pkg/plugins tests to fix CI timeout flake (#276)

### Other
- Bump the minor-and-patch group across 1 directory with 9 updates (#312)
- Bump the minor-and-patch group with 4 updates (#307)
- Bump qs from 6.15.1 to 6.15.2 (#309)
- Fix #277: MetadataMergeDialog doesn't reset parent search state after merge (#304)
- Fix #285: Changing a publisher's parent leaves cached parent children stale (#305)
- Bump ws from 8.20.0 to 8.20.1 (#284)
- Bump webpack-dev-server from 5.2.3 to 5.2.4 (#282)


## [0.0.45] - 2026-05-17

### Features
- Widen resource list pages to max-w-4xl (#275)
- Publisher merge flow: "Set as child" option (#273)
- Publisher hierarchy: children list + counts (#272)
- Descendant-inclusive file filtering by publisher (#271)
- Publisher hierarchy: set parent + ancestor breadcrumbs (#270)
- Remove imprint concept and consolidate into unified publishers (#269)
- Add auto-hide viewer chrome and fix EPUB scroll mode (#258)

### Bug Fixes
- Render series number badge when series_number is 0 (#255)
- Invalidate detail-page list queries after metadata entity merges (#254)
- Prefer whole-numbered books for series cover over prequels (#251)

### Documentation
- Document publisher hierarchy and remove imprint references (#274)
- Unified publisher hierarchy — ADR and CONTEXT.md update (#266)

### Other
- Bump @babel/plugin-transform-modules-systemjs from 7.29.0 to 7.29.4 (#268)
- Bump fast-uri from 3.1.0 to 3.1.2 (#267)
- Bump the minor-and-patch group across 1 directory with 19 updates (#257)
- Bump the minor-and-patch group with 2 updates (#256)


## [0.0.44] - 2026-05-11

### Features
- Migrate PersonDetail to shared components (#249)
- Build FileListSection, migrate Publisher and Imprint detail pages (#245)
- Build ResourceDetail and BookGallerySection, migrate Genre and Tag detail pages (#244)
- Build ResourceList component and migrate all list pages (#243)
- Normalize list responses and add pagination to detail sub-endpoints (#242)
- Add FTS indexes for publishers/imprints and sidebar navigation (#230)

### Bug Fixes
- Truncate OPDS authors to first entry for KOReader (#250)
- Add Cache-Control headers to download/stream endpoints (#235)
- Include source file mtime/size in download cache fingerprint (#234)
- Reset to file metadata drops author from directory name (#231)

### Other
- Bump actions/setup-go from 5 to 6 (#247)
- Bump the minor-and-patch group with 5 updates (#246)


## [0.0.43] - 2026-05-04

### Features
- Display aliases on detail and list pages (#228)
- Add wktr config and remove unused task scripts (#227)
- Include aliases in FTS indexes and LIKE search (#224)
- Add alias management to MetadataEditDialog (#225)
- Auto-add old name as alias when renaming resources (#223)
- Merge transfers source name and aliases (#222)
- Scanner cache: pre-populate alias entries on first resolution (#221)
- Alias-aware FindOrCreate resolution (#219)
- Remove sandcastle integration (#216)
- Alias schema, model, and CRUD API (#213)

### Bug Fixes
- Use SQL-based FTS reindex in series merge/delete handlers (#226)
- Show book counts for genres/tags beyond first 50 alphabetically (#217)
- Fix Prettier formatting in CODING_STANDARDS.md (#215)
- Apply-all counter ignores Changed/All filter in identify review (#211)
- Replace native select with Radix UI Select in plugin config form (#197)

### Documentation
- Add domain glossary and alias storage ADR for resource aliases feature (#218)
- Document resource aliases across website docs (#212)
- Add agent skills configuration for issue tracker, triage, and domain docs (#196)
- Remove stale planning docs (#194)

### Testing
- Add alias workflow tests and fix rename+sync alias bug (#229)
- Fix flaky review-flag bulk-mark-reviewed test on Firefox (#193)

### CI/CD
- Fix consolidate test timings job losing artifacts (#220)


## [0.0.42] - 2026-05-03

### Features
- Standardize styling on semantic design tokens (#192)
- Mobile responsiveness: compact selection toolbar and pagination (#188)
- Replace DatePicker with plain-text date input site-wide (#189)
- Identify Phase 3: shared entity-search hooks and multi-series support (#186)
- Identify dialog redesign - per-field opt-in (Phase 2) (#178)
- Stop identify from clobbering file.Name with book.Title (#177)

### Bug Fixes
- Register HEAD on eReader download routes so HEAD-probing clients don't 405 (#191)
- Refresh plugin config and related caches on enable/disable (#184)
- Detect ASIN under Calibre's MOBI-ASIN/AMAZON scheme variants (#179)

### CI/CD
- Prune stale JUnit files in gotestsplit consolidator (#190)
- Separate read/write dirs in gotestsplit run (-junit-out flag) (#187)
- Fix gotestsplit JUnit cache merge race in consolidator (#185)

### Other
- Bump actions/upload-artifact from 4 to 7 (#182)
- Bump the minor-and-patch group with 14 updates (#183)
- Bump the minor-and-patch group with 2 updates (#180)
- Bump actions/download-artifact from 4 to 8 (#181)


## [0.0.41] - 2026-04-28

### Features
- Convert filter sheet genre/tags to combobox with shared chip (#175)
- Auto-classify supplement-named PDFs on scan (#168)
- Make author names clickable in gallery cards (#169)
- Add dev-only quick admin button on setup page (#170)
- Add Filter label to filter button (#167)

### Bug Fixes
- Hide identify cover picker when plugin cover_url is broken or still loading (#176)
- Write genres and tags to book sidecar (#174)
- Index series/persons/genres/tags after identify-apply, resync, and monitor batches (#173)
- Promote root-level files into book folder during organize (#171)

### CI/CD
- Timing-aware Go test sharding (gotestsplit + 12 shards) (#172)


## [0.0.40] - 2026-04-26

### Features
- Hard-delete series + close FTS leak in orphan cleanup (#166)
- Consolidate cover selection and serving into pkg/covers (#164)
- Bring identify review form to parity with edit forms (#158)
- Consolidate book actions into the ... menu (#161)
- Chapter filename parsing for CBZ files (#157)

### Bug Fixes
- Bake selected file identity into book cover ETag (#165)
- Clean up book_series rows when soft-deleting a series (#163)
- Accept HEAD on OPDS download routes (#159)
- Serve OPDS cover images from the OPDS group (#160)

### Other
- Coordinate concurrent mise check:quiet across worktrees (#162)
- Bump the minor-and-patch group with 12 updates (#149)
- Bump github.com/pdfcpu/pdfcpu from 0.11.1 to 0.12.0 in the minor-and-patch group (#148)


## [0.0.39] - 2026-04-25

### Features
- Per-file Reviewed flag with admin-configurable criteria (#156)
- Remove back button from reader UI (#155)
- Enforce file identifier type-uniqueness across the stack (#153)
- Per-user gallery cover size (#152)
- Cache successful Basic Auth results to speed up OPDS (#150)

### Bug Fixes
- Encode non-ASCII filenames in Content-Disposition per RFC 5987 (#151)

### Testing
- Pin mold dive requirement for slice-of-struct payloads (#154)


## [0.0.38] - 2026-04-24

### Features
- Cache management admin page (#146)
- Compare cover pages by number in identify review (#141)

### Bug Fixes
- Discard stale sidecars on rescan so replaced files re-extract metadata (#147)
- Trust upstream proxy X-Forwarded-Proto in Caddy (#145)
- Reset cover error flag so failed thumbnails can recover (#143)
- Use ETag for series cover revalidation (#144)
- Coerce library ID to string in setQueryData cache writes (#142)


## [0.0.37] - 2026-04-23

### Features
- Harden Kobo sync flow and bust device cover cache (#139)
- Split pkg/plugins/handler.go into per-operation files (#138)
- Surface plugin load errors in the UI (#137)
- Remove unused search query scaffolding types (#134)
- Replace cover URL cache-busting with HTTP revalidation (#132)
- Add delete library action to admin settings (#133)
- Sync file.Name on manual book title edit (#130)
- Add Extract Subtitle affordance to book edit forms (#131)

### Bug Fixes
- Sort CBZ pages naturally across all numeric runs in kepub (#140)
- Serve covers and persist metadata for root-level library files (#135)
- Skip placeholder data when accumulating directory picker entries (#136)


## [0.0.36] - 2026-04-22

### Bug Fixes
- Stub foliate pdf.js so vite build resolves (#129)


## [0.0.35] - 2026-04-22

### Features
- In-app EPUB reader (#128)
- Add shisho.yaml host API and scoped filePath access for enrichers (#127)


## [0.0.34] - 2026-04-22

### Features
- Sync file name with book title on identify, align scan/identify consistency (#126)
- Fix M4B title showing as 'Unknown' in audiobook players (#124)

### Bug Fixes
- Refresh plugin update availability on startup and repo sync, and surface updates on Discover (#125)


## [0.0.33] - 2026-04-21

### Features
- Fetch M4B chapters from Audible via Audnexus (#123)
- Remove in-app back buttons (#122)
- Unify admin and library sidebars and top nav (#121)
- Let plugin logos fill their rounded tile (#120)
- Paginate eReader AuthorBooks, SeriesBooks, and LibrarySearch (#116)
- Initialize ListIdentifierTypes slice with make for JSON safety (#113)
- Sort relative imports last via prettier (#111)

### Bug Fixes
- Select newest plugin update via semver comparison (#118)
- Show "Author not found" in eReader AuthorBooks 404 (#117)
- Library-scope RetrievePerson in eReader AuthorBooks (#114)

### Documentation
- Title-case Gallery Sort and reorder before Advanced (#112)

### Testing
- Backend test infra + E2E specs for plugin install/update/uninstall flows (#119)
- Cover PluginRow stopPropagation on action click (#115)


## [0.0.32] - 2026-04-20

### Features
- Plugin admin UI polish pass (#110)
- Add gallery sort with persisted library preferences (#108)
- Let plugins set cover_page for CBZ/PDF files (#107)
- Add server log viewer with in-memory ring buffer (#102)
- Switch Vite to plugin-react (#101)
- Collapse library filters into a single sheet/drawer button (#99)
- Display series number prominently and polish detail page navigation (#97)

### Bug Fixes
- Align sort default across surfaces and fix per-author pagination (#109)
- Release port 3689 promptly on server shutdown (#103)
- Stabilize flaky JS test runs (#100)
- Prefer existing cover in identify dialog when plugin cover is lower resolution (#98)
- Avoid misleading skipped enricher message in identify dialog (#96)

### Other
- Bump the minor-and-patch group with 8 updates (#106)
- Bump github.com/klippa-app/go-pdfium from 1.18.1 to 1.19.2 in the minor-and-patch group (#104)
- Bump actions/upload-pages-artifact from 4 to 5 (#105)


## [0.0.31] - 2026-04-14

### Features
- Surface plugin search errors in identify dialog (#94)

### Bug Fixes
- Clean up stale book folder after root-level organize (#95)


## [0.0.30] - 2026-04-13

### Features
- Normalize identifier values on write (#93)


## [0.0.29] - 2026-04-13

### Features
- Show author roles in identify dialog (#92)
- Add sha256 file hashing with move/rename detection (#91)
- Polish identify workflow UI (#88)

### Bug Fixes
- Trigger file organization after identify/apply metadata (#90)
- Make reset-to-file-metadata fully wipe non-file metadata (#89)
- Stop release script from dropping oldest commit per release (#87)


## [0.0.28] - 2026-04-11

### CI/CD
- Cache build:sdk mise task with sources/outputs (#86)
- Gate plugin-sdk and docs builds on PRs via mise tasks (#85)


## [0.0.27] - 2026-04-11

### Features
- Wire plugin hook context to vm.Interrupt() for real cancellation (#80)
- Add shisho.sleep() host API for plugin retry backoff (#78)
- Consolidate duplicate edit-mode render blocks in FileChaptersTab (#77)
- Write edited PDF chapters back as bookmarks on download (#69)
- Add language and abridged fields to files (#64)

### Bug Fixes
- Close several cover recovery and display gaps (#84)
- Clean up DB rows when a book directory is removed or renamed (#83)
- Preload supplements into scan cache to avoid UNIQUE rescans (#82)
- Use ResolveCoverDirForWrite in plugin persistMetadata cover write (#81)
- Prefer file.Name over book.Title for PDF info-dict Title (#76)
- Restore Docusaurus 3.10 build and gate it in CI (#74)
- Resolve cover path before deleting on file downgrade (#67)
- Restore PDF cover_page from sidecar on rescan (#68)
- Add language and abridged to plugin SDK MetadataField union (#66)
- Improve identify workflow for audiobooks and multi-file books (#63)
- Fix plugin identifier type conflicts between local and published plugins (#61)
- Surface plugin install errors in the UI (#60)
- Fix flaky check:quiet when subshell is killed before writing exit code (#59)

### Documentation
- Add metadata-field skill for cross-stack field changes (#65)

### CI/CD
- Shard Go tests across 5 parallel jobs with gotesplit (#75)
- Remove Docker ecosystem from Dependabot config (#58)

### Other
- Consolidate file cover path resolution via fileutils.ResolveCoverPath (#79)
- Bump the minor-and-patch group with 17 updates (#72)
- Bump the minor-and-patch group with 5 updates (#71)
- Bump pnpm/action-setup from 5 to 6 (#70)
- Bump vite from 8.0.3 to 8.0.5 (#62)
- Bump lucide-react from 0.563.0 to 1.7.0 (#51)
- Bump typescript from 5.6.3 to 5.9.3 (#50)
- Bump the minor-and-patch group across 1 directory with 12 updates (#47)
- Bump jsdom from 27.4.0 to 29.0.1 (#52)
- Bump vite from 7.3.1 to 8.0.3 (#49)
- Bump the minor-and-patch group across 1 directory with 9 updates (#48)


## [0.0.26] - 2026-04-05

### Features
- Show dynamic capabilities in plugin install dialog (#57)
- Add three-state plugin mode (Enabled / Manual Only / Disabled) (#56)
- Improve plugin settings order tab UX (#55)
- Enforce plugin minShishoVersion with UI compatibility indicators (#54)

### Documentation
- Refine README a bit (#53)

### CI/CD
- Add Dependabot configuration for automated dependency updates (#44)

### Other
- Bump lodash from 4.17.23 to 4.18.1 (#43)


## [0.0.25] - 2026-04-05

### Bug Fixes
- Resolve false "Changed" badges in identify workflow (#42)

### Other
- Bump golang.org/x/image from 0.35.0 to 0.38.0 (#41)


## [0.0.24] - 2026-03-31

### Features
- Change Docker container port from 8080 to 5173 (#40)
- Unified rescan dialog with skip-plugins mode (#39)
- Add enricher cover resolution gate and page-based format protection (#38)

### Bug Fixes
- Remove ajv override that broke docs build after workspace merge (#37)


## [0.0.23] - 2026-03-29

### CI/CD
- Add pnpm workspace config to fix plugin-sdk npm publish (#36)


## [0.0.22] - 2026-03-29

### Features
- Refine plugin system: type unification, HTML API, search context, confidence scores (#35)
- Add PDF cover page selection (#34)
- Refine identify workflow with cover, date, identifier, and UI improvements (#33)

### Bug Fixes
- Fix chapter leaks in DeleteFile/DeleteBook and misleading orphan cleanup logs (#31)

### CI/CD
- Upgrade GitHub Actions to Node.js 24 versions (#32)


## [0.0.21] - 2026-03-28

### Features
- Add in-app PDF viewer with server-side rendering (#27)
- Redesign docs homepage, darken app theme, use Tailwind font-logo class (#28)
- Replace sequential orphan cleanup with batch operations (#25)
- Add interactive identify apply with field-by-field review (#24)
- Migrate from Yarn to pnpm (#22)
- Add bulk download for selected books (#19)
- Improve identify search result row layout and readability (#20)

### Bug Fixes
- Validate and download cover URLs using plugin httpAccess domains (#18)
- Clean up cover and sidecar files when deleting last file in a book (#17)

### Documentation
- Add note about AI usage to README (#30)

### CI/CD
- Update task-start script to use mise instead of make (#29)
- Migrate from Make/Hivemind/concurrently to mise (#26)
- Move race detection to CI-only, speed up local test runs 8x (#23)
- Add concurrency limits to cancel redundant CI runs (#21)


## [0.0.20] - 2026-03-15

### Features
- Replace job status polling with Server-Sent Events (#15)
- Add configurable session duration (#16)
- Add richer search results with new fields, coverUrl, and passthrough pattern (#14)
- Add first-class PDF support with metadata extraction and cover generation (#12)
- Add filesystem watcher with debounced rescans (#11)

### Bug Fixes
- Fix date/time display: UTC for dates, local timezone for timestamps (#13)


## [0.0.19] - 2026-03-10

### Features
- Add plugin search and identify dialog with full metadata enrichment (#10)

### Documentation
- Remove outdated git workflow section from CLAUDE.md (#8)

### CI/CD
- Cache Playwright browsers in CI to speed up JS tests (#9)


## [0.0.18] - 2026-03-09

### Other
- Fix remaining Dependabot alerts in website dependencies (#7)
- Fix flakey E2E tests by isolating Vite cache per browser (#6)
- Fix Dependabot security alerts for npm dependencies (#5)
- Add manual Identify Book dialog (#4)
- Move skills to subdirectory CLAUDE.md files for automatic context loading
- Plugin System v2: UX and architecture revamp (#3)
- Optimize scan performance with mod-time change detection (#2)


## [0.0.17] - 2026-02-07

### Bug Fixes
- Allow plugin-defined identifier types and fix truncated selector


## [0.0.16] - 2026-02-07

### Features
- Give metadata enrichers priority over file-parsed metadata
- Log version on server startup

### Documentation
- Document enricher priority over file metadata
- Fix file parser fields table in plugin development docs


## [0.0.15] - 2026-02-07

### Documentation
- Fix homepage gap and update site config


## [0.0.14] - 2026-02-07

### Bug Fixes
- Exclude versions.json from Prettier checks


## [0.0.13] - 2026-02-07

### Bug Fixes
- Exclude versioned docs from Prettier checks


## [0.0.12] - 2026-02-07

### Features
- Add forced password reset flow for temporary passwords
- Add primary file system for books
- Add delete books and files functionality

### Bug Fixes
- Delete book when scan detects missing main file with only supplements remaining
- Prevent SQLite database lock errors with single connection
- Deduplicate author names in global search results
- Show correct placeholder cover for audiobooks in global search
- Use correct Docker tag format in release notes

### Documentation
- Add metadata, plugins, users, sidecar, and supplement documentation pages
- Add Kobo sync, eReader browser, and OPDS documentation pages
- Add lists documentation page
- Add Docusaurus documentation website
- Add agent config symlinks and Codex environment setup
- Add subagent skill routing instructions to CLAUDE.md
- Add skills routing and critical gotchas to CLAUDE.md

### Testing
- Suppress Radix UI act() warnings in FileEditDialog tests

### CI/CD
- Reuse CI workflow for release validation


## [0.0.11] - 2026-02-01

### Features
- Add create new list option to select mode toolbar
- Add unsaved changes warning to forms and dialogs
- Parallelize library scan with worker pool and entity caching
- Add ScrollRestoration to scroll to top on navigation
- Add URL utilities and wildcard domain matching to plugin system
- Use replace navigation after merge to avoid 404 on back
- Add numeric HTML entity decoding to description sanitizer
- Add job logging to scan worker functions
- Add cache busting to file cover thumbnails


## [0.0.10] - 2026-01-27

### Features
- Add per-field configuration for metadata enricher plugins
- Compute dev library path dynamically

### Documentation
- Update plugin skill with FFmpeg and shell API changes


## [0.0.9] - 2026-01-27

### Features
- Add FFmpeg probe/version APIs and shell.exec()

### Documentation
- Add plugin API design for FFmpeg enhancements and shell exec


## [0.0.8] - 2026-01-26

### Features
- Add audiobook codec detection for M4B files
- Add book merge/split functionality with file selection mode
- Strip HTML tags from book descriptions
- Add dynamic page titles to all pages
- Add e-reader image optimization to CBZ downloads
- Add keyboard navigation to global search

### Documentation
- Add book merge and split design


## [0.0.7] - 2026-01-25

### Features
- Restore desktop layout for book/file detail pages


## [0.0.6] - 2026-01-25

### Bug Fixes
- Book sidecar written to wrong location for root-level files with OrganizeFileStructure enabled
- Include public directory in Docker build for favicons


## [0.0.5] - 2026-01-25

### Bug Fixes
- Remove 'api' from gitignore
- Skip writing port file when tmp directory doesn't exist
- Increase startup timeout for slow storage (NAS devices)


## [0.0.4] - 2026-01-25

### Bug Fixes
- Reuse existing groups when PGID is already taken in Docker entrypoint


## [0.0.3] - 2026-01-25

### Bug Fixes
- Fix PUID/PGID handling and health check timeout in Docker entrypoint


## [0.0.2] - 2026-01-25

### Features
- Add mobile responsiveness across the application

### Bug Fixes
- Use correct table name 'persons' instead of 'people' in SQL queries

### Documentation
- Improve Docker Compose example in README


## [0.0.1] - 2026-01-25

### Features
- Add version tracking and release automation
- Fix UI/UX consistency across list pages and add cursor-pointer
- Add CBZ cover page selection
- Add editor role and improve permission enforcement
- Add bulk selection and list management improvements
- Add cross-library book lists with sharing
- Add chapters frontend and improve sidecar/download efficiency
- Add CBZ reader with page viewing and settings
- Add chapter parsing and storage for CBZ, M4B, and EPUB files
- Add autogenerate sort name UI with live preview
- Add Name field to files for custom titles
- Add favicon, splash image, and shelf icon to logo
- Add rescan metadata on every sync
- Add searchable author/narrator dropdowns
- Add cancel button to downloads
- Add print-mp4-atoms debug script
- Add subtitle parsing for EPUB and M4B formats
- Refresh books list when resync completes on home page
- Add supplementary files support
- Add placeholder covers for books without cover images
- Add file identifier support (ISBN, ASIN, GTIN)

### Bug Fixes
- Use pure bash for changelog insertion in release script
- Release script Bash 3.x compatibility and add dry-run option
- Display file covers in edit dialog when cover_mime_type is null
- Add unmount cleanup for Dialog pointer-events bug
- Prevent sharing lists with users who already have access
- Wait for API before starting Vite in dev
- Fix flaky make check due to test-results directory race
- Handle sort_order and default_sort when switching list ordering
- Merge root-level files with same title/author into single book
- Add cache-busting to cover image URLs

### Documentation
- Add comprehensive README for open-source release
- Create FUNDING.yml
- Add MIME type validation and FFmpeg API to plugin system design
- Resolve contradictions and flesh out plugin system design
- Resolve contradictions and flesh out plugin system design
- Resolve contradictions and flesh out plugin system design
- Add inputConverter hook to plugin system design
- Add plugin system design document
- Add design for CBZ cover page selection feature
- Add remove sidecar data source design
- Add autogenerate sort name design plan
- Add file name field design plan
- Add file UI redesign plan
- Add rescan metadata design
- Correct date for placeholder cover plans
- Add cancellable downloads design and context propagation guidance
- Add author/narrator searchable dropdown design
- Add placeholder covers design document
- Add supplementary files design document
- Add file identifiers design document
- Add resync button design document
- Add job logs design document
- Add metadata fields design
- Add metadata entity editing design
- Add worktree setup instructions to CLAUDE.md

### Testing
- Add retry for flaky tests in CI
- Run tygo before make check
- Add frontend testing infrastructure with Vitest and Playwright

### CI/CD
- Use native arm64 runners for Docker builds
- Upgrade Node.js from 22 to 24 LTS
- Remove author info from GoReleaser changelog
- Optimize Docker build and fix npm publish
- Add release automation with goreleaser and GitHub Actions
- Add GitHub Actions workflow and parallelize Go tests
- Add Playwright browser installation for E2E tests
- Add make install target and use in test-js job
- Update golangci-lint-action to v7 for v2.x support
- Add GitHub Actions workflow with parallel jobs

### Other
- Update Go and JS dependencies
- Add empty directory cleanup and remove canonical cover handling
- Redesign CBZ page picker with large preview and thumbnail strip
- Fix autogenerate sort name not working for persons/series
- Fix series books not refreshing after merge
- Fix chapter reorder not triggering from arrow buttons
- Fix duplicate books when person has multiple roles
- Reorganize Security Settings into separate eReader and Kobo sections
- Add complete plugin system with JavaScript runtime and per-library configuration
- Add wireless book sync for Kobo eReaders
- Pin Go tool versions by removing go get from install step
- Add login redirect to return users to intended destination
- Replace native date input with custom DatePicker component
- Add drag-and-drop reordering for authors, series, and narrators
- Move library navigation from header to collapsible sidebar
- Add Lists option to user dropdown menu
- Add ConfirmDialog component and remove drag handle icon
- Redesign library/list picker with consistent visual language
- Adjust popover padding for consistency
- Add Kobo sync design document
- Disable unnecessary claude plugins
- Restore sidecar data source priority above file metadata
- Add single book/file resync with unified scan architecture
- Add Lists feature design document
- Disable superpowers plugin
- Add file chapters frontend design document
- Add eReader browser support with API key authentication
- Add single book/file resync design document
- Add CBZ viewer design document
- Add eReader browser support design document
- Redesign file display on book detail page
- Remove DataSourceSidecar, unify file metadata priorities
- Add chapter parsing and storage design document
- Add defense-in-depth check to setup endpoint
- Add merge conflict resolution skill
- Ignore .auto-claude directory
- Clarify clean up for squash-merge-worktree skill
- Add Toasters to Login and Setup
- Add squash-merge-worktree skill
- Refine ./scripts/task-start
- Add frontmatter to Claude skills
- Add library-specific resync button to TopNav
- Add job logging system with UI viewer
- Refine skills and slim down CLAUDE.md
- Improve handling of long text in dialogs and page headers
- Add metadata entity editing feature
- Add description to books and URL/publisher/imprint/release_date to files
- Fix gitignore and add pkg/tags
- Support genres and tags for books
- Add Claude plugins
- Add task scripts
- Store page count
- Split fields by ; in addition to ,
- Add support for download kepubs
- Add generated file downloads
- Make downloads more efficient
- Add a loading spinner for file downloads
- Sort by series number when filtering by series
- Fix series dropdown
- Preserve all mp4 tags when generating a download
- Add generated file downloads
- Add epub file generation
- Parse out duration and bitrate
- Sync search input with query param
- Order jobs by create_at desc
- Handle enter press for global search
- Parse series from CBZs if there's a volume number
- Update indexes when nested resources are updated
- Fix series covers
- Implement sort name
- Organize non-root files too
- Don't let data get cleared out
- Fix organization ordering bug
- Add create default library to admin libraries page
- Fix retry logic
- Organize files during a scan
- Add retries for SQLITE_BUSY
- Implement scan job concurrency limit
- Simplify covers and add aspect ratio setting
- Add UI to edit books and files
- Implement global search
- Add ability to customize roles
- Refine navigation
- Fix empty directory bug
- Make light mode better and default to dark mode
- Fix narrator parsing from filename
- Update CONFIG_FILE references in Makefile
- Fix toSnakeCase for acronyms
- Make MP4 parsing more robust
- Handle bare volume numbers
- Implement user authentication
- Allow books to have multiple series
- Support parsing narrators
- Make authors and narrators more robust
- Add support for OPDS v1.2
- Fix empty title bugs
- Add typegen stage
- Make adding a library path easier
- Add Dockerfile
- Pull config from file and envs
- Add extension to cover file names
- Add support for sidecar metadata files
- Allow pre-existing cover images
- Update to v1.25.5
- Fix yarn build
- Refresh the UI
- Make series its own model
- Add test foundation and tests for scan worker
- Implement organize_file_structure
- Add library settings
- Handle root-level books better
- Add support for user config
- Add basic support for series
- Support root-level book files
- Add support for CBZ files
- Add pagination to the book gallery
- Add a book details page
- Add files for Claude
- Have canonical cover images for books
- Update IDs to ints instead of UUIDs
- Don't let a failing audiobook prevent parsing the rest of the files
- Clean up the book gallery UI
- Add foundation of scan worker for epub and mp4

