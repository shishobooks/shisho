import SwiftUI

extension ResourceKind {
    /// The kind's name as a screen's title.
    var title: String {
        switch self {
        case .series: String(localized: "Series")
        case .person: String(localized: "People")
        case .genre: String(localized: "Genres")
        case .tag: String(localized: "Tags")
        case .publisher: String(localized: "Publishers")
        }
    }

    /// The web's navigation icon for it.
    var icon: Lucide {
        switch self {
        case .series: .layers
        case .person: .users
        case .genre: .bookmark
        case .tag: .tags
        case .publisher: .building2
        }
    }

    /// The accessibility identifier's stem, shared with the Android app.
    var identifier: String { rawValue }
}

/// The ways into the Library besides its grid: its Series, People, Genres,
/// Tags, and Publishers, as the web app's navigation lists them, in its
/// small outlined buttons.
struct BrowseButtons: View {
    var body: some View {
        ForEach(ResourceKind.allCases, id: \.self) { kind in
            NavigationLink(value: Route.browse(kind)) {
                Label(verbatim: kind.title, icon: kind.icon, size: 15, relativeTo: .footnote)
            }
            .buttonStyle(SmallOutlineStyle())
            .accessibilityIdentifier("browse.\(kind.identifier)")
        }
    }
}

/// Every Series, Person, Genre, Tag, or Publisher in the Library picked, by
/// name, with how many Books name each, filtered as the user types through
/// the kind's search index, as the web's lists search.
struct ResourceListView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    let kind: ResourceKind

    @State private var items: [ResourceSummary]?
    @State private var filter = ""
    /// The ids the kind's search index matched, and the text they're for.
    @State private var matched: Matches?

    private struct Matches: Equatable, Sendable {
        let text: String
        let libraryID: Int
        let ids: Set<Int>
    }

    /// A search is typed, the index has answered it for the Library picked,
    /// and the list it filters has loaded.
    private var searchSettled: Bool {
        CatalogStore.searchQuery(filter) != nil && matched?.text == filter && matched?.libraryID == model.libraryID && items != nil
    }
    @Environment(\.appTab) private var tab
    /// The Library's tag namespaces, whose tabs a Tags list shows.
    @State private var namespaces: [String]?
    @State private var chosenScope: TagScope = .plain

    /// The tab showing: the plain tags, unless a namespace is chosen that
    /// the Library still lists. Only Tags with namespaces have tabs.
    private var scope: TagScope {
        guard kind == .tag, let namespaces, !namespaces.isEmpty else { return .all }
        if case .namespace(let chosen) = chosenScope, !namespaces.contains(chosen) { return .plain }
        return chosenScope
    }

    private var matching: [ResourceSummary] {
        let all = items ?? []
        guard CatalogStore.searchQuery(filter) != nil else { return all }
        // Until the index answers new text, the last answer stays on screen.
        let ids = matched?.ids ?? []
        return all.filter { ids.contains($0.id) }
    }

    private var shown: [ResourceSummary] {
        let inScope = matching.filter { scope.contains(namespace: $0.namespace) }
        // A namespace's tags sort by their names without the prefix.
        guard case .namespace = scope else { return inScope }
        return inScope.sorted { $0.shownName.localizedStandardCompare($1.shownName) == .orderedAscending }
    }

    /// As the web's: a namespace's tab searches it by name.
    private var searchPrompt: Text {
        if case .namespace(let name) = scope { return Text("Search \(name)") }
        return Text("Search \(kind.title.lowercased())")
    }

    private var scopeTabs: [TagScopeTabs.Tab] {
        let matching = matching
        return ([TagScope.plain] + (namespaces ?? []).map(TagScope.namespace)).map { scope in
            let label = if case .namespace(let name) = scope { name } else { String(localized: "Tags") }
            return TagScopeTabs.Tab(scope: scope, label: label,
                                    count: matching.filter { scope.contains(namespace: $0.namespace) }.count)
        }
    }

    /// The web's `NoMatchesState` title for the kind.
    private var noMatches: String {
        switch kind {
        case .series: String(localized: "No matching series")
        case .person: String(localized: "No matching people")
        case .genre: String(localized: "No matching genres")
        case .tag: String(localized: "No matching tags")
        case .publisher: String(localized: "No matching publishers")
        }
    }

    /// The web app's line under each list's title.
    private var subtitle: String {
        switch kind {
        case .series: String(localized: "Browse book series in your library")
        case .person: String(localized: "Authors, narrators, and other contributors")
        case .genre: String(localized: "Browse genres in your library")
        case .tag: String(localized: "Browse tags in your library")
        case .publisher: String(localized: "Browse publishers in your library")
        }
    }

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    Text(subtitle)
                        .font(.geist(.subheadline))
                        .foregroundStyle(Theme.mutedForeground)
                        .padding(.horizontal, GridLayout.margin)
                        .padding(.bottom, 16)
                    if scope != .all {
                        TagScopeTabs(tabs: scopeTabs, scope: $chosenScope)
                            .padding(.bottom, 12)
                    }
                    if searchSettled, shown.isEmpty {
                        // As the web's lists say a search matched nothing,
                        // even in a list that's empty.
                        EmptyNotice(title: noMatches, message: String(localized: "Try a different search."), icon: .searchX)
                            .accessibilityIdentifier("browse.noMatches")
                    } else if let items, items.isEmpty {
                        EmptyNotice(title: String(localized: "Nothing here yet"),
                                    message: String(localized: "\(kind.title) in your Libraries appear here."),
                                    icon: kind.icon)
                    } else if kind == .series {
                        seriesGrid(width: geometry.size.width)
                    } else {
                        LazyVStack(spacing: 8) {
                            ForEach(shown) { item in
                                // Through the model, which closes the filter's search
                                // first (TabNavigation).
                                Button { model.push(.resource(kind, id: item.id, name: item.name)) } label: {
                                    // A namespace's tab doesn't repeat it on each row.
                                    ResourceRow(item: item, kind: kind, showsNamespace: scope == .all)
                                }
                                .buttonStyle(PressableStyle())
                                .accessibilityIdentifier("browse.item")
                            }
                        }
                        .padding(.horizontal, GridLayout.margin)
                    }
                }
                .padding(.bottom, 32)
            }
            .miniPlayerClearance()
        }
        .background(Theme.background)
        .searchable(text: $filter, isPresented: model.searchActive(on: tab), prompt: searchPrompt)
        .navigationTitle(kind.title)
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await model.refresh() }
        .observing(model.session?.store, id: "\(model.session?.account.id ?? "")-\(kind)-\(model.libraryID)", into: $items) { [kind, libraryID = model.libraryID == 0 ? nil : model.libraryID] db in
            try CatalogStore.resources(db, kind: kind, libraryID: libraryID)
        }
        .observing(model.session?.store, id: "\(model.session?.account.id ?? "")-\(kind)-\(model.libraryID)-\(filter)", into: $matched) {
            [kind, filter, picked = model.libraryID] db in
            Matches(text: filter, libraryID: picked,
                    ids: try CatalogStore.resourceMatches(db, kind: kind, text: filter, libraryID: picked == 0 ? nil : picked))
        }
        .observing(model.session?.store, id: "\(model.session?.account.id ?? "")-namespaces-\(model.libraryID)", into: $namespaces) {
            [kind, libraryID = model.libraryID == 0 ? nil : model.libraryID] db in
            kind == .tag ? try CatalogStore.tagNamespaces(db, libraryID: libraryID) : []
        }
    }

    /// Series as the web app shows them: a grid of their first covers.
    private func seriesGrid(width: CGFloat) -> some View {
        let layout = GridLayout(width: width, regular: sizeClass == .regular,
                                accessibility: dynamicTypeSize.isAccessibilitySize)
        let column = GridItem(.fixed(layout.cellWidth), spacing: GridLayout.spacing, alignment: .top)
        return LazyVGrid(columns: Array(repeating: column, count: layout.columns), spacing: 22) {
            ForEach(shown) { item in
                Button { model.push(.resource(.series, id: item.id, name: item.name)) } label: {
                    SeriesCard(item: item, width: layout.cellWidth)
                }
                .buttonStyle(PressableStyle())
                .accessibilityIdentifier("browse.item")
            }
        }
        .padding(.horizontal, GridLayout.margin)
    }
}

