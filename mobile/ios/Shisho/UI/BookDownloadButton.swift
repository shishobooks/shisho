import SwiftUI

/// Downloads a whole Book from the top of its page, under Listen and Read:
/// its Files at once, supplements included, as a quiet outlined control
/// so it doesn't compete with them. It says how much it will download, fills while it
/// downloads and stops it when tapped, and once everything is here offers
/// removing it. A Book with nothing it can download shows nothing.
struct BookDownloadButton: View {
    @Environment(AppModel.self) private var model
    let bookID: Int
    /// The space above it, when it shows.
    var spacing: CGFloat = 10
    @State private var downloads: BookDownloads?
    @State private var confirmingStop = false
    @State private var confirmingRemove = false

    var body: some View {
        VStack(spacing: 0) {
            // Always something, even with nothing to show, so its
            // observation starts: an empty view never appears.
            Color.clear.frame(height: 0)
            if let downloads {
                // Progress is only read while something downloads, so the
                // page isn't redrawn for other Books' transfers.
                let phase = downloads.phase(progress: downloads.isDownloading ? model.session?.downloads.progress ?? [:] : [:],
                                            wait: model.session?.downloads.wait)
                if phase != .unavailable {
                    control(phase, stoppable: !downloads.cancellable.isEmpty)
                        .padding(.top, spacing)
                }
            }
        }
        .observing(model.session?.store, id: bookID, into: $downloads) { [bookID] db in
            try CatalogStore.bookDownloads(db, bookID: bookID)
        }
    }

    /// stoppable is false while only a replaced File's new copy is on its
    /// way: stopping it would leave the old copy, so there's nothing to stop.
    @ViewBuilder
    private func control(_ phase: BookDownloads.Phase, stoppable: Bool) -> some View {
        switch phase {
        case .unavailable:
            EmptyView()
        case .notDownloaded(let files, let bytes), .partlyDownloaded(let files, let bytes):
            let partly = if case .partlyDownloaded = phase { true } else { false }
            Button { model.session?.downloads.downloadBook(bookID) } label: {
                row(icon: .download, text: Self.downloadTitle(files: files, bytes: bytes, partly: partly))
            }
            .buttonStyle(SmallOutlineStyle())
            .accessibilityLabel(Self.downloadTitle(files: files, bytes: bytes, partly: partly))
            .accessibilityIdentifier("book.download")
            // Downloading needs the server, as listening and reading do.
            .modifier(NeedsConnection(available: model.connection == .online))
        case .downloading(let fraction, let bytes, let waiting):
            // Held, as for Wi-Fi, it says why rather than a percentage that
            // isn't moving.
            let waitWords = waiting.flatMap { DownloadWords.status(.waiting($0)) }
            stopControl(fraction: fraction, moving: true, stoppable: stoppable,
                        text: waitWords ?? DownloadWords.status(.running(fraction), sizeBytes: bytes) ?? String(localized: "Downloading"),
                        state: String(localized: "Downloading"),
                        value: waitWords ?? fraction.map { Self.howFar($0, bytes: bytes) } ?? String(localized: "Downloading"))
        case .paused(let fraction, let bytes):
            // The value says it's paused when the label, Stop, doesn't, as
            // on Android.
            let words = DownloadWords.status(.paused(fraction), sizeBytes: bytes) ?? String(localized: "Paused")
            stopControl(fraction: fraction, moving: false, stoppable: stoppable, text: words, state: String(localized: "Paused"),
                        value: stoppable ? words : fraction.map { Self.howFar($0, bytes: bytes) } ?? words)
        case .downloaded(_, let bytes):
            Button { confirmingRemove = true } label: {
                row(icon: .check, text: String(localized: "Downloaded · \(FileFacts.size(bytes))"))
            }
            .buttonStyle(SmallOutlineStyle())
            .accessibilityLabel(String(localized: "Downloaded, \(FileFacts.size(bytes))"))
            .accessibilityHint(String(localized: "Offers removing the Download"))
            .accessibilityIdentifier("book.download")
            .confirmationDialog(String(localized: "Remove this Book's Downloads from this device?"), isPresented: $confirmingRemove,
                                titleVisibility: .visible) {
                Button("Remove Download", role: .destructive) { model.session?.downloads.removeBook(bookID) }
                    .accessibilityIdentifier("book.download.remove")
            } message: {
                Text("It stays in your library, and you can download it again later.")
            }
        }
    }

