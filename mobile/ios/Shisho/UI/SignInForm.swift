import SwiftUI

/// A sign-in form's scroll view, which keeps the focused field above the
/// keyboard and its bar. Each field's row carries `.id(field)`, and the
/// content is given the visible size, to center the form on an iPad.
struct FormScrollView<Field: Hashable, Content: View>: View {
    /// The keyboard bar's height and a margin under the focused field.
    private static var keyboardBarClearance: CGFloat { 64 }

    let focus: Field?
    @ViewBuilder let content: (CGSize) -> Content

    var body: some View {
        ScrollViewReader { scroller in
            GeometryReader { proxy in
                ScrollView {
                    content(proxy.size)
                }
                .scrollDismissesKeyboard(.interactively)
                // The bar of Previous, Next, and Done floats over the keyboard on
                // iOS 26 rather than being part of it, so the room the keyboard
                // takes doesn't count it: the focused field is kept above it too.
                .safeAreaPadding(.bottom, focus == nil ? 0 : Self.keyboardBarClearance)
                .onChange(of: focus) { _, field in
                    guard let field else { return }
                    // After the keyboard and the room above it have settled.
                    Task {
                        try? await Task.sleep(for: .milliseconds(50))
                        withAnimation(.easeOut(duration: 0.25)) {
                            scroller.scrollTo(field, anchor: UnitPoint(x: 0.5, y: 0.9))
                        }
                    }
                }
            }
        }
    }
}

/// Previous, Next, and Done over the keyboard, moving through a form's
/// fields in order. Previous is disabled on the first field and Next on the
/// last, which the flows read to tell where the focus is.
struct KeyboardBar<Field: Hashable>: ToolbarContent {
    let fields: [Field]
    let focus: FocusState<Field?>.Binding

    var body: some ToolbarContent {
        ToolbarItemGroup(placement: .keyboard) {
            Button { move(by: -1) } label: { Icon(.chevronUp, relativeTo: nil) }
                .disabled(focus.wrappedValue == fields.first)
                .accessibilityLabel("Previous field")
                .accessibilityIdentifier("keyboard.previous")
            Button { move(by: 1) } label: { Icon(.chevronDown, relativeTo: nil) }
                .disabled(focus.wrappedValue == fields.last)
                .accessibilityLabel("Next field")
                .accessibilityIdentifier("keyboard.next")
            Spacer()
            if #available(iOS 26, *) {
                Button(role: .confirm) { focus.wrappedValue = nil }
                    .accessibilityIdentifier("keyboard.done")
            } else {
                Button("Done") { focus.wrappedValue = nil }
                    .fontWeight(.semibold)
                    .accessibilityIdentifier("keyboard.done")
            }
        }
    }

    private func move(by step: Int) {
        guard let current = focus.wrappedValue, let index = fields.firstIndex(of: current) else { return }
        let next = index + step
        if fields.indices.contains(next) {
            focus.wrappedValue = fields[next]
        }
    }
}

/// The sign-in screens' background: a soft glow of the primary color at the
/// top.
struct SignInBackdrop: View {
    var body: some View {
        ZStack(alignment: .top) {
            Theme.background
            RadialGradient(colors: [Theme.primary.opacity(0.16), .clear], center: .top, startRadius: 0, endRadius: 420)
                .frame(height: 520)
        }
        .ignoresSafeArea()
        .accessibilityHidden(true)
    }
}

extension View {
    /// The sign-in screens' background, behind the navigation container
    /// too: the keyboard going down or coming up around a push shows what's
    /// behind the page, the system's black, or gray in the Add Server sheet,
    /// until the page's room catches up with it.
    func signInBackdrop() -> some View {
        modifier(SignInBackdropModifier())
    }
}

private struct SignInBackdropModifier: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 18, *) {
            content
                .background(SignInBackdrop())
                .containerBackground(for: .navigation) { SignInBackdrop() }
        } else {
            content.background(SignInBackdrop())
        }
    }
}

/// A sign-in refused because its password is a temporary one, which signs in
/// only once it's replaced (`PasswordReset`), as it was sent: the new
/// password goes with it to the same server and username, whatever the
/// sign-in form's fields hold by then.
struct PendingPasswordReset: Hashable {
    let server: String
    let username: String
    let password: String
}
