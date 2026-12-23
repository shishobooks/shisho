import SwiftUI

/// The controls every reader shares (ADR 0026: the chrome is written once):
/// the bar over the page, the way back to the Book, the opening and failure
/// states, and back and forward through jumps.

/// The bar over the page, in the app's look whatever the page's: a native
/// navigation bar with the web app's type and colors (variant E). Solid,
/// not a blur: a blur over the live pages costs every frame they or the
/// bars move.
struct ReaderTopBar<Title: View, Buttons: View>: View {
    /// The room each side of the title keeps for the buttons, so the title
    /// stays centered: the wider side, which doesn't grow with the text
    /// size.
    let sideRoom: CGFloat
    let close: () -> Void
    @ViewBuilder let title: () -> Title
    @ViewBuilder let buttons: () -> Buttons

    var body: some View {
        // Centered when the title fits between the buttons' room on both
        // sides; otherwise it takes all the room between them, a little off
        // center, as a navigation bar's title does, rather than cutting off.
        ViewThatFits(in: .horizontal) {
            ZStack {
                title()
                    .fixedSize(horizontal: true, vertical: false)
                    .padding(.horizontal, sideRoom)
                HStack(spacing: 0) {
                    ReaderCloseButton(close: close)
                    Spacer(minLength: 0)
                    buttons()
                }
            }
            HStack(spacing: 4) {
                ReaderCloseButton(close: close)
                title()
                    .frame(maxWidth: .infinity)
                buttons()
            }
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        // Past this the bar would cover the page; the buttons show large
        // on a long press instead.
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        // To the screen's edges in landscape, past the sides' safe areas,
        // which the buttons stay inside.
        .background(ReaderView.barBackground.ignoresSafeArea(edges: [.top, .horizontal]))
        .overlay(alignment: .bottom) { Theme.border.frame(height: 1).ignoresSafeArea(edges: .horizontal) }
    }
}

/// How the readout under the page shows progress, which a tap on it steps
/// through: pages left in the chapter, then in the book, then none. Both
/// readers keep it under the same keys, so the choice holds in either, for
/// every book on the device.
struct ReaderProgress: Equatable {
    /// Pages left count to the end of the book rather than the chapter. The
    /// ebook reader's bar counts by it too.
    var inBook = false
    /// The readout shows only the chapter, or the book. The bar still says
    /// where the reader is, since it's asked for.
    var hidden = false

    /// Named before progress could be hidden, so an earlier version's choice
    /// carries on.
    static let inBookKey = "reader.pagesLeftInBook"
    static let hiddenKey = "reader.progressHidden"

    /// What a tap on the readout shows next. Where there aren't two counts to
    /// choose between, scrolled or in a book with no chapters, it only hides
    /// progress and shows it again, and the count chosen is kept.
    func tapped(countsBoth: Bool) -> ReaderProgress {
        if hidden { return ReaderProgress(inBook: inBook && !countsBoth) }
        if countsBoth, !inBook { return ReaderProgress(inBook: true) }
        return ReaderProgress(inBook: inBook, hidden: true)
    }

    /// What the readout names: the chapter, or the book where there's none or
    /// it has no title. Nothing while the chapters are still being placed, so
    /// the book's title doesn't flash before the chapter's.
    static func title(chapter: String?, book: String, chaptersKnown: Bool = true) -> String? {
        guard chaptersKnown || chapter != nil else { return nil }
        return chapter.flatMap { $0.allSatisfy(\.isWhitespace) ? nil : $0 } ?? book
    }
}

/// Where the reader is, small under the page while the controls are
/// hidden: the chapter, or the book where there's none, which gives way
/// first so the counts always show, pages left, and how far through. A tap
/// changes the progress it shows.
struct ReaderReadoutButton: View {
    /// The chapter or the book, or nil while the chapter isn't known yet.
    let title: String?
    let percent: String
    let foreground: Color
    /// Pages left are known for the chapter and the book, so a tap can count
    /// either.
    let countsBoth: Bool
    let pagesLeft: (_ inBook: Bool) -> AttributedString?
    /// What VoiceOver says while progress shows.
    let place: (_ pagesLeft: AttributedString?) -> String
    @AppStorage(ReaderProgress.inBookKey) private var inBook = false
    @AppStorage(ReaderProgress.hiddenKey) private var hidden = false

    private var next: ReaderProgress {
        ReaderProgress(inBook: inBook, hidden: hidden).tapped(countsBoth: countsBoth)
    }

    private var hint: Text {
        if hidden { return Text("Shows progress") }
        return next.hidden ? Text("Hides progress") : Text("Counts pages left in the book")
    }

    var body: some View {
        let left = hidden ? nil : pagesLeft(inBook)
        let spoken = hidden ? title.map { Text($0) } ?? Text("Progress hidden") : Text(place(left))
        Button {
            let next = next
            inBook = next.inBook
            hidden = next.hidden
        } label: {
            HStack(spacing: 4) {
                if let title {
                    Text(title)
                        .lineLimit(1)
                    if !hidden { Text(verbatim: "·") }
                }
                if let left {
                    Text(left)
                        .lineLimit(1)
                        .layoutPriority(1)
                    Text(verbatim: "·")
                }
                if !hidden {
                    Text(percent)
                        .layoutPriority(1)
                }
            }
            .font(.geist(.caption2, weight: .medium))
            .monospacedDigit()
            .foregroundStyle(foreground.opacity(0.55))
            .padding(.horizontal, 24)
            .frame(maxWidth: .infinity, minHeight: 22)
            .hitArea(height: 22)
        }
        .buttonStyle(.plain)
        // As the bars are: past this the counts would be cut off, and the
        // readout would cover the page.
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        .accessibilityShowsLargeContentViewer { spoken }
        .accessibilityLabel(spoken)
        .accessibilityHint(hint)
        .accessibilityIdentifier("reader.progress")
    }
}

/// The chapter and the book over the page, or the book alone.
struct ReaderTitleText: View {
    let chapter: String?
    let book: String

