import SwiftUI

extension EnvironmentValues {
    /// The window's horizontal size class, set by `RootView`. A sheet's own
    /// `horizontalSizeClass` is compact even on an iPad's full screen, so
    /// sheets read this one to tell whether the window is wide.
    @Entry var screenSizeClass: UserInterfaceSizeClass?
}

extension UIDevice {
    /// An iPad, at any window size, for what must never change on an
    /// iPhone: a large iPhone in landscape has a regular width too, and an
    /// iPad's narrow window a compact one, so `screenSizeClass` can't say.
    static var isPad: Bool { current.userInterfaceIdiom == .pad }
}

extension View {
    /// A sheet's heights: the ones given on a phone, and on an iPad's
    /// regular width the full form sheet, where a half-height sheet is a
    /// small card at the bottom of a large screen with its content cut off.
    /// Goes on the sheet's content, in place of `presentationDetents`.
    func sheetDetents(_ detents: Set<PresentationDetent>) -> some View {
        modifier(SheetDetents(detents: detents))
    }

    /// The large page sheet on an iPad, for a screen that needs more than
    /// the form sheet that's the default from iPadOS 18. Earlier iPadOS
    /// versions show a page sheet already.
    @ViewBuilder
    func pageSheetOnPad() -> some View {
        if #available(iOS 18.0, *), UIDevice.isPad {
            presentationSizing(.page)
        } else {
            self
        }
    }

    /// The button a reader panel pops over from on an iPad, while it's open
    /// as a popover (`PanelStyle`): a popover from its button leaves the page
    /// in view beside it, where a form sheet would cover it. A popover can't
    /// size itself to a panel that scrolls, so the panel scrolls in a
    /// `FittingScrollView`, which says how tall it is, and height is the
    /// guess the popover opens at. The popover is never taller than the
    /// screen allows; the panel scrolls past that.
    func popoverSource<Panel: View>(isPresented: Binding<Bool>, height: CGFloat,
                                    @ViewBuilder panel: @escaping () -> Panel) -> some View {
        modifier(PadPopover(isPresented: isPresented, height: height, panel: panel))
    }
}

/// How a reader panel, such as its settings, shows: a popover from its
/// button on an iPad's regular width, and a sheet from the reader otherwise.
/// Picked when it opens and kept until it closes, so a window resized or a
/// large iPhone turned with one open doesn't swap it for the other, which
/// would close it. The sheet hangs from the reader rather than the button,
/// so it stays while the reader's bars hide.
enum PanelStyle: Equatable {
    case sheet, popover

    init(_ sizeClass: UserInterfaceSizeClass?) {
        self = sizeClass == .regular ? .popover : .sheet
    }
}

extension Binding where Value == PanelStyle? {
    /// Whether the panel is open in style. Only that presentation closing
    /// closes it: the other one may report itself closed as it gives way.
    func shows(_ style: PanelStyle) -> Binding<Bool> {
        Binding<Bool>(get: { wrappedValue == style }, set: { open in
            if !open, wrappedValue == style { wrappedValue = nil }
        })
    }
}

/// A ScrollView whose popover, if it's in one, is as tall as the panel with
/// all of its content showing, so a short panel has no space left over
/// under it and a long one is as tall as the screen allows. Anything above
/// or below the scroll view in the panel, such as a header, counts too.
struct FittingScrollView<Content: View>: View {
    @Environment(\.popoverFit) private var fit
    @ViewBuilder let content: () -> Content

    var body: some View {
        ScrollView {
            content()
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { fit?.content = $0 }
        }
        // Inside the bars above and below it, which the panel's height
        // less this one counts.
        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { fit?.scroll = $0 }
    }
}

/// The height a popover asks for, from its panel's measurements: the
/// panel less its scroll view, which is the bars and anything else around
/// it, plus all the scroll view's content.
@MainActor @Observable final class PopoverFit {
    private(set) var height: CGFloat
    @ObservationIgnored var panel: CGFloat = 0 { didSet { schedule() } }
    @ObservationIgnored var scroll: CGFloat = 0 { didSet { schedule() } }
    @ObservationIgnored var content: CGFloat = 0 { didSet { schedule() } }
    @ObservationIgnored private var scheduled = false

    init(height: CGFloat) {
        self.height = height
    }

    /// Once the layout pass that changed one measurement has reported the
    /// others: the panel and its scroll view change together, and one
    /// read without the other would ask for the wrong height, then the
    /// next one back, without end.
    private func schedule() {
        guard !scheduled else { return }
        scheduled = true
        Task { @MainActor in
            self.scheduled = false
            self.update()
        }
    }

    private func update() {
        if let fitted = PopoverFit.fittedHeight(panel: panel, scroll: scroll, content: content, asked: height) {
            height = fitted
        }
    }

    /// The height to ask for now, or nil to keep the one asked: nil before
    /// every measurement is in, for a change of a point (layout rounding),
    /// and for more height when the screen already held the popover shorter
    /// than it asked, as a long list's estimated height grows while it
    /// scrolls, which would only resize it for nothing.
    nonisolated static func fittedHeight(panel: CGFloat, scroll: CGFloat, content: CGFloat, asked: CGFloat) -> CGFloat? {
        guard panel > 0, scroll > 0, content > 0 else { return nil }
        let wanted = panel - scroll + content
        guard abs(wanted - asked) > 1 else { return nil }
        if wanted > asked, panel + 1 < asked { return nil }
        return wanted
    }
}

