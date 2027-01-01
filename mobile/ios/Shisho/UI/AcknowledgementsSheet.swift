import SwiftUI

/// What the app ships under licenses that ask to be passed on: the fonts,
/// the icons, and the libraries, each opening its license in full. Over the
/// account sheet, as the diagnostics are.
struct AcknowledgementsSheet: View {
    @Environment(\.dismiss) private var dismiss
    /// Read from the bundle once, since it never changes while the app runs.
    private static let sections = Acknowledgements.sections(in: .main)

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Shisho is made with these open-source projects. Tap one to read its license.")
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                        .fixedSize(horizontal: false, vertical: true)
                    ForEach(Self.sections) { section in
                        Text(section.title)
                            .font(.geist(.footnote, weight: .semibold))
                            .foregroundStyle(Theme.mutedForeground)
                            .padding(.top, 16)
                            .padding(.leading, 4)
                            .accessibilityAddTraits(.isHeader)
                        VStack(spacing: 0) {
                            ForEach(Array(section.items.enumerated()), id: \.element.id) { index, item in
                                if index > 0 {
                                    Divider().overlay(Theme.border)
                                }
                                row(item)
                            }
                        }
                        .cardStyle()
                    }
                }
                .padding(20)
                .frame(maxWidth: 520)
                .frame(maxWidth: .infinity)
            }
            .background(Theme.background)
            .presentationBackground(Theme.background)
            .navigationTitle("Acknowledgements")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                        .font(.geist(.body, weight: .semibold))
                        .accessibilityIdentifier("acknowledgements.done")
                }
            }
            .navigationDestination(for: Acknowledgement.self) { item in
                LicenseView(item: item)
            }
        }
        .tint(Theme.primary)
        .presentationDragIndicator(.visible)
    }

    private func row(_ item: Acknowledgement) -> some View {
        NavigationLink(value: item) {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: item.name)
                        .font(.geist(.subheadline))
                        .foregroundStyle(Theme.foreground)
                    Group {
                        if let version = item.version {
                            Text("\(version) · \(item.license)")
                        } else {
                            Text(verbatim: item.license)
                        }
                    }
                    .font(.geist(.footnote))
                    .foregroundStyle(Theme.mutedForeground)
                    .lineLimit(1)
                }
                Spacer(minLength: 8)
                Icon(.chevronRight, size: 16, relativeTo: .subheadline)
                    .foregroundStyle(Theme.mutedForeground)
                    .accessibilityHidden(true)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("acknowledgements.item.\(item.name)")
    }
}

/// One item's license texts in full, one after another, as the app bundles
/// them.
private struct LicenseView: View {
    let item: Acknowledgement
    @State private var text = ""

    var body: some View {
        ScrollView {
            Text(verbatim: text)
                .font(.geist(.caption))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
        }
        .background(Theme.card, in: RoundedRectangle(cornerRadius: Theme.radius, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.radius, style: .continuous).strokeBorder(Theme.border))
        .accessibilityIdentifier("acknowledgements.text")
        .padding([.horizontal, .bottom], 20)
        .padding(.top, 8)
        .frame(maxWidth: 720)
        .frame(maxWidth: .infinity)
        .background(Theme.background)
        .navigationTitle(Text(verbatim: item.name))
        .navigationBarTitleDisplayMode(.inline)
        .task(id: item) {
            let root = Bundle.main.resourceURL
            text = item.texts.compactMap { path in
                root.flatMap { try? String(contentsOf: $0.appendingPathComponent(path), encoding: .utf8) }
                    .map { Acknowledgements.readable($0.trimmingCharacters(in: .newlines)) }
            }
            .joined(separator: "\n\n")
        }
    }
}