/// One Series, Person, Genre, Tag, or Publisher: its name, description, and
/// other names, and its Books. A Series' are in its order with their
/// numbers; a Person's are the Books they wrote and the ones they narrated.
/// A Publisher's page, as the web's, links up its tree and lists its child
/// Publishers over its Files, which include theirs: a publisher belongs to
/// a File, not a Book.
struct ResourceView: View {
    @Environment(AppModel.self) private var model
    let kind: ResourceKind
    let id: Int
    let initialName: String

    @State private var detail: ResourceDetail??
    @State private var books: [BookSummary]?
    @State private var narrated: [BookSummary]?
    @State private var files: [ResourceFile]?
    @State private var numbers: SeriesNumberMap?
    @State private var downloadable: DownloadAllButton.Files?

    /// A namespaced Tag's name without its prefix, which its header names.
    private var name: String { (detail ?? nil)?.shownName ?? initialName }

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if case .some(.none) = detail {
                        EmptyNotice(title: String(localized: "This isn't in your Libraries anymore"), icon: kind.icon)
                            .padding(.top, 80)
                    } else {
                        header
                        if let children = (detail ?? nil)?.children, !children.isEmpty {
                            childPublishers(children)
                        }
                        if kind == .publisher {
                            if let files, !files.isEmpty {
                                SectionHeading(title: String(localized: "Files"))
                                LazyVStack(spacing: 8) {
                                    ForEach(files) { ResourceFileRow(file: $0) }
                                }
                                .padding(.horizontal, GridLayout.margin)
                            }
                        } else if let books {
                            if kind == .person {
                                if !books.isEmpty {
                                    SectionHeading(title: String(localized: "Books Authored"))
                                    BookGrid(books: books, width: geometry.size.width, identifier: "resource.grid")
                                }
                                if let narrated, !narrated.isEmpty {
                                    SectionHeading(title: String(localized: "Books Narrated"))
                                    BookGrid(books: narrated, width: geometry.size.width, identifier: "resource.narrated")
                                }
                            } else {
                                SectionHeading(title: kind == .series ? String(localized: "Books in Series") : String(localized: "Books"))
                                BookGrid(books: books, width: geometry.size.width, badges: numbers?.values ?? [:], identifier: "resource.grid")
                            }
                        }
                    }
                }
                .padding(.bottom, 32)
            }
            .miniPlayerClearance()
        }
        .background(Theme.background)
        .opensRouteLinks(model)
        .refreshable { await model.refresh() }
        .navigationTitle(name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            // A whole Series downloads in one tap, for a trip.
            if kind == .series, let downloadable, !downloadable.fileIDs.isEmpty {
                ToolbarItem(placement: .topBarTrailing) {
                    DownloadAllButton(files: downloadable)
                }
            }
        }
        .observing(model.session?.store, id: "\(kind)-\(id)", into: $downloadable) { [kind, id] db in
            kind == .series ? try DownloadAllButton.Files.fetch(db, seriesID: id) : DownloadAllButton.Files(fileIDs: [], missing: 0)
        }
        .observing(model.session?.store, id: "\(kind)-\(id)", into: $detail) { [kind, id] db in
            try CatalogStore.resource(db, kind: kind, id: id)
        }
        .observing(model.session?.store, id: "\(kind)-\(id)", into: $books) { [kind, id] db in
            try CatalogStore.books(db, kind: kind, id: id)
        }
        .observing(model.session?.store, id: "\(kind)-\(id)", into: $files) { [kind, id] db in
            kind == .publisher ? try CatalogStore.publisherFiles(db, id: id) : []
        }
        .observing(model.session?.store, id: "\(kind)-\(id)", into: $narrated) { [kind, id] db in
            kind == .person ? try CatalogStore.books(db, kind: .person, id: id, narrated: true) : []
        }
        .observing(model.session?.store, id: "\(kind)-\(id)", into: $numbers) { [kind, id] db in
            kind == .series ? SeriesNumberMap(values: try CatalogStore.seriesNumbers(db, seriesID: id)) : SeriesNumberMap(values: [:])
        }
    }

    @ViewBuilder
    private var header: some View {
        if let detail = detail ?? nil {
            VStack(alignment: .leading, spacing: 10) {
                // A namespaced Tag's namespace, over it as the web shows it.
                if let namespace = detail.namespace {
                    Text(namespace)
                        .font(.geist(.footnote, weight: .semibold))
                        .foregroundStyle(Theme.mutedForeground)
                        .accessibilityLabel(String(localized: "Namespace: \(namespace)"))
                        .accessibilityIdentifier("resource.namespace")
                }
                // A Publisher's parents, as the web's breadcrumbs name them.
                if !detail.ancestors.isEmpty {
                    Text(ancestorLinks(detail.ancestors))
                        .font(.geist(.footnote, weight: .semibold))
                        .accessibilityIdentifier("resource.ancestors")
                }
                // Its counts, as the web app badges them under the name.
                HStack(spacing: 6) {
                    ForEach(counts, id: \.self) { CountBadge(text: $0) }
                }
                .accessibilityElement(children: .combine)
                if let description = detail.description, !description.isEmpty {
                    ExpandableText(text: PlainText.from(description), lineLimit: 4, identifier: "resource.description")
                        .font(.geist(.subheadline))
                }
                if !detail.aliases.isEmpty {
                    Text("Also known as \(detail.aliases.joined(separator: ", "))")
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                }
            }
            .padding(.horizontal, GridLayout.margin)
            .padding(.top, 4)
        }
    }

    /// "Part of Penguin Random House › Penguin", each name a link.
    private func ancestorLinks(_ ancestors: [ResourceLink]) -> AttributedString {
        var text = LinkedText.muted(String(localized: "Part of "))
        for (index, ancestor) in ancestors.enumerated() {
            if index > 0 {
                text += LinkedText.muted(" › ")
            }
            text += LinkedText.link(ancestor.name, to: .resource(.publisher, id: ancestor.id, name: ancestor.name))
        }
        return text
    }

    /// A Publisher's own children, as the web lists them over its Files.
    private func childPublishers(_ children: [ResourceSummary]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            SectionHeading(title: String(localized: "Child Publishers"))
            LazyVStack(spacing: 8) {
                ForEach(children) { child in
                    Button { model.push(.resource(.publisher, id: child.id, name: child.name)) } label: {
                        ResourceRow(item: child, kind: .publisher, showsParent: false)
                    }
                    .buttonStyle(PressableStyle())
                    .accessibilityIdentifier("resource.child")
                }
            }
            .padding(.horizontal, GridLayout.margin)
        }
    }

    private var counts: [String] {
        if kind == .publisher, let detail = detail ?? nil {
            var out = [Counts.files(detail.fileCount)]
            if detail.subPublisherFileCount > 0 {
                out.append(Counts.filesInSubPublishers(detail.subPublisherFileCount))
            }
            return out
        }
        let authored = books?.count ?? 0
        guard kind == .person else { return [Counts.books(authored)] }
        var out: [String] = []
        if authored > 0 {
            out.append(String(AttributedString(localized: "^[\(authored) book](inflect: true) authored").characters))
        }
        // Files, as the web and the People list count a narrator.
        if let files = (detail ?? nil)?.narratedFiles, files > 0 {
            out.append(String(AttributedString(localized: "^[\(files) file](inflect: true) narrated").characters))
        }
        return out
    }
}

