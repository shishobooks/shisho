import SwiftUI

/// A File's own page, as the web's: its cover, name, the Book it's from, its
/// narrators and facts, Listen, what edition it is, its chapters, and where
/// it sits on disk. It's all in the device's copy, so it works offline.
///
/// Left out from the web's page: the Book's other Files, a step back on the
/// Book page, and links out from identifiers, whose pages plugins define.
struct FileView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    let bookID: Int
    let fileID: Int

    @State private var book: BookDetail??
    @State private var chapters: [FileChapter]?
    @State private var listen: ListenProgress??
    @State private var tint: Color?
    @State private var scrolled = false
    @State private var download: DownloadRow??
    @State private var clearing: BookDetail.File?
    @State private var confirmingStop = false
    /// The chapter list's full height, which it's shown at up to
    /// chaptersMaxHeight.
    @State private var chaptersHeight: CGFloat = 0
    /// The web's bound on a File's chapter list.
    private static let chaptersMaxHeight: CGFloat = 460

    private var file: BookDetail.File? { (book ?? nil)?.files.first { $0.id == fileID } }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                ScrollTopMarker(space: "file")
                if let detail = book ?? nil, let file {
                    content(detail, file)
                } else if book != nil {
                    EmptyNotice(title: String(localized: "This File isn't in your Libraries anymore"), icon: .fileX)
                        .padding(.top, 80)
                }
            }
            .padding(.horizontal, 20)
            .padding(.bottom, 40)
            .frame(maxWidth: 680)
            .frame(maxWidth: .infinity)
        }
        .environment(\.openURL, OpenURLAction { url in
            if let id = LinkedText.bookID(url), let detail = book ?? nil, detail.summary.id == id {
                model.returnToBook(detail.summary)
                return .handled
            }
            guard let route = LinkedText.route(url) else { return .systemAction }
            model.push(route)
            return .handled
        })
        .refreshable { await model.refresh() }
        .miniPlayerClearance()
        .onScrolledDistanceChange(space: "file") { distance in
            let collapsed = distance > 200
            if collapsed != scrolled {
                withAnimation(.easeOut(duration: 0.2)) { scrolled = collapsed }
            }
        }
        .background(alignment: .top) { backdrop }
        .background(Theme.background)
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(scrolled ? .visible : .hidden, for: .navigationBar)
        .toolbar {
            ToolbarItem(placement: .principal) {
                Text(file?.label ?? "")
                    .font(.geist(.headline, weight: .semibold))
                    .lineLimit(1)
                    .opacity(scrolled ? 1 : 0)
                    .accessibilityHidden(!scrolled)
            }
            if let file, file.progress != nil || (listen ?? nil).map({ $0.seconds > 1 }) == true {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button { clearing = file } label: {
                            Label("Clear saved position", menuIcon: .rotateCcw)
                        }
                        .accessibilityIdentifier("file.clearPosition")
                    } label: {
                        Icon(.ellipsis, size: 20, relativeTo: nil)
                            .foregroundStyle(Theme.foreground)
                            .frame(minWidth: 44, minHeight: 44)
                    }
                    .accessibilityLabel(String(localized: "More"))
                    .accessibilityIdentifier("file.menu")
                }
            }
        }
        .clearPositionConfirmation($clearing)
        .observing(model.session?.store, id: bookID, into: $book) { [bookID] db in
            try CatalogStore.book(db, id: bookID)
        }
        .observing(model.session?.store, id: fileID, into: $chapters) { [fileID] db in
            try CatalogStore.fileChapters(db, fileID: fileID)
        }
        .observing(model.session?.store, id: fileID, into: $download) { [fileID] db in
            try CatalogStore.download(db, fileID: fileID)
        }
        .observing(model.session?.store, id: fileID, into: $listen) { [bookID, fileID, deviceID = model.session?.account.deviceID ?? ""] db in
            // Only an audiobook has a place to listen from.
            let type = try String.fetchOne(db, sql: "SELECT file_type FROM book_files WHERE id = ?", arguments: [fileID])
            guard let type, FileTypes.isAudiobook(type) else { return nil }
            return try CatalogStore.listenProgress(db, bookID: bookID, fileID: fileID, ownDeviceID: deviceID)
        }
    }

    /// The cover's color, washed from the top, as on the Book page.
    private var backdrop: some View {
        LinearGradient(
            stops: [
                .init(color: (tint ?? Theme.primary).opacity(tint == nil ? 0.08 : 0.42), location: 0),
                .init(color: (tint ?? Theme.primary).opacity(tint == nil ? 0.03 : 0.16), location: 0.55),
                .init(color: Theme.background.opacity(0), location: 1),
            ],
            startPoint: .top, endPoint: .bottom
        )
        .frame(height: 600)
        .ignoresSafeArea(edges: .top)
        .animation(.easeOut(duration: 0.5), value: tint)
        .accessibilityHidden(true)
    }

    private func content(_ book: BookDetail, _ file: BookDetail.File) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            hero(book, file)
            fileActions(file)
            if let progress = listen ?? nil {
                ListenCard(progress: progress, bookID: book.summary.id)
                    .modifier(NeedsConnection(available: model.canOpen(fileID: progress.fileID)))
                    .padding(.top, 22)
            }
            let edition = editionRows(file)
            if !edition.isEmpty {
                LabelRows(rows: edition)
                    .padding(.top, 24)
            }
            if CatalogStore.pageBasedTypes.contains(file.fileType), let pages = file.pageCount, pages > 0 {
                // Between the Book's other Files, which the web lists here,
                // and the chapters, as the web places it.
                FileSectionHeading(text: FileFacts.pages(pages))
                FilePageGrid(fileID: file.id, pageCount: pages, download: download)
            }
            chaptersSection(file)
            tracksSection(file)
            FileSectionHeading(text: String(localized: "On disk"))
            LabelRows(rows: diskRows(file))
                .accessibilityIdentifier("file.disk")
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func hero(_ book: BookDetail, _ file: BookDetail.File) -> some View {
        let supplement = file.fileRole == "supplement"
        // A supplement is the lesser File, so its picture is smaller, and an
        // audiobook's square cover is drawn a little narrower than a book's.
        let regular = sizeClass == .regular
        let audiobook = FileTypes.isAudiobook(file.fileType)
        let width: CGFloat = supplement ? 120 : audiobook ? (regular ? 240 : 190) : (regular ? 220 : 170)
        return VStack(spacing: 0) {
            CoverView(book: book.summary, file: CoverFile(id: file.id, fileType: file.fileType, coverVersion: file.coverVersion),
                      width: width, shadow: .large) { image in
                let average = await CoverTint.average(of: image)
                guard !Task.isCancelled else { return }
                tint = average?.color
            }
            .padding(.top, 8)

            Text(file.label)
                .font(.geist(size: 28, relativeTo: .title, weight: .bold))
                .tracking(-0.4)
                .multilineTextAlignment(.center)
                .padding(.top, 20)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("file.title")

            Text(fromLine(book, supplement: supplement))
                .font(.geist(.callout))
                .multilineTextAlignment(.center)
                .tint(Theme.foreground)
                .padding(.top, 8)
                .accessibilityIdentifier("file.from")

            if !file.narrators.isEmpty {
                Text(LinkedText.muted(String(localized: "Narrated by "))
                    + Byline.links(zip(file.narratorIDs, file.narrators).map { (Route.resource(.person, id: $0.0, name: $0.1), $0.1) }))
                    .font(.geist(.callout))
                    .multilineTextAlignment(.center)
                    .tint(Theme.foreground)
                    .padding(.top, 4)
                    .accessibilityIdentifier("file.narrators")
            }

            HStack(alignment: .center, spacing: 8) {
                FileTypeChip(fileType: file.fileType, outlined: true)
                Text(file.headerFacts.joined(separator: " · "))
                    .font(.geist(.footnote))
                    .foregroundStyle(Theme.mutedForeground)
                    .monospacedDigit()
            }
            .padding(.top, 10)
            .accessibilityElement(children: .combine)
        }
        .frame(maxWidth: .infinity)
    }

    /// "From <Book> by <authors>", or "Supplement to <Book>", as the web's
    /// File page says where it belongs.
    private func fromLine(_ book: BookDetail, supplement: Bool) -> AttributedString {
        var line = LinkedText.muted(supplement ? String(localized: "Supplement to ") : String(localized: "From "))
        line += LinkedText.bookLink(book.summary.title, id: book.summary.id)
        // Each author once by name, without roles, as the web's File page
        // names them.
        var seen = Set<Int>()
        let authors = book.authors.filter { seen.insert($0.personID).inserted }
        if !supplement, !authors.isEmpty {
            line += LinkedText.muted(String(localized: " by "))
                + Byline.links(authors.map { (Route.resource(.person, id: $0.personID, name: $0.name), $0.name) })
        }
        return line
    }

    // MARK: - Download and share

    /// Download, or where its Download stands, with Pause or Resume while
    /// it's on its way, and Share, which sends the File out with Shisho's
    /// current metadata.
    @ViewBuilder
    private func fileActions(_ file: BookDetail.File) -> some View {
        let support = FileSupport(fileType: file.fileType, requires: file.requires)
        let downloads = model.session?.downloads
        let status = downloads?.status(download ?? nil) ?? .notDownloaded
        // Stopping a replacement on its way removes the copy here too.
        let replacing = (download ?? nil)?.replacing == true
        // Side by side, or one over the other at accessibility text sizes
        // or when a label wouldn't fit on one line, as on a narrow screen.
        let layout = SideBySideOrStacked(stacked: dynamicTypeSize.isAccessibilitySize, spacing: 10)
        let onItsWay = switch status {
        case .waiting, .running, .paused: true
        default: false
        }
        VStack(spacing: 10) {
            layout {
                if onItsWay {
                    let paused = status.isPaused
                    Button {
                        if paused {
                            downloads?.resumeDownloads([file.id])
                        } else {
                            downloads?.pauseDownloads([file.id])
                        }
                    } label: {
                        Label(paused ? "Resume" : "Pause", icon: paused ? .download : .pause)
                    }
                    .buttonStyle(OutlineButtonStyle(role: nil))
                    .accessibilityLabel(paused ? String(localized: "Resume downloading \(file.label)") : String(localized: "Pause downloading \(file.label)"))
                    .accessibilityIdentifier(paused ? "file.resumeDownload" : "file.pauseDownload")
                }
                Group {
                    switch status {
                    case .notDownloaded, .failed:
                        Button { downloads?.download([file.id]) } label: {
                            Label(verbatim: support.downloadTitle, icon: .download)
                        }
                        .disabled(!support.isSupported)
                        .modifier(NeedsConnection(available: !support.needsConnection(online: model.connection == .online)))
                        .accessibilityLabel(support.downloadLabel(file.label))
                    case .waiting, .running, .paused:
                        // Short, as it shares the row with Pause and Share.
                        Button { confirmingStop = true } label: {
                            if replacing {
                                Label("Remove", icon: .trash)
                            } else {
                                Label("Stop", icon: .x)
                            }
                        }
                        .accessibilityLabel(replacing ? String(localized: "Remove the Download of \(file.label)")
                            : String(localized: "Stop downloading \(file.label)"))
                    case .downloaded:
                        Button(role: .destructive) { downloads?.remove([file.id]) } label: {
                            // Short, as it shares the row with Share; the line
                            // under them says it's downloaded.
                            Label("Remove", icon: .trash)
                        }
                        .accessibilityLabel(String(localized: "Remove the Download of \(file.label)"))
                    }
                }
                .buttonStyle(OutlineButtonStyle(role: status == .downloaded || replacing && status.isOnItsWay ? .destructive : nil))
                .accessibilityValue(DownloadWords.status(status) ?? "")
                .accessibilityIdentifier("file.download")
                if support.isSupported, model.session != nil {
                    ShareFileButton(fileID: file.id, label: file.label)
                        // The server makes the copy it shares.
                        .modifier(NeedsConnection(available: model.connection == .online))
                }
            }
            DownloadStatusLine(fileID: file.id, sizeBytes: file.sizeBytes, row: download ?? nil)
                .labelStyle(.titleAndIcon)
                .frame(maxWidth: .infinity, alignment: .center)
        }
        .confirmationDialog(replacing ? String(localized: "Remove this File's Download?") : String(localized: "Stop downloading this File?"),
                            isPresented: $confirmingStop, titleVisibility: .visible) {
            Button(role: .destructive) {
                // One that finished meanwhile has nothing to stop.
                if status.isOnItsWay { downloads?.remove([file.id]) }
            } label: {
                Text(replacing ? String(localized: "Remove Download") : String(localized: "Stop Download"))
            }
            .accessibilityIdentifier("file.download.stop")
        } message: {
            if replacing {
                Text("The copy on this device goes too, with what's downloaded of the new one.")
            } else {
                Text("What's downloaded so far is deleted.")
            }
        }
        // One that finished or failed meanwhile has nothing to stop.
        .onChange(of: status.isOnItsWay) { _, onItsWay in
            if !onItsWay { confirmingStop = false }
        }
        // The buttons' icons go above their titles at accessibility sizes.
        .labelStyle(ActionLabelStyle())
        .padding(.top, 20)
    }

    // MARK: - Chapters

    @ViewBuilder
    private func chaptersSection(_ file: BookDetail.File) -> some View {
        let chapters = chapters ?? []
        // A supplement rarely has chapters, so it shows them only when it does.
        if !(file.fileRole == "supplement" && chapters.isEmpty) {
            FileSectionHeading(text: chapters.isEmpty ? String(localized: "Chapters") : String(AttributedString(localized: "^[\(chapters.count) chapter](inflect: true)").characters))
            Group {
                if chapters.isEmpty {
                    Text("No chapters")
                        .font(.geist(.subheadline))
                        .foregroundStyle(Theme.mutedForeground)
                        .frame(maxWidth: .infinity, minHeight: 72)
                } else {
                    // As tall as the chapters up to a bound, as on the web,
                    // then scrolling within it: a long list would push the
                    // rest of the page far down. Lazy, since an EPUB can have
                    // thousands.
                    // Every start as wide as the last, so the play buttons
                    // and Tracks beside them line up.
                    let longest = chapters.compactMap(\.startSeconds).max() ?? 0
                    ScrollView {
                        LazyVStack(spacing: 0) {
                            ForEach(Array(chapters.enumerated()), id: \.element.id) { index, chapter in
                                if index > 0 {
                                    Divider().overlay(Theme.border)
                                }
                                ChapterRow(chapter: chapter, file: file, longest: longest)
                            }
                        }
                        .onGeometryChange(for: CGFloat.self, of: \.size.height) { chaptersHeight = $0 }
                    }
                    .frame(height: min(chaptersHeight, Self.chaptersMaxHeight))
                    .scrollBounceBehavior(.basedOnSize)
                    .accessibilityIdentifier("file.chapters.list")
                }
            }
            .cardStyle()
            .accessibilityIdentifier("file.chapters")
        }
    }

    // MARK: - Tracks

    /// The Tracks an audiobook File plays in order, as the web's Tracks
    /// section lists them: each one's place, path within the Book folder
    /// with its title tag beneath, and length. A File of one Track has
    /// nothing to list that On disk doesn't.
    @ViewBuilder
    private func tracksSection(_ file: BookDetail.File) -> some View {
        if FileTypes.isAudiobook(file.fileType), let heading = FileFacts.tracks(file.tracks.count) {
            FileSectionHeading(text: heading)
            // Lazy, since an audiobook can have hundreds.
            LazyVStack(spacing: 0) {
                ForEach(Array(file.tracks.sorted { $0.sortOrder < $1.sortOrder }.enumerated()), id: \.element.id) { index, track in
                    if index > 0 {
                        Divider().overlay(Theme.border)
                    }
                    TrackRow(place: index + 1, track: track)
                }
            }
            .cardStyle()
            .accessibilityIdentifier("file.tracks")
        }
    }

    // MARK: - Rows

    /// What edition the File is, as the web's File page lists it under its
    /// name: publisher, release date, language, Reading Direction, abridged,
    /// identifiers, and its URL.
    private func editionRows(_ file: BookDetail.File) -> [LabelRows.Row] {
        var rows: [LabelRows.Row] = []
        if let publisher = file.publisher {
            // To the Publisher's page, as the web links it.
            rows.append(.init(String(localized: "Publisher"), publisher,
                              route: file.publisherID.map { .resource(.publisher, id: $0, name: publisher) }, identifier: "file.publisher"))
        }
        if let released = file.releaseDate {
            // A release date is a day, read in UTC as the web reads it.
            var style = Date.FormatStyle(date: .abbreviated, time: .omitted)
            style.timeZone = TimeZone(identifier: "UTC") ?? .current
            rows.append(.init(String(localized: "Released"), released.formatted(style)))
        }
        if let language = file.language {
            rows.append(.init(String(localized: "Language"), Locale.current.localizedString(forIdentifier: language) ?? language))
        }
        // Left to right is how nearly every book runs, so only right to left
        // says something.
        if file.readingDirection == "rtl" {
            rows.append(.init(String(localized: "Reading Direction"), String(localized: "Right to left")))
        }
        // Audiobooks were often sold abridged, so one always says which.
        if FileTypes.isAudiobook(file.fileType) || file.abridged == true {
            rows.append(.init(String(localized: "Abridged"),
                              file.abridged.map { $0 ? String(localized: "Yes") : String(localized: "No") } ?? String(localized: "Unknown")))
        }
        for identifier in file.identifiers {
            rows.append(.init(IdentifierLabel.text(identifier.type), identifier.value, monospaced: true))
        }
        if let link = file.url {
            // Only a web page links; anything else is plain text.
            let web = FileFacts.webLink(link)
            rows.append(.init(String(localized: "URL"), web?.host()?.replacingOccurrences(of: "www.", with: "") ?? link, url: web))
        }
        return rows
    }

    /// Where the File sits and its format's technical facts, as the web's
    /// On disk section lists them.
    private func diskRows(_ file: BookDetail.File) -> [LabelRows.Row] {
        var rows: [LabelRows.Row] = [
            .init(String(localized: "Format"), FileTypes.label(file.fileType)),
            .init(String(localized: "Size"), FileFacts.size(file.sizeBytes)),
        ]
        if let pages = file.pageCount, pages > 0 { rows.append(.init(String(localized: "Pages"), FileFacts.pages(pages))) }
        if let seconds = file.durationSeconds, seconds > 0 { rows.append(.init(String(localized: "Duration"), FileFacts.duration(seconds))) }
        // Exact here, where the web gives it on hover.
        if let words = file.wordCount, words > 0 { rows.append(.init(String(localized: "Words"), FileFacts.exactWords(words))) }
        let tracks = FileFacts.tracks(file.tracks.count)
        if let tracks { rows.append(.init(String(localized: "Tracks"), tracks)) }
        if let codec = file.codec { rows.append(.init(String(localized: "Codec"), codec)) }
        if let bitrate = file.bitrate, bitrate > 0 { rows.append(.init(String(localized: "Bitrate"), FileFacts.bitrate(bitrate))) }
        if !file.filepath.isEmpty {
            // A File of Tracks has no one file to name; the Tracks section
            // lists them.
            if tracks == nil {
                rows.append(.init(String(localized: "File"), (file.filepath as NSString).lastPathComponent, monospaced: true))
            }
            rows.append(.init(String(localized: "Folder"), TrackList.folder(filepath: file.filepath, tracks: file.tracks),
                              monospaced: true, muted: true))
        }
        if let modified = file.modifiedAt {
            rows.append(.init(String(localized: "Modified"), modified.formatted(date: .abbreviated, time: .shortened)))
        }
        if let added = file.addedAt {
            rows.append(.init(String(localized: "Added"), added.formatted(date: .abbreviated, time: .shortened)))
        }
        return rows
    }
}

