import UIKit
import WebKit

/// Serves the reader's pages over one origin: its own script and the web
/// reader's vendored foliate-js from the app bundle, and the book from the
/// device (ADR 0026).
@MainActor
final class ReaderSchemeHandler: NSObject, WKURLSchemeHandler {
    nonisolated static let scheme = "shisho-reader"
    /// The origin every page and the files it loads share.
    nonisolated static let appURL = "\(scheme)://app"
    /// The page every WebView loads.
    static let pageURL = URL(string: "\(scheme)://app/ReaderWeb/reader.html")!
    /// Where the page fetches the book from.
    static let bookURL = "\(scheme)://app/book"

    /// The book's file on the device.
    var bookFile: URL? {
        didSet { book = nil }
    }
    /// The book, mapped rather than read: a page asks for a part at a time,
    /// and only the parts it asks for come into memory.
    private var book: Data?
    /// Book requests answered off the main thread and not stopped yet: a
    /// task WebKit stopped mustn't be answered.
    private var pending: Set<ObjectIdentifier> = []
    /// A range at least this big is copied off the main thread, as a
    /// photo cookbook's images are: copying it faults in megabytes.
    private static let copiedOffMain = 256 * 1024

    func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
        guard let url = task.request.url else { return }
        if url.path == "/book" {
            serveBook(task, url: url)
            return
        }
        // A font imported from Files, by id (ImportedFontStore.url).
        if url.pathComponents.count == 3, url.pathComponents[1] == "imported-fonts" {
            guard let id = Int(url.pathComponents[2]), let data = ImportedFontStore.shared.data(for: id) else {
                task.didFailWithError(URLError(.fileDoesNotExist))
                return
            }
            respond(task, url: url, status: 200, data: data, headers: ["Content-Type": "application/octet-stream"])
            return
        }
        // Only the bundle's own resources, never a path out of it.
        let path = url.path.split(separator: "/").filter { $0 != ".." }.joined(separator: "/")
        guard let file = Bundle.main.resourceURL?.appendingPathComponent(path),
              let data = try? Data(contentsOf: file, options: .mappedIfSafe)
        else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        let types = ["html": "text/html", "js": "text/javascript", "css": "text/css", "woff2": "font/woff2", "ttf": "font/ttf",
                     "otf": "font/otf"]
        respond(task, url: url, status: 200, data: data, headers: ["Content-Type": types[file.pathExtension] ?? "application/octet-stream"])
    }

    /// The part of the book the page asked for, as bytes=first-last, as the
    /// web reader reads one from the server (app/libraries/rangeFile.ts), so
    /// no WebView holds a whole book: a photo cookbook runs to hundreds of
    /// megabytes, and three WebViews each read it.
    private func serveBook(_ task: any WKURLSchemeTask, url: URL) {
        if book == nil, let bookFile {
            book = try? Data(contentsOf: bookFile, options: .alwaysMapped)
        }
        guard let book else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        // The part the page asks for is in the URL (bookfile.js), as
        // Android's WebView would apply a Range header to the answer itself.
        let asked = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems?
            .first { $0.name == "bytes" }?.value.map { "bytes=\($0)" }
        guard let range = ByteRange.parse(asked, size: book.count) else {
            respond(task, url: url, status: 416, data: Data(), headers: ["Content-Range": "bytes */\(book.count)"])
            return
        }
        let headers = [
            "Content-Type": "application/octet-stream",
            "Content-Range": "bytes \(range.lowerBound)-\(range.upperBound - 1)/\(book.count)",
        ]
        guard range.count >= Self.copiedOffMain else {
            respond(task, url: url, status: 206, data: book.subdata(in: range), headers: headers)
            return
        }
        let id = ObjectIdentifier(task)
        pending.insert(id)
        Task {
            let data = await Self.copy(book, range)
            guard pending.remove(id) != nil else { return }
            respond(task, url: url, status: 206, data: data, headers: headers)
        }
    }

    @concurrent
    private nonisolated static func copy(_ book: Data, _ range: Range<Int>) async -> Data {
        book.subdata(in: range)
    }

    private func respond(_ task: any WKURLSchemeTask, url: URL, status: Int, data: Data, headers: [String: String]) {
        var fields = headers
        fields["Content-Length"] = String(data.count)
        let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1", headerFields: fields)!
        task.didReceive(response)
        task.didReceive(data)
        task.didFinish()
    }

    func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {
        pending.remove(ObjectIdentifier(task))
    }
}

