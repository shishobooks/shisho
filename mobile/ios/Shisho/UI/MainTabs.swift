import SwiftUI

/// The signed-in app: the Home, Library, Lists, and Downloads tabs of the prototype's native
/// structure (variant E), each with its own navigation, the mini player
/// above the tab bar on every one, and the Account sheet any tab opens.
struct MainTabs: View {
    @Environment(AppModel.self) private var model
    /// The phone's own window, which CarPlay doesn't keep active.
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        // A TabView with its own bar hidden keeps both tabs alive, each with
        // its navigation, and hides the one not showing from VoiceOver, which
        // accessibilityHidden can't do inside a NavigationStack. The
        // prototype's tab bar sits over it instead of the system's floating
        // one; every screen hides the system's (routeDestinations).
        TabView(selection: Binding(get: { model.tab }, set: { model.tab = $0 })) {
            HomeView()
                .withMiniPlayer()
                .environment(\.appTab, .home)
                .tag(AppTab.home)
            LibraryView()
                .withMiniPlayer()
                .environment(\.appTab, .library)
                .tag(AppTab.library)
            ListsView()
                .withMiniPlayer()
                .environment(\.appTab, .lists)
                .tag(AppTab.lists)
            DownloadsView()
                .withMiniPlayer()
                .environment(\.appTab, .downloads)
                .tag(AppTab.downloads)
        }
        // Over the screens, which leave room for it at the end of their
        // scrolling (miniPlayerClearance), as the prototype's bar is.
        .overlay(alignment: .bottom) {
            AppTabBar()
        }
        // The bar stays at the bottom under the keyboard, as the system's tab
        // bar does, rather than riding up over search results. Each tab's
        // screens still make room for the keyboard themselves.
        .ignoresSafeArea(.keyboard)
        .tint(Theme.primary)
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillChangeFrameNotification)) { note in
            // The screen the keyboard is on, which the notification names.
            let showing = KeyboardRules.coversTabBar(note.userInfo, screen: (note.object as? UIScreen)?.bounds,
                                                     tabBar: AppTabBar.height)
            guard showing != model.keyboardShowing else { return }
            withAnimation(.easeOut(duration: 0.25)) { model.keyboardShowing = showing }
        }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
            withAnimation(.easeOut(duration: 0.25)) { model.keyboardShowing = false }
        }
        // Gone with the tabs, as on signing out while typing.
        .onDisappear { model.keyboardShowing = false }
        // A tab tapped by a swipe out of the app, or back in (TabTapGuard).
        // From the start too: signed out in the background, the app came
        // back to sign-in, without the tabs here to hear it.
        .onChange(of: scenePhase, initial: true) { _, phase in
            switch phase {
            case .active: model.tabBarBack()
            case .background: model.tabBarLeaving(background: true)
            default: model.tabBarLeaving(background: false)
            }
        }
        .sheet(isPresented: Binding(get: { model.showingAccount }, set: { model.showingAccount = $0 })) {
            AccountSheet()
        }
    }

}

/// When a keyboard counts as up for the mini player: this app's own, docked
/// at the bottom of the screen, and tall enough to cover the tab bar. A
/// hardware keyboard's bar of shortcuts, a floating or split one, and
/// another app's beside this one leave the tab bar showing.
enum KeyboardRules {
    static func coversTabBar(_ info: [AnyHashable: Any]?, screen: CGRect?, tabBar: CGFloat) -> Bool {
        guard let frame = (info?[UIResponder.keyboardFrameEndUserInfoKey] as? NSValue)?.cgRectValue,
              info?[UIResponder.keyboardIsLocalUserInfoKey] as? Bool ?? true, !frame.isEmpty
        else { return false }
        guard let screen else { return frame.height > tabBar + 1 }
        let docked = frame.maxY >= screen.maxY - 1 && frame.width >= screen.width - 1
        return docked && screen.maxY - max(frame.minY, screen.minY) > tabBar + 1
    }
}

/// The tab bar of the prototype's native structure (variant E): across the
/// bottom, the page's color blurred behind a hairline, each tab's icon over
/// its name, the one showing in the primary color. Tapping the one showing
/// goes back to its first screen, as a native tab bar does.
struct AppTabBar: View {
    @Environment(AppModel.self) private var model
    /// Downloads on their way, counted on the Downloads tab.
    @State private var downloading: Int?
    /// Its height above the bottom safe area, which screens leave clear.
    static let height: CGFloat = 53

