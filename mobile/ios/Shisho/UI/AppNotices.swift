import SwiftUI

/// What the user has to know whichever tab they're on: how far a long
/// download of the library has got, why the device's copy can't be brought
/// up to date (as the app or the server being too old), changes the server
/// refused, and accounts signed out or replaced.
/// Each tab's first screen shows it at its top.
struct AppNotices: View {
    @Environment(AppModel.self) private var model
    @State private var notes: [JournalNote]?

    /// Anything to say, so a screen with nothing to say keeps no gap.
    private var showsAny: Bool {
        let syncing = switch model.syncStatus {
        case .idle, .offline: false
        default: true
        }
        return syncing || model.downloadProgress != nil || model.endedSignIn != nil || model.replacedAccountNotice?.accountID == model.session?.account.id
            || !(notes ?? []).isEmpty
    }

    var body: some View {
        VStack(spacing: 10) {
            if let progress = model.downloadProgress {
                DownloadProgressBanner(progress: progress)
            }
            SyncBanner()
            if let ended = model.endedSignIn {
                EndedSignInBanner(account: ended, serverReplaced: model.serverReplacedAccountID == ended.id,
                                  signIn: { model.switchAccount(to: ended.id) }, dismiss: model.dismissEndedSignIn)
            }
            if let notice = model.replacedAccountNotice, notice.accountID == model.session?.account.id {
                ReplacedAccountBanner(removedChanges: notice.removedChanges) { model.dismissReplacedAccountNotice() }
            }
            if let notes, !notes.isEmpty {
                JournalNotesBanner(notes: notes) { model.dismissJournalNotes() }
            }
        }
        .padding(.top, showsAny ? 10 : 0)
        .observing(model.session?.store, id: model.session?.account.id ?? "", into: $notes) { db in
            try CatalogStore.journalNotes(db)
        }
    }
}

/// How far a download longer than a page of the feed has got, as the first
/// one after signing in is, so a library still arriving doesn't look like
/// all there is.
struct DownloadProgressBanner: View {
    let progress: FeedProgress

    var body: some View {
        let percent = Percent.text(progress.fraction)
        HStack(alignment: .top, spacing: 12) {
            Icon(.refresh, size: 19)
                .foregroundStyle(Theme.primary)
                .padding(.top, 1)
            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .firstTextBaseline) {
                    Text("Downloading your library")
                        .font(.geist(.subheadline))
                        .foregroundStyle(Theme.foreground)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 8)
                    Text(verbatim: percent)
                        .font(.geist(.subheadline))
                        .foregroundStyle(Theme.mutedForeground)
                        .monospacedDigit()
                        .contentTransition(.numericText())
                }
                ProgressBar(value: progress.fraction)
                    .animation(.easeOut(duration: 0.3), value: progress.fraction)
            }
        }
        .padding(14)
        .cardStyle()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(String(localized: "Downloading your library"))
        .accessibilityValue(percent)
        .accessibilityIdentifier("sync.progress")
    }
}

/// In place of a screen's Books while the first copy of the library
/// downloads, under the banner that says how far it has got, or with a
/// spinner until it can say, as before the first page or from a server
/// that doesn't count.
struct FirstDownloadNotice: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if model.downloadProgress == nil {
            SyncingNotice()
        } else {
            EmptyNotice(title: String(localized: "Your library is on its way"),
                        message: String(localized: "Books appear here once the download finishes."),
                        icon: .library)
        }
    }
}

/// An empty screen while a sync runs, as just after signing in, so it
/// doesn't read as having nothing in it.
struct SyncingNotice: View {
    var body: some View {
        VStack(spacing: 10) {
            ProgressView()
                .controlSize(.large)
            Text("Downloading your library…")
                .font(.geist(.subheadline))
                .foregroundStyle(Theme.mutedForeground)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 56)
        .padding(.horizontal, 32)
        .accessibilityElement(children: .combine)
    }
}

/// The server ended this device's sign-in to another account, and one
/// still signed in took over: says so, with a way to sign in again. A server
/// set up again is a new account once signed in to, as the sign-in screen
/// says too.
struct EndedSignInBanner: View {
    let account: Account
    let serverReplaced: Bool
    let signIn: () -> Void
    let dismiss: () -> Void

    private var text: String {
        let host = account.serverURL.host() ?? account.serverURL.absoluteString
        return serverReplaced
            ? String(localized: "The server at \(host) was set up again, so this device was signed out of \(account.username) there. Sign in again to start fresh on it. Changes this device hadn't sent were for the earlier server, so none go to this one.")
            : String(localized: "This device was signed out of \(account.username) on \(host). Its library is still on this device; sign in again to keep syncing it.")
    }

    var body: some View {
        NoticeCard(
            text: text,
            icon: .userX,
            tint: Theme.primary
        ) {
            HStack(spacing: 16) {
                Button("Sign In", action: signIn)
                    .font(.geist(.subheadline, weight: .semibold))
                    .frame(minHeight: 44)
                    .accessibilityIdentifier("signedOut.signIn")
                Button("Dismiss", action: dismiss)
                    .font(.geist(.subheadline, weight: .semibold))
                    .frame(minHeight: 44)
                    .accessibilityIdentifier("signedOut.dismiss")
            }
        }
        .accessibilityIdentifier("signedOut.notice")
    }
}
