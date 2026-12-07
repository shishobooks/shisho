import Foundation

/// Something the app ships whose license asks to be passed on, with the
/// texts the Acknowledgements screen shows for it: paths in the app's
/// bundle, shown one after another. license is its SPDX id, or several
/// joined.
struct Acknowledgement: Hashable, Sendable, Identifiable {
    let name: String
    var version: String?
    let license: String
    let texts: [String]
    /// The bundled files it accounts for, by their paths in the bundle: a
    /// file, a folder ending in "/" for everything under it, or a prefix
    /// ending in "*" for the files right in that folder whose names start
    /// with it. AcknowledgementsTests fails on a font or script no entry
    /// accounts for.
    var covers: [String] = []
    /// Its identity in Package.resolved, for a Swift package, which
    /// AcknowledgementsTests holds to the version it's pinned to.
    var package: String?

    var id: String { name }
}

/// A heading on the Acknowledgements screen and what's under it.
struct AcknowledgementSection: Identifiable, Sendable {
    let id: String
    let title: LocalizedStringResource
    let items: [Acknowledgement]
}

/// What the Acknowledgements screen lists, from what the app bundles where
/// it can: the fonts are named from their license files. The rest is listed
/// here, and AcknowledgementsTests fails when the bundle or Package.resolved
/// has something none of it accounts for.
enum Acknowledgements {
    /// Every Swift package the app resolves, its own dependencies included,
    /// with its license copied into Resources/Licenses.
    static let packages: [Acknowledgement] = [
        Acknowledgement(name: "GRDB", version: "7.11.1", license: "MIT", texts: ["Licenses/GRDB/LICENSE"], package: "grdb.swift"),
    ]

    /// The web reader's foliate-js, which lays out Reflowable Files, and
    /// the libraries vendored into it, each with its license beside it.
    /// Each folder's files are claimed without its subfolders, so a library
    /// vendored into one later needs an entry of its own. zip.js carries
    /// SJCL's code for encrypted archives, under SJCL's own license.
    static let reader: [Acknowledgement] = [
        Acknowledgement(name: "foliate-js", license: "MIT", texts: ["foliate/LICENSE"], covers: ["foliate/*", "foliate/ui/*"]),
        Acknowledgement(name: "fflate", license: "MIT", texts: ["foliate/vendor/fflate.LICENSE"], covers: ["foliate/vendor/fflate.*"]),
        Acknowledgement(name: "zip.js", license: "BSD-3-Clause, BSD-2-Clause",
                        texts: ["foliate/vendor/zip.js.LICENSE", "foliate/vendor/zip.js.sjcl.LICENSE"], covers: ["foliate/vendor/zip.js*"]),
    ]

    /// The icons' drawings, from lucide-react; Feather's for the ones drawn
    /// from it. `mise ios:icons` writes the license.
    static let lucide = Acknowledgement(name: "Lucide", license: "ISC, MIT", texts: ["Licenses/lucide/LICENSE"])

    /// The app's own files, which need no entry: the reader's page, without
    /// any folder under it.
    static let ownFiles = ["ReaderWeb/*"]

    /// The kinds of file someone else's work ships as. Compiled code comes
    /// in through Swift packages, which Package.resolved names.
    static let checkedExtensions: Set<String> = ["js", "mjs", "css", "html", "wasm", "ttf", "otf", "ttc", "woff", "woff2"]

    static func sections(in bundle: Bundle) -> [AcknowledgementSection] {
        let root = bundle.resourceURL
        let files = root.flatMap { try? FileManager.default.contentsOfDirectory(atPath: $0.path) } ?? []
        return [
            AcknowledgementSection(id: "fonts", title: "Fonts", items: sorted(brandFonts(files) + readerFonts)),
            AcknowledgementSection(id: "icons", title: "Icons", items: [lucide]),
            AcknowledgementSection(id: "libraries", title: "Libraries", items: sorted(packages + reader)),
        ]
    }

    /// The fonts the app's own look is drawn in, each with its license
    /// beside it at the bundle's top as <Font>-OFL.txt, named from it.
    static func brandFonts(_ files: [String]) -> [Acknowledgement] {
        files.compactMap { file in
            guard file.hasSuffix("-OFL.txt") else { return nil }
            let font = String(file.dropLast("-OFL.txt".count))
            // "ShishoWordmarkJP" reads "Shisho Wordmark JP".
            var name = ""
            for character in font {
                if character.isUppercase, name.last?.isLowercase == true { name += " " }
                name.append(character)
            }
            return Acknowledgement(name: name, license: "OFL-1.1", texts: [file], covers: ["\(font).*", "\(font)-*"])
        }
    }