    /// The strip above the tabs that says the server can't be reached.
    static let connectionHeight: CGFloat = 30

    /// The room screens leave for the bar, with the strip when it shows.
    static func room(_ connection: Connection) -> CGFloat {
        height + (connection == .online ? 0 : connectionHeight)
    }

    var body: some View {
        VStack(spacing: 0) {
            if model.connection != .online {
                ConnectionStrip(connection: model.connection)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
            tabs
        }
        .animation(.easeOut(duration: 0.25), value: model.connection)
        .observing(model.session?.store, id: model.session?.account.id ?? "", into: $downloading) { db in
            try CatalogStore.downloadingCount(db)
        }
    }

    private var tabs: some View {
        HStack(spacing: 0) {
            item(.home, String(localized: "Home"), icon: .house, identifier: "tab.home")
            item(.library, String(localized: "Library"), icon: .library, identifier: "tab.library")
            item(.lists, String(localized: "Lists"), icon: .list, identifier: "tab.lists")
            item(.downloads, String(localized: "Downloads"), icon: .download, identifier: "tab.downloads",
                 badge: downloading ?? 0)
        }
        .padding(.top, 7)
        .padding(.bottom, 2)
        .frame(maxWidth: .infinity)
        // The bar and its hairline run edge to edge, under the home
        // indicator and, in landscape, past the side safe areas, while the
        // tabs stay inside them.
        .background {
            Theme.background.opacity(0.85)
                .background(.ultraThinMaterial)
                .overlay(alignment: .top) {
                    Rectangle().fill(Theme.border).frame(height: 1)
                }
                .ignoresSafeArea(edges: [.bottom, .horizontal])
        }
        // A fixed size, as the system's tab bar keeps, so it always fits the
        // room screens leave for it; at accessibility sizes a long press
        // shows each tab large instead.
        .dynamicTypeSize(.large)
    }

    private func item(_ tab: AppTab, _ title: String, icon: Lucide, identifier: String, badge: Int = 0) -> some View {
        let selected = model.tab == tab
        return Button {
            model.tapTab(tab)
        } label: {
            VStack(spacing: 3) {
                Icon(icon, size: 24, relativeTo: nil)
                    .frame(height: 26)
                    .overlay(alignment: .topTrailing) {
                        if badge > 0 {
                            TabBadge(count: badge)
                                .offset(x: 12, y: -4)
                                .transition(.scale.combined(with: .opacity))
                        }
                    }
                    .animation(.spring(response: 0.3, dampingFraction: 0.7), value: badge > 0)
                Text(title)
                    .font(.geist(size: 10.5, relativeTo: .caption2, weight: .medium))
            }
            .foregroundStyle(selected ? Theme.primary : Theme.mutedForeground)
            .frame(maxWidth: .infinity, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(TabPressStyle())
        .accessibilityShowsLargeContentViewer {
            Label(verbatim: title, menuIcon: icon)
        }
        .accessibilityLabel(title)
        .accessibilityValue(badge > 0 ? String(localized: "\(badge) downloading") : "")
        .accessibilityAddTraits(selected ? [.isSelected] : [])
        .accessibilityIdentifier(identifier)
    }
}

/// The count on a tab, such as Downloads on their way, in the primary
/// color, as the web app's badges are.
private struct TabBadge: View {
    let count: Int

    var body: some View {
        Text(count > 99 ? "99+" : String(count))
            .font(.geist(size: 11, relativeTo: .caption2, weight: .semibold))
            .monospacedDigit()
            // Geist's digits sit a little low in their line; up to the
            // circle's middle.
            .offset(y: -0.5)
            .foregroundStyle(Theme.primaryForeground)
            .padding(.horizontal, 5)
            .frame(minWidth: 18, minHeight: 18)
            .background(Theme.primary, in: Capsule())
            .overlay(Capsule().strokeBorder(Theme.background, lineWidth: 1.5))
            .accessibilityHidden(true)
    }
}

/// Says, across the app, that the account's server can't be reached, and
/// why, while what's on the device keeps working.
private struct ConnectionStrip: View {
    let connection: Connection

    var body: some View {
        HStack(spacing: 6) {
            Icon(.wifiOff, size: 13, relativeTo: nil)
            Text(connection == .offline ? String(localized: "Offline") : String(localized: "Can't reach your server"))
                .font(.geist(size: 12, relativeTo: .caption, weight: .semibold))
                .lineLimit(1)
        }
        .foregroundStyle(Theme.mutedForeground)
        .frame(maxWidth: .infinity, minHeight: AppTabBar.connectionHeight)
        .background(Theme.muted)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.border).frame(height: 1)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(connection == .offline
            ? String(localized: "Offline. What's downloaded still works.")
            : String(localized: "Your server can't be reached. What's downloaded still works."))
        .accessibilityIdentifier("connection.bar")
    }
}

/// The prototype's tab press: the icon gives a little under the finger.
private struct TabPressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.92 : 1)
            .animation(.spring(response: 0.3, dampingFraction: 0.6), value: configuration.isPressed)
    }
}

