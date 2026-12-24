import Foundation

/// Keeps a swipe along the bottom of the screen, out of the app or back into
/// it, from changing tabs. The tab bar sits just above the home indicator, so
/// a thumb heading for it can come down on a tab, and iOS can still hand the
/// app that tap as it goes. A tap while the app isn't in front, or in the
/// moment after it's back from the background, is ignored, and one made just
/// before it leaves is undone, so the app comes back as it was. Times are
/// `systemUptime`, as the readers time touches, which a clock change can't
/// move.
struct TabTapGuard {
    /// The tab showing and each tab's pages.
    struct State: Equatable {
        var tab: AppTab
        var navigation: TabNavigation
    }

    /// How long a tap and the app leaving, or the app coming back and a
    /// tap, can be apart and still be one swipe.
    static let window: TimeInterval = 0.5

    private var inFront = true
    private var inBackground = false
    private var cameBack: TimeInterval?
    private var last: (before: State, after: State, at: TimeInterval)?

    /// Whether a tap on the tab bar at now counts.
    func allows(at now: TimeInterval) -> Bool {
        inFront && cameBack.map { now - $0 >= Self.window } ?? true
    }

    /// A tap that counted, which changed the tabs from before to after.
    mutating func tapped(from before: State, to after: State, at now: TimeInterval) {
        last = (before, after, now)
    }

    /// The app is leaving the screen, showing current: what to go back to,
    /// if a tap just changed it and nothing has changed it since.
    mutating func resigned(at now: TimeInterval, showing current: State) -> State? {
        inFront = false
        defer { last = nil }
        guard let last, now - last.at < Self.window, current == last.after else { return nil }
        return last.before
    }

    /// The app is off the screen, not just behind Control Center or an alert,
    /// so coming back is a swipe that can land on a tab.
    mutating func enteredBackground() {
        inBackground = true
    }

    /// The app is back in front: taps count again, once the window has
    /// passed if it was in the background.
    mutating func becameActive(at now: TimeInterval) {
        inFront = true
        if inBackground { cameBack = now }
        inBackground = false
    }

    /// The last tap can't be undone, as when another account takes over,
    /// whose pages the tabs had before it aren't.
    mutating func forget() {
        last = nil
    }
}