/// A single range, in an HTTP Range header's form, as the reader's page asks for
/// part of the book.
enum ByteRange {
    /// The bytes header asks for of a file of size bytes, or nil for one
    /// that can't be served: none, several, or one past the end.
    static func parse(_ header: String?, size: Int) -> Range<Int>? {
        guard let header, header.hasPrefix("bytes="), size > 0 else { return nil }
        let spec = header.dropFirst("bytes=".count)
        guard !spec.contains(","), let dash = spec.firstIndex(of: "-") else { return nil }
        let first = spec[..<dash], last = spec[spec.index(after: dash)...]
        if first.isEmpty {
            guard let count = Int(last), count > 0 else { return nil }
            return max(0, size - count)..<size
        }
        guard let start = Int(first), start < size else { return nil }
        if last.isEmpty { return start..<size }
        guard let end = Int(last), end >= start else { return nil }
        // Up to the last byte before adding one, so the largest end can't overflow.
        return start..<(min(size - 1, end) + 1)
    }
}

/// Where a page is in the book, as its script reports it.
struct PageLocation: Decodable, Equatable, Sendable {
    var cfi: String?
    var fraction: Double?
    /// Where the page starts along the book; fraction is where it ends.
    var start: Double?
    /// The section showing and the page in it, for pages left; nil when
    /// scrolled.
    var section: SectionPlace?
    /// The page in the section the next chapter starts on, when it starts
    /// in this section, and whether at the page's top.
    var nextChapter: NextChapter?

    struct NextChapter: Decodable, Equatable, Sendable {
        let page: Int
        let atTop: Bool
    }

    struct SectionPlace: Decodable, Equatable, Sendable {
        let from: Double
        let to: Double
        let page: Int
        let pages: Int
    }
    /// Section index, page, and page count, as foliate's paginator counts
    /// them: one page from another means the same layout.
    var index: Int?
    var page: Int?
    var pages: Int?
    /// The reader is at the end of the book, which finishes the
    /// Read-through (app/utils/readerEnd.ts).
    var atEnd: Bool?
    /// Which screen shows, for timing reading per page.
    var screen: String?
    /// The links on the page, in the WebView's points: x, y, width,
    /// height, the id the script knows the link by, and 1 for a note
    /// reference.
    var links: [[Double]]?
    /// The images big enough to open on their own, as links are given.
    var images: [[Double]]?

    var base: [Int]? {
        guard let index, let page, let pages else { return nil }
        return [index, page, pages]
    }
}

/// One message from a page's script.
struct PageMessage: Decodable, Sendable {
    struct TocItem: Decodable, Equatable, Sendable {
        let label: String
        let href: String
        let depth: Int
    }

    struct ContentsEntry: Decodable, Equatable, Sendable {
        /// Where the chapter is in this book, as foliate goes there.
        let target: String?
        /// Where it starts along the book, from 0 to 1.
        let position: Double?
    }

    /// A match of a search inside the Book, with the text around it.
    struct SearchResult: Decodable, Equatable, Sendable {
        let cfi: String
        let pre: String
        let match: String
        let post: String
        /// The chapter it's in.
        let chapter: String
    }

    let type: String
    var token: Int?
    var loc: PageLocation?
    var results: [SearchResult]?
    /// The current page's [index, page, pages] a neighbor stepped from.
    var base: [Int]?
    var edge: Bool?
    /// A sync or jump that threw: the neighbor isn't anywhere.
    var failed: Bool?
    var reason: String?
    /// The move came from opening or syncing the page, not the reader.
    var quiet: Bool?
    var toc: [TocItem]?
    var rtl: Bool?
    var fixedLayout: Bool?
    /// Each section's text, as the page that opened the book counted it.
    var lengths: [String: Int]?
    var contents: [ContentsEntry]?
    var active: Bool?
    var paragraphs: [String]?
    /// The note reference's box, in the WebView's points.
    var rect: [Double]?
    var href: String?
    /// The CSS font-family around a note reference.
    var fontFamily: String?
    /// The line height around a note reference, as a multiple of the
    /// text's size.
    var lineHeight: Double?
    var dir: Int?
    /// How far a pull has gone past a section's end or start, and how far
    /// it has to go to bring the section beside in.
    var amount: Double?
    var threshold: Double?
    /// Whether letting go of the pull now would bring the section in.
    var armed: Bool?
    /// Where the section a pull brings in starts along the book.
    var destination: Double?
    var message: String?
}

/// Forwards the page's messages without the content controller keeping
/// the page alive.
@MainActor
private final class MessageProxy: NSObject, WKScriptMessageHandler {
    weak var page: ReaderPage?

    init(_ page: ReaderPage) {
        self.page = page
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        // Only the reader's own script, never a book's frames.
        guard message.frameInfo.isMainFrame, let body = message.body as? String else { return }
        page?.receive(body)
    }
}