    /// The Book on its way, or paused, which a tap offers stopping. state
    /// is its VoiceOver label when there's nothing to stop (`control`).
    private func stopControl(fraction: Double?, moving: Bool, stoppable: Bool, text: String, state: String, value: String) -> some View {
        Button { confirmingStop = true } label: {
            HStack(spacing: 8) {
                DownloadRing(fraction: fraction, moving: moving)
                Text(verbatim: text)
                    .monospacedDigit()
            }
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(SmallOutlineStyle())
        .allowsHitTesting(stoppable)
        .accessibilityLabel(stoppable ? String(localized: "Stop downloading this Book") : state)
        .accessibilityValue(value)
        .accessibilityIdentifier("book.download")
        // On the button, so where iOS shows it as a popover, it points at
        // the button.
        .confirmationDialog(String(localized: "Stop downloading this Book?"), isPresented: $confirmingStop, titleVisibility: .visible) {
            Button("Stop Download", role: .destructive) { model.session?.downloads.cancelBook(bookID) }
                .accessibilityIdentifier("book.download.stop")
        } message: {
            // Stopping deletes what's partway, so only Files already here
            // stay: a Book with none says nothing about it.
            if downloads?.hasDownloaded == true {
                Text("What's already downloaded stays on this device.")
            }
        }
    }

    /// How far a Book's Downloads have got, for VoiceOver: the percentage,
    /// of their size when it's known.
    private static func howFar(_ fraction: Double, bytes: Int) -> String {
        let percent = DownloadWords.percent(fraction)
        guard bytes > 0 else { return percent }
        return String(localized: "\(percent) of \(FileFacts.size(bytes))")
    }

    private func row(icon: Lucide, text: String) -> some View {
        HStack(spacing: 8) {
            Icon(icon, size: 15, relativeTo: .footnote)
                .accessibilityHidden(true)
            Text(verbatim: text)
                .monospacedDigit()
        }
        .frame(maxWidth: .infinity)
    }

    /// "Download all · 1.2 GB" for several Files, "Download · 412 MB" for
    /// one, and "Download the rest" once some are here.
    static func downloadTitle(files: Int, bytes: Int, partly: Bool) -> String {
        let size = FileFacts.size(bytes)
        if partly { return String(localized: "Download the rest · \(size)") }
        return files > 1 ? String(localized: "Download all · \(size)") : String(localized: "Download · \(size)")
    }
}

// MARK: - Press-and-hold menus

/// A Book's Download items for its press-and-hold menu, in a grid or on a
/// shelf: Download its Files, Pause, Resume and Stop Download while they're
/// on their way, and Remove Download once something is here. downloads is the Book's
/// entry from `CatalogStore.booksDownloads`, nil when it has none. Put it
/// inside a `.contextMenu`, or use `.bookMenu(book:downloads:)`.
struct BookDownloadMenu: View {
    @Environment(AppModel.self) private var model
    let book: BookSummary
    let downloads: BookDownloads?

    var body: some View {
        // A Book with no Downloads at all can download when it has a File of
        // a type this version knows.
        let items = BookDownloads.menu(downloads, canDownload: FileSupport.canDownloadBook(fileTypes: book.fileTypes))
        ForEach(items, id: \.self) { item in
            switch item {
            case .pause:
                Button { model.session?.downloads.pauseDownloads(downloads?.pausable ?? []) } label: {
                    Label("Pause Download", menuIcon: .pause)
                }
                .accessibilityIdentifier("book.menu.pauseDownload")
            case .resume:
                Button { model.session?.downloads.resumeDownloads(downloads?.resumable ?? []) } label: {
                    Label("Resume Download", menuIcon: .download)
                }
                .accessibilityIdentifier("book.menu.resumeDownload")
            case .cancel:
                Button { model.session?.downloads.cancelBook(book.id) } label: {
                    Label("Stop Download", menuIcon: .x)
                }
                .accessibilityIdentifier("book.menu.cancelDownload")
            case .download:
                Button { model.session?.downloads.downloadBook(book.id) } label: {
                    Label("Download", menuIcon: .download)
                }
                .disabled(model.connection != .online)
                .accessibilityIdentifier("book.menu.download")
            case .remove:
                Button(role: .destructive) { model.session?.downloads.removeBook(book.id) } label: {
                    Label("Remove Download", menuIcon: .trash)
                }
                .accessibilityIdentifier("book.menu.removeDownload")
            }
        }
    }
}

extension View {
    /// Adds a Book cover's press-and-hold menu: its To Read and Lists items,
    /// then its Download items.
    func bookMenu(book: BookSummary, downloads: BookDownloads?) -> some View {
        modifier(BookMenu(book: book, downloads: downloads))
    }
}

/// A Book cover's press-and-hold menu, with the Add to List sheet its item
/// opens: the one around the covers (`addToListHost()`), or the cover's
/// own.
private struct BookMenu: ViewModifier {
    @Environment(\.addToList) private var addToList
    let book: BookSummary
    let downloads: BookDownloads?
    @State private var addingToList = false

    func body(content: Content) -> some View {
        content
            .contextMenu {
                BookListsMenu(book: book) {
                    if let addToList { addToList.open(book) } else { addingToList = true }
                }
                Divider()
                BookDownloadMenu(book: book, downloads: downloads)
            }
            .sheet(isPresented: $addingToList) {
                AddToListSheet(bookID: book.id, title: book.title)
            }
    }
}

extension EnvironmentValues {
    /// Opens the Add to List sheet of the view around a grid's covers.
    @Entry var addToList: AddToListOpener?
}

/// Opens the Add to List sheet of an `addToListHost()`.
struct AddToListOpener: Equatable {
    let open: (BookSummary) -> Void

