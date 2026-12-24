import SwiftUI

/// Every Book being read, the most recently read first, each opening
/// straight back into the player or reader where it was left.
struct CurrentlyReadingView: View {
    @Environment(AppModel.self) private var model
    @State private var items: [CatalogStore.ContinueItem]?

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                if let items {
                    if items.isEmpty {
                        EmptyNotice(title: String(localized: "Nothing underway"),
                                    message: String(localized: "Books you start appear here."), icon: .bookOpen)
                    } else {
                        ResumeGrid(items: items, width: geometry.size.width, identifier: "currentlyReading.tile")
                            .padding(.top, 8)
                    }
                }
            }
            .miniPlayerClearance()
        }
        .background(Theme.background)
        .refreshable { await model.refresh() }
        .navigationTitle("Currently Reading")
        .navigationBarTitleDisplayMode(.inline)
        .observing(model.session?.store, id: model.session?.account.id ?? "", into: $items) { db in
            try CatalogStore.continueItems(db)
        }
    }
}

/// To Read, in the user's order, which they change by dragging, offline or
/// not. The latest move of each Book wins when it syncs (ADR 0024).
struct ToReadView: View {
    @Environment(AppModel.self) private var model
    @State private var books: [BookSummary]?

    var body: some View {
        Group {
            if let books, books.isEmpty {
                // In a scroll view, so it can still be pulled to refresh.
                ScrollView {
                    EmptyNotice(title: String(localized: "To Read is empty"),
                                message: String(localized: "Books you add to To Read appear here, in the order you choose."), icon: .clock)
                }
            } else {
                List {
                    ForEach(Array((books ?? []).enumerated()), id: \.element.id) { index, book in
                        Button { model.push(.book(book)) } label: {
                            BookRow(book: book, place: index + 1)
                        }
                        .buttonStyle(.plain)
                        .listRowBackground(Theme.background)
                        .accessibilityIdentifier("toRead.row")
                        .accessibilityActions {
                            if index > 0 {
                                Button(String(localized: "Move up")) { move(from: index, to: index - 1) }
                            }
                            if index < (books?.count ?? 0) - 1 {
                                Button(String(localized: "Move down")) { move(from: index, to: index + 1) }
                            }
                            Button(String(localized: "Remove from To Read")) { model.change(.removeFromToRead(book: book.id)) }
                        }
                        .swipeActions {
                            Button(role: .destructive) { model.change(.removeFromToRead(book: book.id)) } label: {
                                Label("Remove", menuIcon: .trash)
                            }
                            .accessibilityIdentifier("toRead.remove")
                        }
                        .contextMenu {
                            if index > 0 {
                                Button { move(from: index, to: 0) } label: { Label("Move to Top", menuIcon: .arrowUp) }
                                    .accessibilityIdentifier("toRead.moveToTop")
                            }
                            if index < (books?.count ?? 0) - 1 {
                                Button { move(from: index, to: (books?.count ?? 1) - 1) } label: {
                                    Label("Move to Bottom", menuIcon: .arrowDown)
                                }
                                .accessibilityIdentifier("toRead.moveToBottom")
                            }
                            Button(role: .destructive) { model.change(.removeFromToRead(book: book.id)) } label: {
                                Label("Remove from To Read", menuIcon: .trash)
                            }
                            .accessibilityIdentifier("toRead.menuRemove")
                        }
                    }
                    .onMove { source, destination in
                        guard let from = source.first else { return }
                        move(from: from, to: destination > from ? destination - 1 : destination)
                    }
                }
                .listStyle(.plain)
                .scrollContentBackground(.hidden)
                .miniPlayerClearance()
            }
        }
        .background(Theme.background)
        .refreshable { await model.refresh() }
        .navigationTitle("To Read")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if (books?.count ?? 0) > 1 {
                ToolbarItem(placement: .topBarTrailing) {
                    EditButton()
                        .font(.geist(.body, weight: .medium))
                        .accessibilityIdentifier("toRead.edit")
                }
            }
        }
        .observing(model.session?.store, id: model.session?.account.id ?? "", into: $books) { db in
            try CatalogStore.toReadBooks(db)
        }
    }

    /// Moves the Book at from to to, recording it as a move after the Book
    /// it now follows, or to the top.
    private func move(from: Int, to: Int) {
        guard let move = ReadingLayer.move(in: books?.map(\.id) ?? [], from: from, to: to) else { return }
        model.change(.moveToRead(book: move.book, after: move.after))
    }
}