extension BookDetail.File {
    /// The File's label among its Book's Files, as the web's `fileLabel`.
    var label: String { displayName.isEmpty ? FileTypes.label(fileType) : displayName }

    /// The quiet line under the File's name on its page: Tracks, length,
    /// pages or words, the audio's codec and bitrate, and size, as the web's
    /// `fileHeaderFacts`.
    var headerFacts: [String] {
        var facts: [String] = []
        if let tracks = FileFacts.tracks(tracks.count) { facts.append(tracks) }
        if let seconds = durationSeconds, seconds > 0 { facts.append(FileFacts.duration(seconds)) }
        if let pages = pageCount, pages > 0 { facts.append(FileFacts.pages(pages)) }
        if let words = wordCount, words > 0 { facts.append(FileFacts.words(words)) }
        if let codec { facts.append(codec) }
        if let bitrate, bitrate > 0 { facts.append(FileFacts.bitrate(bitrate)) }
        facts.append(FileFacts.size(sizeBytes))
        return facts
    }
}

/// A section's quiet heading, as the web's File page heads its sections.
private struct FileSectionHeading: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.geist(.subheadline))
            .foregroundStyle(Theme.mutedForeground)
            .padding(.top, 32)
            .padding(.bottom, 10)
            .accessibilityAddTraits(.isHeader)
    }
}