    /// The host's, for as long as it shows: it sets the host's state.
    static func == (lhs: AddToListOpener, rhs: AddToListOpener) -> Bool { true }
}

extension View {
    /// Holds the Add to List sheet its covers' menus open, so the sheet
    /// stays when its Book leaves them, as it does on a List's page when
    /// the user takes it off that List. A host further out holds it
    /// instead, for a page whose grid goes away with its last Book.
    func addToListHost() -> some View {
        modifier(AddToListHost())
    }
}

private struct AddToListHost: ViewModifier {
    @Environment(\.addToList) private var outer
    @State private var book: BookSummary?

    func body(content: Content) -> some View {
        if outer != nil {
            content
        } else {
            content
                .environment(\.addToList, AddToListOpener { book = $0 })
                .sheet(item: $book) { AddToListSheet(bookID: $0.id, title: $0.title) }
        }
    }
}

/// One File's Download items for its press-and-hold menu, as its Download
/// button offers them.
struct FileDownloadMenu: View {
    @Environment(AppModel.self) private var model
    let fileID: Int
    let support: FileSupport
    let row: DownloadRow?

    var body: some View {
        let downloads = model.session?.downloads
        let status = downloads?.status(row) ?? .notDownloaded
        switch status {
        case .notDownloaded, .failed:
            if support.isSupported {
                Button { downloads?.download([fileID]) } label: {
                    Label("Download", menuIcon: .download)
                }
                .disabled(!support.canDownload(online: model.connection == .online))
                .accessibilityIdentifier("file.menu.download.\(fileID)")
            }
        case .waiting, .running, .paused:
            let paused = status.isPaused
            Button {
                if paused {
                    downloads?.resumeDownloads([fileID])
                } else {
                    downloads?.pauseDownloads([fileID])
                }
            } label: {
                Label(paused ? "Resume Download" : "Pause Download", menuIcon: paused ? .download : .pause)
            }
            .accessibilityIdentifier(paused ? "file.menu.resumeDownload.\(fileID)" : "file.menu.pauseDownload.\(fileID)")
            // A replaced File's new copy comes with its old one still here:
            // stopping it means removing both, so say so.
            if row?.replacing == true {
                Button(role: .destructive) { downloads?.remove([fileID]) } label: {
                    Label("Remove Download", menuIcon: .trash)
                }
                .accessibilityIdentifier("file.menu.removeDownload.\(fileID)")
            } else {
                Button { downloads?.remove([fileID]) } label: {
                    Label("Stop Download", menuIcon: .x)
                }
                .accessibilityIdentifier("file.menu.cancelDownload.\(fileID)")
            }
        case .downloaded:
            Button(role: .destructive) { downloads?.remove([fileID]) } label: {
                Label("Remove Download", menuIcon: .trash)
            }
            .accessibilityIdentifier("file.menu.removeDownload.\(fileID)")
        }
    }
}

// MARK: - A cell's mark

/// A Book cell's Download mark at its cover's bottom right: a ring filling
/// while any of its Files is on its way, then the downloaded mark.
/// downloaded is what the cell was told; downloads, when given, adds the
/// ring. Only a cell downloading reads the transfers' progress, so the
/// rest of a grid isn't redrawn as bytes arrive.
struct BookDownloadMark: View {
    @Environment(AppModel.self) private var model
    let downloads: BookDownloads?
    var downloaded = false

    var body: some View {
        if let downloads, downloads.isDownloading {
            // Paused, it stays still.
            let fraction = downloads.fraction(progress: model.session?.downloads.progress ?? [:])
            CoverDownloadProgress(fraction: downloads.isPaused ? fraction ?? 0 : fraction)
                .accessibilityIdentifier("book.downloading")
        } else if downloaded || downloads?.hasDownloaded == true {
            CoverDownloadBadge()
                .accessibilityIdentifier("book.downloaded")
        }
    }
}

/// A Book cell's VoiceOver label, with where its Downloads stand after it:
/// "Downloading, 40%", or "Downloaded". A modifier, so a percent changing
/// redraws only the label, not the cell.
struct BookDownloadLabel: ViewModifier {
    @Environment(AppModel.self) private var model
    let label: String
    let downloads: BookDownloads?
    var downloaded = false

    func body(content: Content) -> some View {
        content.accessibilityLabel(text)
    }

    private var text: String {
        let words: String?
        if let downloads, downloads.isDownloading {
            words = downloads.words(progress: model.session?.downloads.progress ?? [:])
        } else if downloaded || downloads?.hasDownloaded == true {
            words = String(localized: "Downloaded")
        } else {
            words = nil
        }
        return [label, words].compactMap(\.self).joined(separator: ", ")
    }
}