/// A File in a resource's list, as the web's file lists show one: its
/// cover, name, its Book's authors, its format, and its length, pages, or
/// words. Tapping it opens the File's page.
private struct ResourceFileRow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    let file: ResourceFile

    /// The square the cover sits in, as a Book page's File rows have it.
    private static let coverSlot: CGFloat = 52

    private var name: String { file.displayName.isEmpty ? FileTypes.label(file.fileType) : file.displayName }
    /// Its Book's authors, or the Book's title, as the web's line.
    private var subtitle: String { file.book.authors.isEmpty ? file.book.title : file.book.authors }

    /// Length, pages, or words, whichever the File's kind has, as the web's.
    private var fact: String? {
        if FileTypes.isAudiobook(file.fileType), let seconds = file.durationSeconds, seconds > 0 { return FileFacts.duration(seconds) }
        if CatalogStore.pageBasedTypes.contains(file.fileType), let pages = file.pageCount, pages > 0 { return FileFacts.pages(pages) }
        if let words = file.wordCount, words > 0 { return FileFacts.words(words) }
        return nil
    }

    var body: some View {
        Button { model.push(.file(bookID: file.book.id, fileID: file.id)) } label: {
            HStack(alignment: .center, spacing: 12) {
                CoverView(book: file.book, file: CoverFile(id: file.id, fileType: file.fileType, coverVersion: file.coverVersion),
                          width: FileTypes.isAudiobook(file.fileType) ? Self.coverSlot : Self.coverSlot * 2 / 3)
                    .frame(width: Self.coverSlot)
                VStack(alignment: .leading, spacing: 4) {
                    Text(name)
                        .font(.geist(.subheadline, weight: .semibold))
                        .foregroundStyle(Theme.foreground)
                        .lineLimit(2)
                    Text(subtitle)
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(1)
                    let layout = dynamicTypeSize.isAccessibilitySize
                        ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4))
                        : AnyLayout(HStackLayout(alignment: .center, spacing: 8))
                    layout {
                        FileTypeChip(fileType: file.fileType)
                        if let fact {
                            Text(fact)
                                .font(.geist(.caption))
                                .foregroundStyle(Theme.mutedForeground)
                        }
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(10)
            .cardStyle(radius: Theme.radius + 2)
            .contentShape(Rectangle())
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(([name, subtitle, FileTypes.label(file.fileType)] + [fact].compactMap { $0 }).joined(separator: ", "))
            .accessibilityAddTraits(.isButton)
        }
        .buttonStyle(PressableStyle())
        .accessibilityIdentifier("resource.file")
    }
}