extension EnvironmentValues {
    /// The popover a panel is in, nil in a sheet.
    @Entry var popoverFit: PopoverFit?
}

private struct SheetDetents: ViewModifier {
    @Environment(\.screenSizeClass) private var sizeClass
    let detents: Set<PresentationDetent>

    func body(content: Content) -> some View {
        content.presentationDetents(sizeClass == .regular ? [.large] : detents)
    }
}

private struct PadPopover<Panel: View>: ViewModifier {
    @Binding var isPresented: Bool
    let panel: () -> Panel
    @State private var fit: PopoverFit

    init(isPresented: Binding<Bool>, height: CGFloat, panel: @escaping () -> Panel) {
        _isPresented = isPresented
        self.panel = panel
        _fit = State(initialValue: PopoverFit(height: height))
    }

    func body(content: Content) -> some View {
        content.popover(isPresented: $isPresented, arrowEdge: .top) {
            panel()
                .environment(\.popoverFit, fit)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { fit.panel = $0 }
                .frame(idealWidth: 460, idealHeight: fit.height)
        }
    }
}

extension View {
    /// While unsaved holds, swiping the sheet away asks first, as the web's
    /// forms do, and dismisses it only on Discard Changes. Goes on the
    /// sheet's content. Its own buttons never ask, so Cancel and Save just
    /// close.
    func guardsUnsavedChanges(_ unsaved: Bool) -> some View {
        modifier(UnsavedChangesGuard(unsaved: unsaved))
    }
}

private struct UnsavedChangesGuard: ViewModifier {
    let unsaved: Bool
    @Environment(\.dismiss) private var dismiss
    @State private var asking = false

    func body(content: Content) -> some View {
        content
            .interactiveDismissDisabled(unsaved)
            .background(DismissAttempts { if unsaved { asking = true } })
            .alert(String(localized: "Unsaved Changes"), isPresented: $asking) {
                Button(String(localized: "Discard Changes"), role: .destructive) { dismiss() }
                    .accessibilityIdentifier("unsaved.discard")
                Button(String(localized: "Stay"), role: .cancel) {}
                    .accessibilityIdentifier("unsaved.stay")
            } message: {
                Text("You have unsaved changes. Are you sure you want to leave? Your changes will be lost.")
            }
    }
}

/// Tells of a swipe that tried to dismiss the sheet while dismissing it is
/// turned off, which SwiftUI doesn't. It stands in as the sheet's
/// presentation delegate and hands every call on to SwiftUI's own, which
/// keeps the sheet's binding and interactiveDismissDisabled working.
private struct DismissAttempts: UIViewControllerRepresentable {
    let attempted: () -> Void

    func makeUIViewController(context: Context) -> DelegateProxy {
        DelegateProxy()
    }

    func updateUIViewController(_ proxy: DelegateProxy, context: Context) {
        proxy.attempted = attempted
        // SwiftUI may set its delegate again as the presentation updates.
        proxy.install()
    }

    final class DelegateProxy: UIViewController, UIAdaptivePresentationControllerDelegate {
        var attempted: () -> Void = {}
        /// SwiftUI's delegate, held strongly while this stands in for it,
        /// since the presentation's own reference is weak. It's let go
        /// once the sheet goes, in case it holds the sheet.
        private var original: (any UIAdaptivePresentationControllerDelegate)?

        /// The sheet's presentation: the one of the controller this is in.
        private var presentation: UIPresentationController? {
            var root: UIViewController = self
            while let parent = root.parent { root = parent }
            return root.presentationController
        }

        func install() {
            guard viewIfLoaded?.window != nil, let presentation, presentation.delegate !== self else { return }
            original = presentation.delegate
            presentation.delegate = self
        }

        override func viewDidAppear(_ animated: Bool) {
            super.viewDidAppear(animated)
            install()
        }

        override func viewDidDisappear(_ animated: Bool) {
            super.viewDidDisappear(animated)
            var root: UIViewController = self
            while let parent = root.parent { root = parent }
            guard root.isBeingDismissed || root.presentingViewController == nil else { return }
            if let presentation, presentation.delegate === self { presentation.delegate = original }
            original = nil
        }

        func presentationControllerDidAttemptToDismiss(_ presentation: UIPresentationController) {
            attempted()
            original?.presentationControllerDidAttemptToDismiss?(presentation)
        }

        func presentationControllerShouldDismiss(_ presentation: UIPresentationController) -> Bool {
            original?.presentationControllerShouldDismiss?(presentation) ?? true
        }

        func presentationControllerWillDismiss(_ presentation: UIPresentationController) {
            original?.presentationControllerWillDismiss?(presentation)
        }

        func presentationControllerDidDismiss(_ presentation: UIPresentationController) {
            original?.presentationControllerDidDismiss?(presentation)
        }

        override func responds(to selector: Selector!) -> Bool {
            if super.responds(to: selector) { return true }
            return forwardedOriginal?.responds(to: selector) ?? false
        }

        override func forwardingTarget(for selector: Selector!) -> Any? {
            forwardedOriginal
        }

        /// SwiftUI's delegate, for NSObject's forwarding, which is
        /// nonisolated. UIKit only asks a presentation's delegate on the main
        /// thread; anywhere else there's nothing to forward to.
        private nonisolated var forwardedOriginal: (any UIAdaptivePresentationControllerDelegate)? {
            guard Thread.isMainThread else { return nil }
            // concurrency-exception: checked to be the main thread just above,
            // and NSObject's forwarding methods can't be main actor isolated.
            return MainActor.assumeIsolated { original }
        }
    }
}
