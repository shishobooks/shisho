import SwiftUI

extension EnvironmentValues {
    /// The window's horizontal size class, set by `RootView`. A sheet's own
    /// `horizontalSizeClass` is compact even on an iPad's full screen, so
    /// sheets read this one to tell an iPad from a phone.
    @Entry var screenSizeClass: UserInterfaceSizeClass?
}

extension View {
    /// A sheet's heights: the ones given on a phone, and on an iPad's
    /// regular width the full form sheet, where a half-height sheet is a
    /// small card at the bottom of a large screen with its content cut off.
    /// Goes on the sheet's content, in place of `presentationDetents`.
    func sheetDetents(_ detents: Set<PresentationDetent>) -> some View {
        modifier(SheetDetents(detents: detents))
    }

    /// A panel that's a sheet on a phone and a popover on an iPad's regular
    /// width, as the reader's settings are: a popover from its button leaves
    /// the page in view beside it, where a form sheet would cover it. Goes on
    /// the view presenting the sheet, with `popoverSource` on the button.
    func sheetOnPhone<Panel: View>(isPresented: Binding<Bool>, @ViewBuilder panel: @escaping () -> Panel) -> some View {
        modifier(PhoneSheet(isPresented: isPresented, panel: panel))
    }

    /// The button a `sheetOnPhone` panel pops over from on an iPad. A
    /// popover can't size itself to a panel that scrolls, so the panel
    /// scrolls in a `FittingScrollView`, which says how tall it is, and
    /// height is the guess the popover opens at. The popover is never
    /// taller than the screen allows; the panel scrolls past that.
    func popoverSource<Panel: View>(isPresented: Binding<Bool>, height: CGFloat,
                                    @ViewBuilder panel: @escaping () -> Panel) -> some View {
        modifier(PadPopover(isPresented: isPresented, height: height, panel: panel))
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
        guard panel > 0, scroll > 0, content > 0 else { return }
        let wanted = panel - scroll + content
        // A point either way is layout rounding, not a change.
        if abs(wanted - height) > 1 { height = wanted }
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

private struct PhoneSheet<Panel: View>: ViewModifier {
    @Environment(\.screenSizeClass) private var sizeClass
    @Binding var isPresented: Bool
    let panel: () -> Panel

    func body(content: Content) -> some View {
        content.sheet(isPresented: Binding(get: { isPresented && sizeClass != .regular }, set: { isPresented = $0 })) {
            panel()
        }
    }
}

private struct PadPopover<Panel: View>: ViewModifier {
    @Environment(\.screenSizeClass) private var sizeClass
    @Binding var isPresented: Bool
    let panel: () -> Panel
    @State private var fit: PopoverFit

    init(isPresented: Binding<Bool>, height: CGFloat, panel: @escaping () -> Panel) {
        _isPresented = isPresented
        self.panel = panel
        _fit = State(initialValue: PopoverFit(height: height))
    }

    func body(content: Content) -> some View {
        content.popover(isPresented: Binding(get: { isPresented && sizeClass == .regular }, set: { isPresented = $0 }),
                        arrowEdge: .top) {
            panel()
                .environment(\.popoverFit, fit)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { fit.panel = $0 }
                .frame(idealWidth: 460, idealHeight: fit.height)
        }
    }
}
