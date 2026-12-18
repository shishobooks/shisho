import SwiftUI

/// A cover from the cover cache, fading in once loaded: a Book's, as the
/// Library shows it, or one File's own. A Book with no cover gets one drawn
/// from its title, so the grid never shows a blank.
struct CoverView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.displayScale) private var displayScale
    let book: BookSummary
    /// The File whose own cover to show, shaped by its File Type; its Book's
    /// cover stands in when it has none.
    var file: CoverFile?
    let width: CGFloat
    /// Shown on its own rather than among others, as on the Book's page: the
    /// shape it takes then (`ownAspectRatio`), instead of the Library's.
    var ownAspectRatio: CGFloat?
    var shadow: CoverShadow = .small
    /// Called with the cover once it shows. It runs in the view's task, so
    /// it's cancelled when the cover changes or the view goes away.
    var onImage: ((UIImage) async -> Void)?

    @State private var image: UIImage?
    @State private var loaded = false

    enum CoverShadow {
        case small, large
    }

    /// Square for an audiobook's cover, as the web app's grid decides: by the
    /// Library's setting, and in its fallback modes by which kinds of File
    /// the Book has.
    private var aspectRatio: CGFloat {
        if let file {
            return FileTypes.isAudiobook(file.fileType) ? 1 : 2.0 / 3.0
        }
        return ownAspectRatio ?? CoverView.aspectRatio(of: book)
    }

    /// Whose cover shows, and its version.
    private var source: (owner: CoverCache.Owner, version: String) {
        if let file, !file.coverVersion.isEmpty {
            return (.file(file.id), file.coverVersion)
        }
        return (.book(book.id), book.coverVersion)
    }

    /// The width over the height of book's cover.
    nonisolated static func aspectRatio(of book: BookSummary) -> CGFloat {
        let hasAudiobook = book.fileTypes.contains(where: FileTypes.isAudiobook)
        let hasEbook = book.fileTypes.contains { !FileTypes.isAudiobook($0) && FileTypes.isKnown($0) }
        let square = switch book.coverAspectRatio {
        case "audiobook": true
        case "audiobook_fallback_book": hasAudiobook
        case "book_fallback_audiobook": !hasEbook && hasAudiobook
        default: false
        }
        return square ? 1 : 2.0 / 3.0
    }

    /// The width over the height of a Book's cover on its own, as its page
    /// shows it, from its main Files: the shape of the File the server takes
    /// the cover from, picked by the Library's setting among those with a
    /// cover, or with none, of the kind that would give one. As the web's
    /// book page shapes it (`getOwnCoverShape` in app/utils/coverSelection.ts).
    nonisolated static func ownAspectRatio(coverAspectRatio: String, files: [CoverSource]) -> CGFloat {
        let isEbook = { (type: String) in !FileTypes.isAudiobook(type) && FileTypes.isKnown(type) }
        let ebookCover = files.contains { $0.hasCover && isEbook($0.fileType) }
        let audiobookCover = files.contains { $0.hasCover && FileTypes.isAudiobook($0.fileType) }
        let hasEbook = files.contains { isEbook($0.fileType) }
        let hasAudiobook = files.contains { FileTypes.isAudiobook($0.fileType) }
        let square = switch coverAspectRatio {
        case "audiobook", "audiobook_fallback_book":
            audiobookCover || (!ebookCover && hasAudiobook)
        default:
            !ebookCover && (audiobookCover || (!hasEbook && hasAudiobook))
        }
        return square ? 1 : 2.0 / 3.0
    }

    private var size: Int {
        CoverCache.pixelSize(forWidth: width, scale: displayScale)
    }

    var body: some View {
        ZStack {
            if let image {
                Image(uiImage: image)
                    .resizable()
                    .scaledToFill()
                    .transition(.opacity)
            } else if loaded || source.version.isEmpty {
                DrawnCover(title: book.title, authors: book.authors, width: width)
            } else {
                Theme.muted
            }
        }
        .frame(width: width, height: width / aspectRatio)
        .clipShape(RoundedRectangle(cornerRadius: Theme.radius, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.radius, style: .continuous).strokeBorder(Theme.border))
        .shadow(color: .black.opacity(shadow == .large ? 0.22 : 0.08), radius: shadow == .large ? 18 : 3, y: shadow == .large ? 12 : 1)
        .accessibilityHidden(true)
        .task(id: "\(source.owner)-\(source.version)-\(size)") {
            guard let covers = model.session?.covers else { return }
            let (owner, version) = source
            if let cached = covers.memoryImage(owner, version: version, size: size) {
                image = cached
            } else {
                let fetched = await covers.image(owner, version: version, size: size)
                // A cover replaced meanwhile is its replacement's to show.
                guard !Task.isCancelled else { return }
                withAnimation(.easeOut(duration: 0.25)) {
                    image = fetched
                    loaded = true
                }
            }
            if let image { await onImage?(image) }
        }
    }
}

/// A main File of a Book, for the shape of the Book's own cover.
struct CoverSource: Equatable, Sendable {
    let fileType: String
    let hasCover: Bool
}

/// A File whose own cover a CoverView shows.
struct CoverFile: Hashable, Sendable {
    let id: Int
    let fileType: String
    let coverVersion: String
}

/// A cover for a Book that has none: its title and authors on a quiet
/// tint of the primary color.
private struct DrawnCover: View {
    let title: String
    let authors: String
    let width: CGFloat

    var body: some View {
        ZStack(alignment: .bottomLeading) {
            LinearGradient(colors: [Theme.primary.opacity(0.18), Theme.primary.opacity(0.32)], startPoint: .top, endPoint: .bottom)
                .background(Theme.card)
            Image("LogoMark")
                .resizable()
                .renderingMode(.template)
                .foregroundStyle(Theme.primary.opacity(0.35))
                .frame(width: width * 0.32, height: width * 0.32)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
                .padding(width * 0.08)
            VStack(alignment: .leading, spacing: 4) {
                Text(title)
                    .font(.geist(size: max(11, width * 0.11), relativeTo: .caption, weight: .bold))
                    .foregroundStyle(Theme.foreground)
                    .lineLimit(4)
                if !authors.isEmpty {
                    Text(authors)
                        .font(.geist(size: max(9, width * 0.075), relativeTo: .caption2))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(2)
                }
            }
            .padding(width * 0.09)
        }
    }
}

extension CoverTint.RGB {
    /// The tint as a color to wash a screen with.
    var color: Color {
        Color(red: red, green: green, blue: blue)
    }
}