/// The logo at the top left of a tab's first screen, as the web's top bar
/// has it. On Home it shrinks a little as the page scrolls; on the other
/// tabs the tab's name takes its place once the page's own heading has
/// scrolled under the bar.
struct LogoToolbarItem: ToolbarContent {
    let scrolledBy: CGFloat
    /// The tab's name, or nil to keep the logo, as Home does.
    var title: String?
    /// How far the page scrolls before its heading is under the bar.
    var titleAfter: CGFloat = 40

    /// Past this, scrolling further changes nothing in the bar.
    static let settledAfter: CGFloat = 400

    private var showsTitle: Bool { title != nil && scrolledBy > titleAfter }

    private var scale: CGFloat {
        title == nil ? 1 - 0.18 * min(1, scrolledBy / 48) : 1
    }

    var body: some ToolbarContent {
        if #available(iOS 26, *) {
            ToolbarItem(placement: .topBarLeading) { content }
                .sharedBackgroundVisibility(.hidden)
        } else {
            ToolbarItem(placement: .topBarLeading) { content }
        }
    }

    /// How far each slides as they trade places.
    private static let travel: CGFloat = 14

    /// Both are always there, at a size that doesn't change, and only slide
    /// and fade, so neither moves sideways as they trade places. They move
    /// with the page: scrolling down, the logo rises out of view and the
    /// name rises in from below; scrolling back, the name sinks away and the
    /// logo comes down from above.
    private var content: some View {
        ZStack(alignment: .leading) {
            Wordmark(size: 26)
                .fixedSize()
                .scaleEffect(scale, anchor: .leading)
                .offset(y: showsTitle ? -Self.travel : 0)
                .opacity(showsTitle ? 0 : 1)
            if let title {
                Text(title)
                    .font(.geist(.headline, weight: .semibold))
                    .foregroundStyle(Theme.foreground)
                    .fixedSize()
                    .offset(y: showsTitle ? 0 : Self.travel)
                    .opacity(showsTitle ? 1 : 0)
            }
        }
        .animation(.easeInOut(duration: 0.22), value: showsTitle)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(showsTitle ? title ?? "Shisho" : "Shisho")
        .accessibilityAddTraits(.isHeader)
    }
}

/// A tab's own heading at the top of its first screen, which the bar's
/// logo gives way to once it scrolls under (LogoToolbarItem).
struct TabHeading: View {
    let title: String

    var body: some View {
        Text(title)
            .font(.geist(.title2, weight: .semibold))
            .foregroundStyle(Theme.foreground)
            .accessibilityAddTraits(.isHeader)
    }
}

/// The top right of each tab's first screen, as the prototype has it:
/// search, which opens on top of the tab, and the account.
struct RootToolbar: ToolbarContent {
    @Environment(AppModel.self) private var model
    /// The Downloads tab's: its settings, rarely changed, behind a gear.
    var downloadSettings = false

    var body: some ToolbarContent {
        ToolbarItemGroup(placement: .topBarTrailing) {
            if downloadSettings {
                NavigationLink(value: Route.downloadSettings) {
                    Icon(.settings, size: 20, relativeTo: nil)
                        .foregroundStyle(Theme.foreground)
                }
                .accessibilityLabel("Download Settings")
                .accessibilityIdentifier("downloads.settings")
            }
            NavigationLink(value: Route.search) {
                Icon(.search, size: 20, relativeTo: nil)
                    .foregroundStyle(Theme.foreground)
            }
            .accessibilityLabel("Search")
            .accessibilityIdentifier("search.button")
            AccountButton { model.showingAccount = true }
        }
    }
}