    var body: some View {
        VStack(spacing: 1) {
            Text(chapter ?? book)
                .font(.geist(.subheadline, weight: .semibold))
                .foregroundStyle(Theme.foreground)
            if chapter != nil {
                Text(book)
                    .font(.geist(.caption2))
                    .foregroundStyle(Theme.mutedForeground)
            }
        }
        .lineLimit(1)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("reader.title")
    }
}

/// Back to the Book's page.
struct ReaderCloseButton: View {
    let close: () -> Void

    var body: some View {
        Button(action: close) {
            HStack(spacing: 2) {
                Icon(.chevronLeft, size: 24, relativeTo: .body)
                Text("Book")
                    .font(.geist(.subheadline, weight: .medium))
            }
            .foregroundStyle(Theme.primary)
            .frame(minWidth: 44, minHeight: 44, alignment: .leading)
            .padding(.leading, 6)
        }
        // Named as it shows, so Voice Control's "Tap Book" works.
        .accessibilityHint(Text("Closes the book"))
        .accessibilityInputLabels([Text("Book"), Text("Close")])
        .accessibilityShowsLargeContentViewer()
        .accessibilityIdentifier("reader.close")
    }
}

/// The book opening, or why it couldn't, over the page in the page's own
/// colors rather than the app's NoticeCard, which is drawn for the app's
/// background.
struct ReaderStatus: View {
    let phase: ReaderModel.Phase
    /// How far the book's download has got while it opens.
    let download: OpeningDownload
    let foreground: Color
    let retry: () -> Void

    var body: some View {
        switch phase {
        case .loading:
            VStack(spacing: 16) {
                ProgressView()
                    .controlSize(.large)
                    .tint(foreground)
                if let fraction = download.fraction {
                    VStack(spacing: 10) {
                        Text("Downloading…")
                            .font(.geist(.subheadline, weight: .medium))
                        ProgressView(value: fraction)
                            .tint(foreground)
                            .frame(width: 180)
                        Text(fraction, format: .percent.precision(.fractionLength(0)))
                            .font(.geist(.footnote))
                            .monospacedDigit()
                            .opacity(0.7)
                    }
                    .foregroundStyle(foreground)
                    .transition(.opacity)
                }
            }
            .animation(.easeOut(duration: 0.2), value: download.fraction == nil)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(download.fraction == nil ? Text("Opening the book") : Text("Downloading the book"))
            .accessibilityValue(download.fraction.map { Text($0, format: .percent.precision(.fractionLength(0))) } ?? Text(verbatim: ""))
            .accessibilityIdentifier("reader.loading")
        case .failed(let message):
            VStack(spacing: 14) {
                Icon(.triangleAlert, size: 30, relativeTo: .title)
                Text(message)
                    .font(.geist(.body))
                    .multilineTextAlignment(.center)
                Button(action: retry) {
                    Label("Try Again", icon: .rotateCcw)
                }
                .buttonStyle(OutlineButtonStyle())
                .frame(maxWidth: 200)
                .accessibilityIdentifier("reader.retry")
            }
            .foregroundStyle(foreground)
            .padding(32)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier("reader.error")
        case .reading:
            EmptyView()
        }
    }
}

/// How far a book's download has got while the reader opens it, from 0 to
/// 1, or nil while nothing is known, as when it's already on the device.
/// Its own object, so only the opening state redraws as it moves.
@MainActor
@Observable
final class OpeningDownload {
    private(set) var fraction: Double?
    /// Bumped on each open, so a report from an earlier one is ignored.
    @ObservationIgnored private var attempt = 0

    /// Forgets the last open's download, as Try Again does.
    func reset() {
        attempt += 1
        fraction = nil
    }

    /// Starts an open: the report to hand the download, which may be
    /// called from any thread.
    func start() -> @Sendable (Double) -> Void {
        reset()
        let current = attempt
        return { [weak self] fraction in
            Task { @MainActor in
                guard let self, self.attempt == current else { return }
                self.fraction = fraction
            }
        }
    }
}

/// Back or forward through jumps, either side of the bar under the page,
/// as the web reader has them: always there, and disabled when there's
/// nowhere to go, so they're where the reader looks after paging around a
/// jump.
struct ReaderHistoryButton: View {
    let icon: Lucide
    let label: LocalizedStringKey
    let enabled: Bool
    let identifier: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Icon(icon, size: 18)
                .frame(width: 36, height: 44)
                // 44 points wide to tap, a little into the scrubber's ends,
                // which only its handle moves.
                .contentShape(Rectangle().inset(by: -4))
        }
        .buttonStyle(.plain)
        .foregroundStyle(Theme.foreground.opacity(enabled ? 0.85 : 0.3))
        .disabled(!enabled)
        .accessibilityLabel(Text(label))
        .accessibilityShowsLargeContentViewer()
        .accessibilityIdentifier(identifier)
    }
}