/// Labels and their values side by side, as the web's `LabelGrid`, or the
/// label over its value at accessibility text sizes.
struct LabelRows: View {
    struct Row: Identifiable {
        let label: String
        let value: String
        var url: URL?
        /// A page in the app the value opens.
        var route: Route?
        var monospaced = false
        var muted = false
        var identifier: String?
        var id: String { label + value }

        init(_ label: String, _ value: String, url: URL? = nil, route: Route? = nil, monospaced: Bool = false, muted: Bool = false,
             identifier: String? = nil) {
            self.label = label
            self.value = value
            self.url = url
            self.route = route
            self.monospaced = monospaced
            self.muted = muted
            self.identifier = identifier
        }
    }

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    let rows: [Row]

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            let stacked = dynamicTypeSize.isAccessibilitySize
            let layout = stacked
                ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4))
                : AnyLayout(HStackLayout(alignment: .firstTextBaseline, spacing: 12))
            ForEach(rows) { row in
                layout {
                    // Capitals only on screen; VoiceOver reads the word.
                    Text(row.label.uppercased())
                        .accessibilityLabel(row.label)
                        .font(.geist(.caption, weight: .semibold))
                        .tracking(0.8)
                        .foregroundStyle(Theme.mutedForeground)
                        .frame(width: stacked ? nil : 104, alignment: .leading)
                        // A link's own label names it.
                        .accessibilityHidden(row.route != nil)
                    Group {
                        if let route = row.route {
                            NavigationLink(value: route) {
                                Text(row.value)
                                    .underline()
                                    .foregroundStyle(Theme.foreground)
                                    .multilineTextAlignment(.leading)
                                    .hitArea(height: 20)
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel(Text(verbatim: "\(row.label), \(row.value)"))
                            .accessibilityIdentifier(row.identifier ?? "file.link")
                        } else if let url = row.url {
                            Link(row.value, destination: url)
                                .underline()
                                .foregroundStyle(Theme.foreground)
                                .accessibilityIdentifier("file.url")
                        } else {
                            Text(row.value)
                                .foregroundStyle(row.muted ? Theme.mutedForeground : Theme.foreground)
                                .textSelection(.enabled)
                        }
                    }
                    .font(row.monospaced ? .geistMono(.subheadline) : .geist(.subheadline))
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                // A link stays its own element: combined, it would be a
                // button inside a button.
                .accessibilityElement(children: row.route == nil ? .combine : .contain)
            }
        }
    }
}