extension View {
    /// The mini player over the bottom of a tab, outside its navigation so
    /// it stays on every pushed screen. Each screen's scroll view leaves
    /// room for it (miniPlayerClearance).
    func withMiniPlayer() -> some View {
        modifier(MiniPlayerOverlay())
    }

    /// The pages any tab can push: a Book, a browsing list, a Series,
    /// Person, Genre, Tag, or Publisher, a List, and search. Each, and the tab's first
    /// screen this is on, hides the system tab bar, since the prototype's
    /// takes its place (MainTabs).
    func routeDestinations() -> some View {
        toolbar(.hidden, for: .tabBar)
            .navigationDestination(for: Route.self) { route in
                RouteDestination(route: route)
                    .toolbar(.hidden, for: .tabBar)
            }
    }
}

/// The screen a Route opens.
private struct RouteDestination: View {
    let route: Route

    var body: some View {
        switch route {
        case .book(let book):
            BookDetailView(bookID: book.id, initial: book)
        case .browse(let kind):
            ResourceListView(kind: kind)
        case .resource(let kind, let id, let name):
            ResourceView(kind: kind, id: id, initialName: name)
        case .list(let id, let name, let localID):
            ListDetailView(listID: id, initialName: name, madeAs: localID)
        case .file(let bookID, let fileID):
            FileView(bookID: bookID, fileID: fileID)
        case .search:
            SearchView()
        case .downloadSettings:
            DownloadSettingsView()
        case .currentlyReading:
            CurrentlyReadingView()
        case .recentReference:
            RecentReferenceView()
        case .toRead:
            ToReadView()
        case .history:
            ReadingHistoryView()
        case .stats:
            ReadingStatsView()
        case .statsFinished(let filter, let year):
            StatsFinishedView(filter: filter, year: year)
        }
    }
}

private struct MiniPlayerOverlay: ViewModifier {
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        // Above the tab bar, or with a keyboard up, which covers the bar,
        // just above the keyboard: the screen's room ends at the keyboard's
        // top, whatever it holds, so the bar's room would leave a gap.
        content.overlay(alignment: .bottom) {
            MiniPlayer()
                .frame(maxWidth: 680)
                .padding(.bottom, model.keyboardShowing ? 8 : AppTabBar.room(model.connection))
                .animation(.spring(response: 0.4, dampingFraction: 0.85), value: model.player?.file?.fileID)
        }
    }
}

/// Books in a grid, as the Library shows them: as many columns as fit, each
/// opening its Book. badges are Series Numbers to show inline with titles.
struct BookGrid: View {
    @Environment(AppModel.self) private var model
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    let books: [BookSummary]
    let width: CGFloat
    var badges: [Int: (Double, Double?)] = [:]
    var identifier = "library.grid"
    /// Each Book with a Download of any of its Files, for its mark, its
    /// menu, and which Books open offline.
    @State private var downloads: [Int: BookDownloads]?

    var body: some View {
        let layout = GridLayout(width: width, regular: sizeClass == .regular,
                                accessibility: dynamicTypeSize.isAccessibilitySize)
        let column = GridItem(.fixed(layout.cellWidth), spacing: GridLayout.spacing, alignment: .top)
        // Read here in body: a lazy grid builds its cells outside body, so
        // state read only in a cell doesn't redraw it when it changes.
        let connection = model.connection
        let downloads = downloads
        let downloaded = downloads.map { Set($0.values.filter(\.hasDownloaded).map(\.bookID)) }
        LazyVGrid(columns: Array(repeating: column, count: layout.columns), spacing: 22) {
            ForEach(books) { book in
                let onDevice = !ConnectionRules.dimmed(bookID: book.id, connection: connection, downloaded: downloaded)
                let isDownloaded = downloaded?.contains(book.id) == true
                NavigationLink(value: Route.book(book)) {
                    BookCell(book: book, width: layout.cellWidth, seriesNumber: badges[book.id], downloaded: isDownloaded,
                             downloads: downloads?[book.id])
                        // Without the server, a Book with nothing downloaded
                        // can't be listened to or read: dimmed, though its
                        // page still opens.
                        .opacity(onDevice ? 1 : 0.5)
                }
                .buttonStyle(PressableStyle())
                .bookMenu(book: book, downloads: downloads?[book.id])
                .accessibilityHint(onDevice ? "" : String(localized: "Not downloaded"))
            }
        }
        .padding(.horizontal, GridLayout.margin)
        .addToListHost()
        .accessibilityIdentifier(identifier)
        .observing(model.session?.store, id: model.session?.account.id ?? "", into: $downloads) { db in
            try CatalogStore.booksDownloads(db)
        }
    }
}