/// A Book in a list: its cover, title, and authors, with its place when it
/// has one.
struct BookRow: View {
    let book: BookSummary
    var place: Int?

    var body: some View {
        HStack(spacing: 12) {
            if let place {
                Text(verbatim: "\(place)")
                    .font(.geist(.footnote, weight: .semibold))
                    .monospacedDigit()
                    .foregroundStyle(Theme.mutedForeground)
                    .frame(minWidth: 22)
            }
            CoverView(book: book, width: 44)
                .frame(width: 44)
            VStack(alignment: .leading, spacing: 3) {
                Text(book.title)
                    .font(.geist(.subheadline, weight: .semibold))
                    .foregroundStyle(Theme.foreground)
                    .lineLimit(2)
                if !book.authors.isEmpty {
                    Text(book.authors)
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(1)
                }
            }
            Spacer(minLength: 0)
        }
        .frame(minHeight: 60)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// Every Read-through, the ones underway first, then by when each ended,
/// as the web's Reading History lists them. One holding a change or
/// reading the server hasn't confirmed has a small mark.
struct ReadingHistoryView: View {
    @Environment(AppModel.self) private var model
    @State private var entries: [HistoryEntry]?
    @State private var deleting: HistoryEntry?

    var body: some View {
        Group {
            if let entries, entries.isEmpty {
                // In a scroll view, so it can still be pulled to refresh.
                ScrollView {
                    EmptyNotice(title: String(localized: "No reading history yet"),
                                message: String(localized: "Books you start, finish, or stop reading appear here."), icon: .history)
                }
            } else {
                List {
                    ForEach(entries ?? []) { entry in
                        Button {
                            if let book = entry.book { model.push(.book(book)) }
                        } label: {
                            HistoryRow(entry: entry)
                        }
                        .buttonStyle(.plain)
                        .disabled(entry.book == nil)
                        .listRowBackground(Theme.background)
                        .accessibilityIdentifier("history.row")
                        .swipeActions {
                            Button(role: .destructive) { deleting = entry } label: {
                                Label("Delete", menuIcon: .trash)
                            }
                            .accessibilityIdentifier("history.delete")
                        }
                        .contextMenu {
                            Button(role: .destructive) { deleting = entry } label: {
                                Label("Delete", menuIcon: .trash)
                            }
                            .accessibilityIdentifier("history.menuDelete")
                        }
                        .accessibilityActions {
                            Button(String(localized: "Delete Read-through")) { deleting = entry }
                        }
                    }
                }
                .listStyle(.plain)
                .scrollContentBackground(.hidden)
                .miniPlayerClearance()
            }
        }
        .background(Theme.background)
        .refreshable { await model.refresh() }
        .navigationTitle("Reading History")
        .navigationBarTitleDisplayMode(.inline)
        .alert(String(localized: "Delete this Read-through?"), isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
               presenting: deleting) { entry in
            Button(String(localized: "Delete"), role: .destructive) { model.change(.deleteReadThrough(id: entry.id)) }
                .accessibilityIdentifier("history.delete.confirm")
            Button(String(localized: "Cancel"), role: .cancel) {}
                .accessibilityIdentifier("history.delete.cancel")
        } message: { entry in
            Text(HistoryText.deleteDescription(entry))
        }
        .observing(model.session?.store, id: model.session?.account.id ?? "", into: $entries) { db in
            try CatalogStore.history(db)
        }
        // The feed can replace a Read-through made here with the server's
        // while its confirmation is open, which would then delete nothing:
        // it closes, and the row is there under its new id to delete again.
        .onChange(of: entries?.map(\.id)) { _, ids in
            if let deleting, !(ids ?? []).contains(deleting.id) {
                self.deleting = nil
            }
        }
    }
}

/// A Read-through as Reading History lists it, also used by Reading Stats'
/// Finished page.
struct HistoryRow: View {
    let entry: HistoryEntry

    var body: some View {
        HStack(spacing: 12) {
            Group {
                if let book = entry.book {
                    CoverView(book: book, width: 44)
                } else {
                    RoundedRectangle(cornerRadius: 4, style: .continuous)
                        .fill(Theme.muted)
                        .frame(width: 44, height: 66)
                }
            }
            .frame(width: 44)
            VStack(alignment: .leading, spacing: 3) {
                Text(entry.title)
                    .font(.geist(.subheadline, weight: .semibold))
                    .foregroundStyle(Theme.foreground)
                    .lineLimit(2)
                if !entry.authors.isEmpty {
                    Text(entry.authors)
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(1)
                }
                // Wraps rather than squeezing the days beside a pace.
                FlowLayout(spacing: 6, lineSpacing: 2) {
                    Text(HistoryText.outcome(entry))
                        .font(.geist(.caption, weight: .semibold))
                        .foregroundStyle(StatusStyle.color(HistoryText.status(entry)))
                    Text(HistoryText.days(entry))
                        .font(.geist(.caption))
                        .foregroundStyle(Theme.mutedForeground)
                    if let pace = StatsText.paceLine(entry.pace) {
                        Text(pace)
                            .font(.geist(.caption))
                            .foregroundStyle(Theme.mutedForeground)
                    }
                    if entry.pending {
                        PendingMark()
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .frame(minHeight: 70)
        .contentShape(Rectangle())
        // Said in words, since a combined row drops its mark's label.
        .accessibilityElement(children: .ignore)
        .accessibilityLabel([entry.title, entry.authors, HistoryText.outcome(entry), HistoryText.days(entry),
                             StatsText.paceLine(entry.pace) ?? "", entry.pending ? String(localized: "Not synced yet") : ""]
            .filter { !$0.isEmpty }.joined(separator: ", "))
    }
}

/// How Reading History names a Read-through's outcome and days, as the web's
/// `readThroughOutcomeLabel` and `readThroughDatesLabel` do.
enum HistoryText {
    static func status(_ entry: HistoryEntry) -> String {
        switch entry.outcome {
        case "underway": entry.paused ? "paused" : "currently_reading"
        case "finished": "read"
        default: "did_not_finish"
        }
    }

    static func outcome(_ entry: HistoryEntry) -> String {
        switch entry.outcome {
        case "underway": entry.paused ? String(localized: "Paused") : String(localized: "Reading")
        case "finished": String(localized: "Finished")
        default: String(localized: "Did Not Finish")
        }
    }

    /// What deleting a Read-through takes with it, as the web's
    /// `readThroughDeleteDescription` says.
    static func deleteDescription(_ entry: HistoryEntry) -> String {
        if entry.book == nil {
            return String(localized: "It won't count in your reading history anymore. The reading time recorded during it is deleted too.")
        }
        if entry.outcome == "underway" {
            return String(localized: "It won't count toward this book's history or its Reading Status. The reading time recorded during it is deleted too. Every file opens at the start again, and if starting it took the book off To Read, it goes back to its place there.")
        }
        return String(localized: "It won't count toward this book's history or its Reading Status. The reading time recorded during it is deleted too.")
    }

    static func days(_ entry: HistoryEntry) -> String {
        let begin = entry.beginDay.flatMap(format)
        let end = entry.endDay.flatMap(format)
        if entry.outcome == "underway" {
            return begin.map { String(localized: "Started \($0)") } ?? String(localized: "Start date unknown")
        }
        if let begin, let end { return String(localized: "\(begin) to \(end)") }
        if let end { return String(localized: "Ended \(end), start date unknown") }
        if let begin { return String(localized: "Started \(begin), end date unknown") }
        return String(localized: "Dates unknown")
    }

    /// A day as the web formats it, such as "Mar 1, 2026".
    static func format(_ day: String) -> String? {
        let parts = day.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3 else { return nil }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC") ?? .current
        guard let date = calendar.date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2])) else { return nil }
        return date.formatted(Date.FormatStyle(date: .abbreviated, time: .omitted, timeZone: calendar.timeZone))
    }
}
