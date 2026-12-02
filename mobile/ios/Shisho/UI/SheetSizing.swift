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