/// A screen's heading over its content, with a count beside it.
struct SectionHeading: View {
    let title: String
    var count: String?

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(title)
                .font(.geist(.title3, weight: .semibold))
                .accessibilityAddTraits(.isHeader)
            Spacer()
            if let count {
                Text(count)
                    .font(.geist(.subheadline))
                    .foregroundStyle(Theme.mutedForeground)
            }
        }
        .padding(.horizontal, GridLayout.margin)
        .padding(.top, 20)
        .padding(.bottom, 12)
    }
}

/// Says a screen has nothing to show yet.
struct EmptyNotice: View {
    let title: String
    var message: String?
    let icon: Lucide

    var body: some View {
        VStack(spacing: 10) {
            Icon(icon, size: 40, relativeTo: nil)
                .foregroundStyle(Theme.primary)
                .padding(.bottom, 4)
            Text(title)
                .font(.geist(.headline, weight: .semibold))
            if let message {
                Text(message)
                    .font(.geist(.subheadline))
                    .foregroundStyle(Theme.mutedForeground)
                    .multilineTextAlignment(.center)
            }
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 56)
        .padding(.horizontal, 32)
        .accessibilityElement(children: .combine)
    }
}

// MARK: - The web app's pieces

/// The web app's small outlined button (`Button variant="outline"
/// size="sm"`), for choosing and browsing.
struct SmallOutlineStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.geist(.footnote, weight: .medium))
            .foregroundStyle(Theme.foreground)
            .padding(.horizontal, 12)
            .frame(minHeight: 34)
            .background(Theme.card.opacity(configuration.isPressed ? 0.6 : 1), in: RoundedRectangle(cornerRadius: Theme.radius, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: Theme.radius, style: .continuous).strokeBorder(Theme.border))
            .shadow(color: .black.opacity(0.04), radius: 1, y: 1)
            .hitArea(height: 34)
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .animation(.spring(response: 0.25, dampingFraction: 0.7), value: configuration.isPressed)
    }
}

/// The web app's secondary badge: a count or label in a muted rounded
/// rectangle, such as "3 books".
struct CountBadge: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.geist(.footnote, weight: .medium))
            .foregroundStyle(Theme.foreground)
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .background(Theme.secondary, in: RoundedRectangle(cornerRadius: 6, style: .continuous))
    }
}

/// A resource's first covers, fanned, as the web app's lists show them.
struct PreviewStack: View {
    let books: [BookSummary]
    var height: CGFloat = 54

    var body: some View {
        let width = height * 2 / 3
        // Room for three, whatever the count, so the names beside the
        // stacks line up, as on the web.
        ZStack(alignment: .leading) {
            if books.isEmpty {
                RoundedRectangle(cornerRadius: 4, style: .continuous)
                    .fill(Theme.muted)
                    .frame(width: width, height: height)
            }
            ForEach(Array(books.prefix(3).enumerated().reversed()), id: \.element.id) { index, book in
                CoverView(book: book, width: width)
                    .frame(height: height, alignment: .top)
                    .clipped()
                    .offset(x: CGFloat(index) * width * 0.22)
            }
        }
        .frame(width: width * 1.44, height: height, alignment: .leading)
        .accessibilityHidden(true)
    }
}

/// A Person, Genre, Tag, or Publisher in a list, as the web app's resource
/// lists show one: its covers, its name over its sort name or parent and
/// other names, and its counts.
struct ResourceRow: View {
    let item: ResourceSummary
    let kind: ResourceKind
    /// A namespaced Tag says its namespace over its name, except where a
    /// list already shows only that namespace's.
    var showsNamespace = true
    /// A Publisher's line names its parent first, except on the parent's
    /// own page.
    var showsParent = true
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    private var namespace: String? { showsNamespace ? item.namespace : nil }

    private var parent: String? { showsParent ? item.parentName : nil }