/// Series Numbers by Book, comparable so a screen can observe them.
struct SeriesNumberMap: Equatable, Sendable {
    let values: [Int: (Double, Double?)]

    static func == (a: SeriesNumberMap, b: SeriesNumberMap) -> Bool {
        a.values.count == b.values.count && a.values.allSatisfy { key, value in
            guard let other = b.values[key] else { return false }
            return other.0 == value.0 && other.1 == value.1
        }
    }
}

/// Text a description holds, which may be HTML, as the reader sees it.
enum PlainText {
    static func from(_ text: String) -> String {
        guard text.contains("<") else { return text }
        var plain = text
        for (tag, replacement) in [("<br>", "\n"), ("<br/>", "\n"), ("<br />", "\n"), ("</p>", "\n\n"), ("</li>", "\n")] {
            plain = plain.replacingOccurrences(of: tag, with: replacement, options: .caseInsensitive)
        }
        plain = plain.replacingOccurrences(of: "<[^>]+>", with: "", options: .regularExpression)
        for (entity, character) in [("&amp;", "&"), ("&lt;", "<"), ("&gt;", ">"), ("&quot;", "\""), ("&#39;", "'"), ("&nbsp;", " ")] {
            plain = plain.replacingOccurrences(of: entity, with: character)
        }
        return plain.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/// Expands or collapses a long description.
struct ShowMoreButton: View {
    @Binding var expanded: Bool
    let identifier: String

    var body: some View {
        Button(expanded ? String(localized: "Show less") : String(localized: "Show more")) {
            withAnimation(.easeInOut(duration: 0.25)) { expanded.toggle() }
        }
        .font(.geist(.subheadline, weight: .semibold))
        .foregroundStyle(Theme.primary)
        .accessibilityIdentifier(identifier)
    }
}

/// Tabs over a list of tags in a Library with tag namespaces, as the web
/// shows them: the plain tags, each namespace, and in a picker, every tag.
/// Counts follow the search.
struct TagScopeTabs: View {
    struct Tab: Identifiable {
        let scope: TagScope
        let label: String
        var count: Int?
        var id: TagScope { scope }
    }

    let tabs: [Tab]
    @Binding var scope: TagScope

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(tabs) { tab in
                    let on = tab.scope == scope
                    Button { scope = tab.scope } label: {
                        HStack(spacing: 6) {
                            Text(verbatim: tab.label)
                                .font(.geist(.subheadline, weight: .medium))
                            if let count = tab.count {
                                Text(verbatim: "\(count)")
                                    .font(.geist(.caption))
                                    .monospacedDigit()
                                    .opacity(0.7)
                            }
                        }
                        .foregroundStyle(on ? Theme.primaryForeground : Theme.foreground)
                        .padding(.horizontal, 14)
                        .frame(minHeight: 36)
                        .background(on ? Theme.primary : Theme.secondary, in: Capsule())
                        .frame(minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(tab.count.map { String(localized: "\(tab.label), \(Counts.tags($0))") } ?? tab.label)
                    .accessibilityAddTraits(on ? .isSelected : [])
                    .accessibilityIdentifier(TagScopeTabs.identifier(tab.scope))
                }
            }
            .padding(.horizontal, GridLayout.margin)
        }
    }

    static func identifier(_ scope: TagScope) -> String {
        switch scope {
        case .all: "tags.scope.all"
        case .plain: "tags.scope.plain"
        case .namespace(let namespace): "tags.scope.\(namespace)"
        }
    }
}