    /// The reader's bundled fonts, the web reader's, each with its license
    /// in its folder.
    static var readerFonts: [Acknowledgement] {
        BundledFont.allCases.map { font in
            Acknowledgement(name: font.name, license: "OFL-1.1", texts: ["fonts/\(font.rawValue)/OFL.txt"], covers: ["fonts/\(font.rawValue)/"])
        }
    }

    /// The fonts and scripts in files, paths in the bundle, that neither an
    /// item nor ownFiles accounts for.
    static func unclaimed(_ files: [String], by items: [Acknowledgement]) -> [String] {
        let patterns = items.flatMap(\.covers) + ownFiles
        return files.filter { file in
            checkedExtensions.contains((file as NSString).pathExtension.lowercased())
                && !patterns.contains { covers($0, file) }
        }.sorted()
    }

    /// The patterns items claim files by that match none of the fonts and
    /// scripts in files, as for an entry whose files are no longer bundled
    /// though its license is.
    static func unmatchedCovers(_ files: [String], by items: [Acknowledgement]) -> [String] {
        let checked = files.filter { checkedExtensions.contains(($0 as NSString).pathExtension.lowercased()) }
        return items.flatMap(\.covers).filter { pattern in !checked.contains { covers(pattern, $0) } }
    }

    private static func covers(_ pattern: String, _ file: String) -> Bool {
        if pattern.hasSuffix("/") { return file.hasPrefix(pattern) }
        if pattern.hasSuffix("*") {
            let prefix = pattern.dropLast()
            return file.hasPrefix(prefix) && !file.dropFirst(prefix.count).contains("/")
        }
        return file == pattern
    }

    private static func sorted(_ items: [Acknowledgement]) -> [Acknowledgement] {
        items.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }

    /// text with each paragraph's lines joined, since license files break
    /// their lines for 80 columns and a phone wraps them again, leaving
    /// every other line short. A line stays apart where its indent differs
    /// from the one before (a centered title, a term above its definition),
    /// unless the one before ran to the margin, as a paragraph's wrapped
    /// lines do whichever of them is indented, or it sits deeper under a
    /// list item; after a short heading in capitals; where it starts a list
    /// item; and beside a rule of "=" or "-" that underlines a heading.
    /// Only spaces change. As Android's Acknowledgements.readable, so both
    /// apps show the same text: lines end only at "\n", "\r\n", or "\r",
    /// digits and spaces are ASCII's, and lengths count UTF-16 units, as
    /// Kotlin's do.
    static func readable(_ text: String) -> String {
        let lines = text.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
            .split(separator: "\n", omittingEmptySubsequences: false)
        // "1.", "1)", "(a)", "a)", "-", "*", or "•" and a space.
        // Matched by scalar, as Kotlin's regexes match, so a combining mark
        // after the space doesn't hide it.
        let listItem = /^\s*(\d+[.)]|\(?[a-z0-9]{1,3}\)|[-*•])\s/.asciiOnlyDigits().asciiOnlyWhitespace().matchingSemantics(.unicodeScalar)
        var out = ""
        for (index, line) in lines.enumerated() {
            let previous = index > 0 ? lines[index - 1] : nil
            let joins = previous.map { previous in
                !isBlank(previous) && !isBlank(line) && !isRule(previous) && !isRule(line)
                    && (indent(previous) == indent(line) || ranToMargin(previous)
                        || (indent(line) > indent(previous) && previous.firstMatch(of: listItem) != nil))
                    && !isHeading(previous) && line.firstMatch(of: listItem) == nil
            } ?? false
            if index > 0 { out += joins ? " " : "\n" }
            out += joins ? line.trimmingCharacters(in: .whitespaces) : String(line.reversed().drop(while: \.isWhitespace).reversed())
        }
        return out
    }

    private static func isBlank(_ line: Substring) -> Bool { line.allSatisfy(\.isWhitespace) }

    private static func indent(_ line: Substring) -> Int { line.prefix(while: \.isWhitespace).count }

    /// A line long enough that the file wrapped it, so the next one goes on
    /// with it.
    private static func ranToMargin(_ line: Substring) -> Bool {
        line.utf16.count - line.reversed().prefix(while: \.isWhitespace).count >= 60
    }

    /// Longer lines in capitals are a disclaimer's, wrapped like any other.
    private static func isHeading(_ line: Substring) -> Bool {
        !line.contains(where: \.isLowercase) && line.trimmingCharacters(in: .whitespaces).count <= 30
    }

    private static func isRule(_ line: Substring) -> Bool {
        !isBlank(line) && line.trimmingCharacters(in: .whitespaces).allSatisfy { "=-_*~".contains($0) }
    }
}