/// One of the File's chapters: an audiobook's plays from its start, and a
/// comic's or PDF's says which page it starts on. An EPUB's are indented
/// under the chapters they belong to.
private struct ChapterRow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    let chapter: FileChapter
    let file: BookDetail.File
    /// The latest start among the File's chapters, which sets how wide
    /// every start is written.
    let longest: Double

    var body: some View {
        if FileTypes.isAudiobook(file.fileType), FileSupport(fileType: file.fileType, requires: file.requires).isSupported,
           let start = chapter.startSeconds {
            let track = trackLabel(start)
            // The Track and start under the title at accessibility text
            // sizes, so the title keeps the row's width.
            let layout = dynamicTypeSize.isAccessibilitySize
                ? AnyLayout(VStackLayout(alignment: .leading, spacing: 6)) : AnyLayout(HStackLayout(alignment: .center, spacing: 10))
            Button { model.listen(fileID: file.id, from: start) } label: {
                layout {
                    title
                    // Its own line at accessibility sizes, so a long Track
                    // number doesn't push the start time onto two.
                    if let track {
                        Text(verbatim: track)
                            .font(.geist(.footnote))
                            .foregroundStyle(Theme.mutedForeground)
                            .fixedSize()
                    }
                    HStack(alignment: .center, spacing: 10) {
                        Icon(.play, size: 14, relativeTo: nil)
                            .foregroundStyle(Theme.mutedForeground)
                        Text(verbatim: TimeLabels.clock(start, asWideAs: longest))
                            .font(.geistMono(.footnote))
                            .foregroundStyle(Theme.mutedForeground)
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .frame(minHeight: 46)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(chapter.title)
            .accessibilityValue([track, TimeLabels.clock(start)].compactMap { $0 }.joined(separator: ", "))
            .accessibilityHint("Plays from this chapter")
            .accessibilityIdentifier("file.chapter")
        } else {
            HStack(alignment: .center, spacing: 10) {
                title
                if let page = chapter.startPage, file.fileType == "cbz" || file.fileType == "pdf" {
                    Text("Page \(page + 1)")
                        .font(.geist(.footnote))
                        .monospacedDigit()
                        .foregroundStyle(Theme.mutedForeground)
                }
            }
            .padding(.leading, 14 + CGFloat(min(chapter.depth, 6)) * 16)
            .padding(.trailing, 14)
            .padding(.vertical, 12)
            .frame(minHeight: 46)
            .accessibilityElement(children: .combine)
            // How deep it sits, which the indent shows on screen.
            .accessibilityValue(chapter.depth > 0 ? String(localized: "Level \(chapter.depth + 1)") : "")
            .accessibilityIdentifier("file.chapter")
        }
    }

    /// Which of several Tracks the chapter starts in, counted from 1, as
    /// the web's chapter rows say.
    private func trackLabel(_ start: Double) -> String? {
        guard file.tracks.count > 1 else { return nil }
        return String(localized: "Track \(TrackList.index(at: start, in: file.tracks) + 1)")
    }

    private var title: some View {
        Text(chapter.title)
            .font(.geist(.subheadline))
            .foregroundStyle(Theme.foreground)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// One of a File's Tracks, as the web's Tracks section lists it: its place,
/// its path within the Book folder with its title tag beneath, and its
/// length.
private struct TrackRow: View {
    let place: Int
    let track: AudioTrack

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            Text(verbatim: place.formatted())
                .font(.geist(.subheadline))
                .monospacedDigit()
                .foregroundStyle(Theme.mutedForeground)
                .frame(minWidth: 24, alignment: .trailing)
            VStack(alignment: .leading, spacing: 2) {
                // A catalog kept before the feed sent paths has none; its
                // title tag, if any, names it until the Book is sent again.
                if !track.relativePath.isEmpty {
                    Text(verbatim: track.relativePath)
                        .font(.geist(.subheadline))
                        .foregroundStyle(Theme.foreground)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                if let title = track.title, !title.isEmpty {
                    Text(verbatim: title)
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Text(verbatim: TimeLabels.clock(track.duration))
                .font(.geistMono(.footnote))
                .foregroundStyle(Theme.mutedForeground)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .frame(minHeight: 46)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(String(localized: "Track \(place)"))
        .accessibilityValue([track.relativePath, track.title, TimeLabels.clock(track.duration)]
            .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", "))
        .accessibilityIdentifier("file.track")
    }
}

/// Buttons side by side at equal widths while every label fits on one
/// line, else one over the other at full width, as on a narrow screen, or
/// always when stacked says so, as Android's File page does.
private struct SideBySideOrStacked: Layout {
    let stacked: Bool
    let spacing: CGFloat
    /// Room kept around a label, which the button style doesn't pad.
    private let inset: CGFloat = 16

    private func sideBySide(_ subviews: Subviews, width: CGFloat?) -> Bool {
        guard !stacked, let width, !subviews.isEmpty else { return !stacked && width == nil }
        let widest = (subviews.map { $0.sizeThatFits(.unspecified).width }.max() ?? 0) + inset
        return CGFloat(subviews.count) * widest + CGFloat(subviews.count - 1) * spacing <= width
    }

    private func each(_ subviews: Subviews, width: CGFloat) -> CGFloat {
        (width - CGFloat(subviews.count - 1) * spacing) / CGFloat(max(1, subviews.count))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        if sideBySide(subviews, width: proposal.width), let width = proposal.width {
            let each = each(subviews, width: width)
            let height = subviews.map { $0.sizeThatFits(ProposedViewSize(width: each, height: nil)).height }.max() ?? 0
            return CGSize(width: width, height: height)
        }
        if sideBySide(subviews, width: proposal.width) {
            // No width offered: as wide as the labels ask.
            let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
            return CGSize(width: sizes.reduce(0) { $0 + $1.width } + CGFloat(max(0, sizes.count - 1)) * spacing,
                          height: sizes.map(\.height).max() ?? 0)
        }
        let width = proposal.width ?? subviews.map { $0.sizeThatFits(.unspecified).width }.max() ?? 0
        let heights = subviews.map { $0.sizeThatFits(ProposedViewSize(width: width, height: nil)).height }
        return CGSize(width: width, height: heights.reduce(0, +) + CGFloat(max(0, heights.count - 1)) * spacing)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        if sideBySide(subviews, width: bounds.width) {
            let each = each(subviews, width: bounds.width)
            for (index, subview) in subviews.enumerated() {
                subview.place(at: CGPoint(x: bounds.minX + CGFloat(index) * (each + spacing), y: bounds.midY), anchor: .leading,
                              proposal: ProposedViewSize(width: each, height: bounds.height))
            }
        } else {
            var y = bounds.minY
            for subview in subviews {
                let proposal = ProposedViewSize(width: bounds.width, height: nil)
                subview.place(at: CGPoint(x: bounds.minX, y: y), proposal: proposal)
                y += subview.sizeThatFits(proposal).height + spacing
            }
        }
    }
}
