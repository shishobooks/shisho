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
    /// LICENSE from build/DerivedData/SourcePackages/checkouts into
    /// Resources/Licenses and change the version.
    func testEverySwiftPackageIsListedAtItsPinnedVersion() throws {
        let resolved = iosFolder.appendingPathComponent("Shisho.xcodeproj/project.xcworkspace/xcshareddata/swiftpm/Package.resolved")
        let data = try XCTUnwrap(try? Data(contentsOf: resolved), "no Package.resolved at \(resolved.path); build the app with `mise ios:build` first")
        let pins = try JSONDecoder().decode(Resolved.self, from: data).pins
        XCTAssertFalse(pins.isEmpty)
        let listed = Dictionary(uniqueKeysWithValues: Acknowledgements.packages.compactMap { item in item.package.map { ($0, item) } })
        XCTAssertEqual(Set(listed.keys), Set(pins.map(\.identity)), "Acknowledgements.packages and Package.resolved name different packages")
        for pin in pins {
            guard let item = listed[pin.identity] else { continue }
            XCTAssertEqual(item.version, pin.state.version, pin.identity)
            // The license the pinned version ships, from the checkout of a
            // build by the mise tasks (Xcode's own builds check out elsewhere).
            let checkouts = iosFolder.appendingPathComponent("build/DerivedData/SourcePackages/checkouts")
            guard FileManager.default.fileExists(atPath: checkouts.path) else { continue }
            var folder = URL(string: pin.location)?.lastPathComponent ?? pin.identity
            if folder.hasSuffix(".git") { folder.removeLast(4) }
            let shipped = ["LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING"].lazy
                .compactMap { try? String(contentsOf: checkouts.appendingPathComponent(folder).appendingPathComponent($0), encoding: .utf8) }.first
            guard let shipped else {
                XCTFail("no license in \(checkouts.appendingPathComponent(folder).path)")
                continue
            }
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
        XCTAssertEqual(libraries.first { $0.name == "zip.js" }?.license, "BSD-3-Clause")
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
            struct State: Decodable { let version: String? }
            let identity: String
            let location: String
            let state: State
        }
        let pins: [Pin]
    }
}