/// One WebView running foliate through ReaderWeb/reader.js.
@MainActor
final class ReaderPage: NSObject, WKNavigationDelegate {
    let webView: WKWebView
    var onMessage: ((PageMessage) -> Void)?
    /// WebKit ended the page's content process, as under memory pressure.
    var onTerminate: (() -> Void)?
    private var booted = false
    private var pending: [String] = []

    /// The last place the page reported.
    private(set) var location = PageLocation()
    private(set) var hasSelection = false

    init(handler: ReaderSchemeHandler, background: UIColor = .clear) {
        let configuration = WKWebViewConfiguration()
        configuration.setURLSchemeHandler(handler, forURLScheme: ReaderSchemeHandler.scheme)
        configuration.suppressesIncrementalRendering = false
        // A page booted ahead of the reader isn't in a window yet, where
        // WebKit would otherwise suspend it (ReaderPagePool).
        configuration.preferences.inactiveSchedulingPolicy = .none
        webView = WKWebView(frame: .zero, configuration: configuration)
        super.init()
        configuration.userContentController.add(MessageProxy(self), name: "bridge")
        webView.navigationDelegate = self
        webView.isOpaque = false
        webView.backgroundColor = background
        webView.scrollView.backgroundColor = background
        webView.scrollView.isScrollEnabled = false
        webView.scrollView.bounces = false
        webView.scrollView.contentInsetAdjustmentBehavior = .never
        // A tap near a link is the pager's to judge, and link previews
        // would take long presses meant for selection.
        webView.allowsLinkPreview = false
        #if DEBUG
        webView.isInspectable = true
        #endif
        load()
    }

    private func load() {
        booted = false
        webView.load(URLRequest(url: ReaderSchemeHandler.pageURL))
    }

    func setBackground(_ color: UIColor) {
        webView.backgroundColor = color
        webView.scrollView.backgroundColor = color
    }

    /// Runs js once the page's script is up.
    func call(_ js: String) {
        if booted {
            webView.evaluateJavaScript(js, completionHandler: nil)
        } else {
            pending.append(js)
        }
    }

    /// Runs js and returns what it gives back, or nil before the script is
    /// up.
    func evaluate(_ js: String) async -> Any? {
        guard booted else { return nil }
        return try? await webView.evaluateJavaScript(js)
    }

    /// Starts over after the content process ended: the next open runs in a
    /// fresh page.
    func reload() {
        pending = []
        location = PageLocation()
        hasSelection = false
        load()
    }

    fileprivate func receive(_ body: String) {
        guard let message = try? JSONDecoder().decode(PageMessage.self, from: Data(body.utf8)) else { return }
        switch message.type {
        case "boot":
            booted = true
            for js in pending {
                webView.evaluateJavaScript(js, completionHandler: nil)
            }
            pending = []
            return
        case "selection":
            hasSelection = message.active ?? false
        default:
            break
        }
        if let loc = message.loc {
            location = loc
        }
        onMessage?(message)
    }

    func clearSelection() {
        hasSelection = false
        call("R.clearSelection()")
    }

    /// The image under point (in the WebView's points), from the boxes the
    /// page last reported.
    func image(at point: CGPoint) -> Int? {
        for box in location.images ?? [] where box.count == 5 {
            if CGRect(x: box[0], y: box[1], width: box[2], height: box[3]).contains(point) { return Int(box[4]) }
        }
        return nil
    }

    /// The link nearest to point (in the WebView's points) within slop, or
    /// noteSlop for a note reference, from the boxes the page last reported,
    /// so a tap needs no round trip.
    func link(near point: CGPoint, slop: CGFloat, noteSlop: CGFloat) -> Int? {
        Self.link(in: location.links ?? [], near: point, slop: slop, noteSlop: noteSlop)
    }

    nonisolated static func link(in boxes: [[Double]], near point: CGPoint, slop: CGFloat, noteSlop: CGFloat) -> Int? {
        var best: (id: Int, distance: CGFloat)?
        for box in boxes where box.count >= 5 {
            let rect = CGRect(x: box[0], y: box[1], width: box[2], height: box[3])
            let dx = max(rect.minX - point.x, 0, point.x - rect.maxX)
            let dy = max(rect.minY - point.y, 0, point.y - rect.maxY)
            let distance = hypot(dx, dy)
            let reach = box.count > 5 && box[5] == 1 ? max(slop, noteSlop) : slop
            if distance <= reach, distance < (best?.distance ?? .infinity) {
                best = (Int(box[4]), distance)
            }
        }
        return best?.id
    }

    // MARK: - WKNavigationDelegate

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        onTerminate?()
    }
}

/// A string as a JavaScript literal.
func javaScriptLiteral(_ value: String) -> String {
    let data = (try? JSONSerialization.data(withJSONObject: [value])) ?? Data("[\"\"]".utf8)
    return String(String(decoding: data, as: UTF8.self).dropFirst().dropLast())
}