    private var detail: String {
        ([parent, item.detail].compactMap { $0 }.filter { !$0.isEmpty }).joined(separator: ", ")
    }

    private var badges: [String] {
        // Files, as the web counts a publisher, since it belongs to a File.
        // As the web's: its files, those of them its sub-publishers', and
        // its sub-publishers.
        if kind == .publisher {
            return [Counts.files(item.fileCount)]
                + (item.subPublisherFileCount > 0 ? [Counts.subFiles(item.subPublisherFileCount)] : [])
                + (item.subPublisherCount > 0 ? [Counts.subPublishers(item.subPublisherCount)] : [])
        }
        guard kind == .person else { return [Counts.books(item.bookCount)] }
        var out: [String] = []
        if item.authoredCount > 0 {
            out.append(String(AttributedString(localized: "^[\(item.authoredCount) book](inflect: true) authored").characters))
        }
        if item.narratedCount > 0 {
            out.append(String(AttributedString(localized: "^[\(item.narratedCount) file](inflect: true) narrated").characters))
        }
        return out
    }

    var body: some View {
        // At accessibility text sizes the counts go under the name, which
        // keeps the row's width: beside it, they'd squeeze the name and
        // themselves into a word or two a line.
        let stacked = dynamicTypeSize.isAccessibilitySize
        HStack(alignment: stacked ? .top : .center, spacing: 12) {
            PreviewStack(books: item.previews)
            VStack(alignment: .leading, spacing: 2) {
                if let namespace {
                    Text(namespace)
                        .font(.geist(.caption2, weight: .semibold))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(1)
                }
                Text(item.shownName)
                    .font(.geist(.headline, weight: .semibold))
                    .foregroundStyle(Theme.foreground)
                    .lineLimit(stacked ? 4 : 2)
                if !detail.isEmpty {
                    Text(detail)
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(stacked ? 3 : 1)
                }
                if stacked {
                    FlowLayout(spacing: 6) {
                        ForEach(badges, id: \.self) { CountBadge(text: $0) }
                    }
                    .padding(.top, 6)
                }
            }
            Spacer(minLength: stacked ? 0 : 8)
            if !stacked {
                VStack(alignment: .trailing, spacing: 4) {
                    ForEach(badges, id: \.self) { CountBadge(text: $0) }
                }
            }
        }
        .padding(12)
        .cardStyle(radius: Theme.radius + 2)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(([namespace, item.shownName, parent.map { String(localized: "Part of \($0)") }].compactMap { $0 } + badges)
            .joined(separator: ", "))
        .accessibilityAddTraits(.isButton)
    }
}

/// A Series in a grid, as the web app shows one: its first Book's cover,
/// its name, and how many Books it has. One with no Books to preview gets a
/// cover drawn from its name, so the grid never shows a blank.
struct SeriesCard: View {
    let item: ResourceSummary
    let width: CGFloat

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            CoverView(book: cover, width: width)
                .padding(.bottom, 4)
            Text(item.name)
                .font(.geist(.subheadline, weight: .semibold))
                .foregroundStyle(Theme.foreground)
                .lineLimit(2)
                .multilineTextAlignment(.leading)
            CountBadge(text: Counts.books(item.bookCount))
        }
        .frame(width: width, alignment: .leading)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(item.name + ", " + Counts.books(item.bookCount))
        .accessibilityAddTraits(.isButton)
    }

    /// Its first Book, or a stand-in with no cover, which draws one titled
    /// with the Series' name.
    private var cover: BookSummary {
        item.previews.first
            ?? BookSummary(id: 0, libraryID: 0, title: item.name, authors: "", coverVersion: "", coverAspectRatio: "", fileTypes: [])
    }
}

/// The id of the view a tab's first screen scrolls back to when its tab is
/// tapped again.
enum ScrollTop {
    static let anchor = "scroll.top"
}

extension EnvironmentValues {
    /// The tab a screen is on, which a screen with a search needs for its
    /// state in `TabNavigation`.
    @Entry var appTab: AppTab = .library
}

extension AppModel {
    /// Whether the search on tab's screen is active, for its `.searchable`.
    func searchActive(on tab: AppTab) -> Binding<Bool> {
        Binding {
            self.navigation.searchActive.contains(tab)
        } set: { active in
            if active {
                self.navigation.searchActive.insert(tab)
            } else {
                self.navigation.searchActive.remove(tab)
            }
        }
    }
}
