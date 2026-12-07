import XCTest
@testable import Shisho

/// The Acknowledgements screen lists everything the app ships under a
/// license that asks to be passed on, each with its license texts. These
/// tests fail when something new ships without an entry, so the screen
/// keeps up without anyone remembering it.
final class AcknowledgementsTests: XCTestCase {
    private let bundle = Bundle(for: ImportedFontStore.self)

    /// Every file in the app's bundle, by its path in it, leaving out the
    /// test bundle the app hosts while these tests run.
    private func bundledFiles() throws -> [String] {
        let root = try XCTUnwrap(bundle.resourceURL).resolvingSymlinksInPath()
        let walk = try XCTUnwrap(FileManager.default.enumerator(at: root, includingPropertiesForKeys: [.isRegularFileKey]))
        return walk.compactMap { item -> String? in
            guard let url = item as? URL, (try? url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true else { return nil }
            let path = String(url.resolvingSymlinksInPath().path.dropFirst(root.path.count + 1))
            return path.hasPrefix("PlugIns/") ? nil : path
        }
    }

    private var sections: [AcknowledgementSection] { Acknowledgements.sections(in: bundle) }

    /// The repository's mobile/ios folder, from this file's own path.
    private var iosFolder: URL { URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent() }

    /// A font, a script, or a stylesheet someone else wrote can only ship
    /// with an entry that accounts for it. When this fails, add one to
    /// Acknowledgements (with its license text in the bundle), or name the
    /// file in ownFiles when it's the app's own.
    func testEveryFontAndScriptTheAppShipsIsAcknowledged() throws {
        let files = try bundledFiles()
        XCTAssertTrue(files.contains("foliate/view.js"), "the walk found the bundle's files")
        let items = sections.flatMap(\.items)
        XCTAssertEqual(Acknowledgements.unclaimed(files, by: items), [])
    }

    func testEveryLicenseTextIsInTheBundle() throws {
        let root = try XCTUnwrap(bundle.resourceURL)
        for item in sections.flatMap(\.items) {
            XCTAssertFalse(item.texts.isEmpty, item.name)
            for path in item.texts {
                let text = try? String(contentsOf: root.appendingPathComponent(path), encoding: .utf8)
                XCTAssertFalse((text ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, "\(item.name): \(path)")
            }
        }
    }

    /// Every Swift package the app resolves, its own dependencies included,
    /// is listed at the version it's pinned to, with the license that
    /// version ships. When this fails after a bump, copy the package's
    /// LICENSE from the build's SourcePackages/checkouts into
    /// Resources/Licenses and change the version.
    func testEverySwiftPackageIsListedAtItsPinnedVersion() throws {
        let resolved = iosFolder.appendingPathComponent("Shisho.xcodeproj/project.xcworkspace/xcshareddata/swiftpm/Package.resolved")
        let data = try XCTUnwrap(try? Data(contentsOf: resolved), "no Package.resolved at \(resolved.path); build the app first")
        let pins = try JSONDecoder().decode(Resolved.self, from: data).pins
        XCTAssertFalse(pins.isEmpty)
        let listed = Dictionary(uniqueKeysWithValues: Acknowledgements.packages.compactMap { item in item.package.map { ($0, item) } })
        XCTAssertEqual(Set(listed.keys), Set(pins.map(\.identity)), "Acknowledgements.packages and Package.resolved name different packages")
        // The packages this build checked out, wherever it ran: its own
        // BUILD_DIR, from ShishoTests/Info.plist, is DerivedData/Build/Products.
        let buildDir = try XCTUnwrap(Bundle(for: Self.self).object(forInfoDictionaryKey: "ShishoBuildDir") as? String)
        let packages = URL(fileURLWithPath: buildDir).deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("SourcePackages")
        let state = try JSONDecoder().decode(WorkspaceState.self, from: Data(contentsOf: packages.appendingPathComponent("workspace-state.json")))
        for pin in pins {
            guard let item = listed[pin.identity] else { continue }
            XCTAssertEqual(item.version, pin.state.version, pin.identity)
            let checkout = try XCTUnwrap(state.object.dependencies.first { $0.packageRef.identity == pin.identity }, "\(pin.identity) isn't checked out")
            XCTAssertEqual(checkout.state.checkoutState?.revision, pin.state.revision, "\(pin.identity)'s checkout isn't the pinned one; build again")
            let folder = packages.appendingPathComponent("checkouts").appendingPathComponent(checkout.subpath)
            let shipped = try XCTUnwrap(["LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING"].lazy
                .compactMap { try? String(contentsOf: folder.appendingPathComponent($0), encoding: .utf8) }.first, "no license in \(folder.path)")
            let committed = try String(contentsOf: iosFolder.appendingPathComponent("Shisho/Resources").appendingPathComponent(item.texts[0]), encoding: .utf8)
            XCTAssertTrue(committed == shipped, "\(item.texts[0]) differs from \(pin.identity) \(pin.state.version ?? "")'s LICENSE")
        }
    }

    func testListsTheFontsWithTheirLicenses() {
        let fonts = sections.first { $0.id == "fonts" }?.items ?? []
        XCTAssertEqual(fonts.map(\.name), ["Atkinson Hyperlegible", "Geist", "Geist Mono", "Libron", "Literata", "Noto Sans",
                                           "Noto Serif", "OpenDyslexic", "Shisho Wordmark", "Shisho Wordmark JP"])
        XCTAssertEqual(fonts.first { $0.name == "Geist Mono" }?.texts, ["GeistMono-OFL.txt"])
        XCTAssertEqual(fonts.first { $0.name == "Literata" }?.texts, ["fonts/literata/OFL.txt"])
        XCTAssertTrue(fonts.allSatisfy { $0.license == "OFL-1.1" })
    }

    func testListsFoliateWithTheLibrariesItBundles() {
        let libraries = sections.first { $0.id == "libraries" }?.items ?? []
        XCTAssertEqual(libraries.map(\.name), ["fflate", "foliate-js", "GRDB", "zip.js"])
        XCTAssertEqual(libraries.first { $0.name == "zip.js" }?.license, "BSD-3-Clause, BSD-2-Clause")
    }

    /// A library vendored later into a folder under foliate's or the
    /// reader's own needs an entry of its own.
    func testAVendoredFileUnderAClaimedFolderIsntClaimed() {
        let files = ["foliate/view.js", "foliate/ui/menu.js", "foliate/ui/vendor/new.js", "ReaderWeb/reader.js", "ReaderWeb/vendor/new.js"]
        XCTAssertEqual(Acknowledgements.unclaimed(files, by: Acknowledgements.reader), ["ReaderWeb/vendor/new.js", "foliate/ui/vendor/new.js"])
    }

    /// A brand font's entry accounts for its own files and not another
    /// font's that starts with its name.
    func testAFontClaimsOnlyItsOwnFiles() {
        let geist = Acknowledgements.brandFonts(["Geist-OFL.txt"])
        XCTAssertEqual(Acknowledgements.unclaimed(["Geist.ttf", "GeistMono.ttf"], by: geist), ["GeistMono.ttf"])
    }

    /// A folder's "/*" claims the files right in it, so a library vendored
    /// into a folder under it still needs its own entry.
    func testAFoldersFilesDontClaimItsSubfolders() {
        let item = Acknowledgement(name: "Lib", license: "MIT", texts: ["lib/LICENSE"], covers: ["lib/*"])
        XCTAssertEqual(Acknowledgements.unclaimed(["lib/a.js", "lib/vendor/b.js", "lib/README.md"], by: [item]), ["lib/vendor/b.js"])
    }

    func testJoinsTheLinesOfAParagraphSoTheScreenWrapsThem() {
        let wrapped = "This app includes FFmpeg, copyright the\nFFmpeg developers, licensed under\nthe LGPL.\n\nOnly its ALAC decoder\nis built."
        XCTAssertEqual(Acknowledgements.readable(wrapped),
                       "This app includes FFmpeg, copyright the FFmpeg developers, licensed under the LGPL.\n\nOnly its ALAC decoder is built.")
    }

    func testJoinsIndentedLinesKeepingTheirIndent() {
        let apache = "      \"License\" shall mean the terms\n      and conditions for use."
        XCTAssertEqual(Acknowledgements.readable(apache), "      \"License\" shall mean the terms and conditions for use.")
    }

    func testJoinsAListItemsHangingIndent() {
        let bsd = "1. Redistributions of source code must retain the above copyright notice, this\n   list of conditions."
        XCTAssertEqual(Acknowledgements.readable(bsd), "1. Redistributions of source code must retain the above copyright notice, this list of conditions.")
    }

    func testJoinsADeeperLineAfterOneThatRanToTheMargin() {
        let note = "[This is the first released version of the Lesser GPL.  It also counts\n as the successor of the GNU Library Public License, version 2, hence\n the version number 2.1.]"
        XCTAssertEqual(Acknowledgements.readable(note),
                       "[This is the first released version of the Lesser GPL.  It also counts as the successor of the GNU Library Public License, version 2, hence the version number 2.1.]")
    }

    func testJoinsAParagraphWhoseFirstLineIsIndented() {
        let gnu = "  The licenses for most software are designed to take away your\nfreedom to share and change it."
        XCTAssertEqual(Acknowledgements.readable(gnu), "  The licenses for most software are designed to take away your freedom to share and change it.")
    }

    /// Lines end only at "\n", "\r\n", or "\r", as on Android, so a page
    /// break in a GNU license stays as it is.
    func testKeepsAFormFeedWithinItsLine() {
        XCTAssertEqual(Acknowledgements.readable("one\u{0C}two"), "one\u{0C}two")
    }

    /// Every pattern a listed entry claims files by matches something the
    /// app ships, so an entry for something no longer bundled doesn't
    /// linger. The brand fonts are left out: they're named from license
    /// files the bundle holds, and claim both a font's spellings.
    func testEveryClaimMatchesABundledFile() throws {
        let listed = Acknowledgements.reader + Acknowledgements.readerFonts
        XCTAssertEqual(Acknowledgements.unmatchedCovers(try bundledFiles(), by: listed), [])
    }

    func testFindsAClaimThatMatchesNothing() {
        let item = Acknowledgement(name: "Lib", license: "MIT", texts: ["lib/LICENSE"], covers: ["lib/*", "gone/"])
        XCTAssertEqual(Acknowledgements.unmatchedCovers(["lib/a.js"], by: [item]), ["gone/"])
    }

    /// A license left behind doesn't keep its entry's claim alive.
    func testALeftoverLicenseDoesntMatchAClaim() {
        let item = Acknowledgement(name: "Lib", license: "MIT", texts: ["vendor/lib.LICENSE"], covers: ["vendor/lib.*"])
        XCTAssertEqual(Acknowledgements.unmatchedCovers(["vendor/lib.LICENSE"], by: [item]), ["vendor/lib.*"])
    }

    func testStartsAListItemBeforeACombiningMark() {
        XCTAssertEqual(Acknowledgements.readable("words\n1. \u{301}second"), "words\n1. \u{301}second")
    }

    func testJoinsAParagraphInCapitals() {
        let disclaimer = "THE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND,\nEXPRESS OR IMPLIED."
        XCTAssertEqual(Acknowledgements.readable(disclaimer), "THE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED.")
    }

    func testKeepsLinesSetApartByIndentHeadingsAndLists() {
        let kept = [
            "                                 Apache License\n                           Version 2.0, January 2004",
            "PREAMBLE\nThe goals of the Open Font License",
            "Permission is granted, subject to the following conditions:\n1) Neither the Font Software nor any\n2) Original or Modified Versions",
            "   (a) You must give\n   (b) You must cause",
            "Some text\n- an item\n* another",
            "Mozilla Public License Version 2.0\n==================================",
            "1. Definitions\n--------------",
            "                  GNU LESSER GENERAL PUBLIC LICENSE\n                       Version 2.1, February 1999",
            "1.1. \"Contributor\"\n    means each individual or legal entity",
        ]
        for text in kept {
            XCTAssertEqual(Acknowledgements.readable(text), text)
        }
    }

    private struct Resolved: Decodable {
        struct Pin: Decodable {
            struct State: Decodable { let version: String?; let revision: String? }
            let identity: String
            let location: String
            let state: State
        }
        let pins: [Pin]
    }

    /// SwiftPM's record of what a build checked out.
    private struct WorkspaceState: Decodable {
        struct Dependency: Decodable {
            struct PackageRef: Decodable { let identity: String }
            struct State: Decodable {
                struct Checkout: Decodable { let revision: String? }
                let checkoutState: Checkout?
            }
            let packageRef: PackageRef
            let state: State
            let subpath: String
        }
        struct Object: Decodable { let dependencies: [Dependency] }
        let object: Object
    }
}
