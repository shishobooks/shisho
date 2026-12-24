import XCTest
@testable import Shisho

/// The reader's display settings: the web reader's list, names, ranges, and
/// defaults (app/libraries/readerSettings.ts), kept per installation
/// (#919, #920).
final class ReaderSettingsTests: XCTestCase {
    private func defaults() throws -> UserDefaults {
        try XCTUnwrap(UserDefaults(suiteName: UUID().uuidString))
    }

    func testSystemMatchesTheAppsAppearance() {
        var settings = ReaderSettings()
        XCTAssertEqual(settings.themeChoice, .system)
        settings.appDark = false
        XCTAssertEqual(settings.theme, .light)
        settings.appDark = true
        XCTAssertEqual(settings.theme, .dark)
    }

    /// In the background iOS draws the app in the other appearance too, for
    /// the app switcher, and then back again; following that would flash the
    /// other theme on the way back. Inactive, as under Control Center, the
    /// app is still on screen, so the page follows.
    func testSystemIgnoresTheAppearanceOnlyInTheBackground() {
        var settings = ReaderSettings()
        settings.followApp(dark: true, phase: .active)
        XCTAssertEqual(settings.theme, .dark)
        settings.followApp(dark: false, phase: .background)
        XCTAssertEqual(settings.theme, .dark)
        // Changed while away, as at sunset: taken up as the app comes back,
        // which passes through inactive first.
        settings.followApp(dark: false, phase: .inactive)
        XCTAssertEqual(settings.theme, .light)
    }

    func testAChosenThemeStaysWhateverTheAppearance() {
        var settings = ReaderSettings()
        settings.themeChoice = .sepia
        settings.appDark = true
        XCTAssertEqual(settings.theme, .sepia)
        settings.themeChoice = .light
        XCTAssertEqual(settings.theme, .light)
    }

    /// The web reader's defaults, but for the vertical margins: the app's
    /// readout has room under the page, so its band starts smaller.
    func testTheDefaultsAreTheWebReaders() {
        let settings = ReaderSettings()
        XCTAssertEqual(settings.font, .book)
        XCTAssertEqual(settings.size, 16)
        XCTAssertFalse(settings.forceFontSize)
        XCTAssertEqual(settings.lineSpacing, 1.45)
        XCTAssertEqual(settings.horizontalMargin, 32)
        XCTAssertEqual(settings.verticalMargin, 16)
        XCTAssertTrue(settings.justify)
        XCTAssertEqual(settings.layout, .paginated)
        XCTAssertEqual(settings.pages, .auto)
    }

    /// Each number has the web's range and step.
    func testTheRangesAreTheWebReaders() {
        XCTAssertEqual(ReaderSettings.Numeric.size.range, 10...40)
        XCTAssertEqual(ReaderSettings.Numeric.size.step, 0.5)
        XCTAssertEqual(ReaderSettings.Numeric.lineSpacing.range, 1...2.5)
        XCTAssertEqual(ReaderSettings.Numeric.lineSpacing.step, 0.05)
        XCTAssertEqual(ReaderSettings.Numeric.horizontalMargin.range, 8...120)
        XCTAssertEqual(ReaderSettings.Numeric.horizontalMargin.step, 4)
        XCTAssertEqual(ReaderSettings.Numeric.verticalMargin.range, 0...120)
        XCTAssertEqual(ReaderSettings.Numeric.verticalMargin.step, 4)
    }

    /// The minus and plus buttons move one step, held to the range, and land
    /// on the step exactly, without 0.05's float noise.
    func testASteppedValueStaysOnTheStepAndInRange() {
        XCTAssertEqual(ReaderSettings.Numeric.size.stepped(16, by: 1), 16.5)
        XCTAssertEqual(ReaderSettings.Numeric.size.stepped(10, by: -1), 10)
        XCTAssertEqual(ReaderSettings.Numeric.size.stepped(40, by: 1), 40)
        XCTAssertEqual(ReaderSettings.Numeric.lineSpacing.stepped(1.45, by: 1), 1.5)
        XCTAssertEqual(ReaderSettings.Numeric.lineSpacing.stepped(1.45, by: -1), 1.4)
        XCTAssertEqual(ReaderSettings.Numeric.horizontalMargin.stepped(32, by: 1), 36)
        XCTAssertEqual(ReaderSettings.Numeric.horizontalMargin.stepped(120, by: 1), 120)
        XCTAssertEqual(ReaderSettings.Numeric.verticalMargin.stepped(0, by: -1), 0)
    }

    /// A slider's value lands on the nearest step.
    func testASliderValueSnapsToTheNearestStep() {
        XCTAssertEqual(ReaderSettings.Numeric.lineSpacing.snapped(1.4999999), 1.5)
        XCTAssertEqual(ReaderSettings.Numeric.size.snapped(17.3), 17.5)
        XCTAssertEqual(ReaderSettings.Numeric.horizontalMargin.snapped(33), 32)
        XCTAssertEqual(ReaderSettings.Numeric.verticalMargin.snapped(-3), 0)
    }

    /// How each number reads, as the web's panel shows it.
    func testTheValuesReadAsTheWebShowsThem() {
        XCTAssertEqual(ReaderSettings.Numeric.size.text(16.5), "16.5 px")
        XCTAssertEqual(ReaderSettings.Numeric.size.text(16), "16 px")
        XCTAssertEqual(ReaderSettings.Numeric.lineSpacing.text(1.5), "1.50")
        XCTAssertEqual(ReaderSettings.Numeric.horizontalMargin.text(32), "32 px")
        XCTAssertEqual(ReaderSettings.Numeric.verticalMargin.text(0), "0 px")
    }

    /// Fonts are kept as the web keeps them: "book", a bundled font's id, or
    /// "imported:" and the imported font's id.
    func testFontsAreKeptAsTheWebKeepsThem() throws {
        let encoder = JSONEncoder()
        XCTAssertEqual(String(decoding: try encoder.encode(ReaderFont.book), as: UTF8.self), #""book""#)
        XCTAssertEqual(String(decoding: try encoder.encode(ReaderFont.bundled(.atkinsonHyperlegible)), as: UTF8.self),
                       #""atkinson-hyperlegible""#)
        XCTAssertEqual(String(decoding: try encoder.encode(ReaderFont.imported(3)), as: UTF8.self), #""imported:3""#)
        XCTAssertEqual(ReaderFont(rawValue: "opendyslexic"), .bundled(.openDyslexic))
        XCTAssertEqual(ReaderFont(rawValue: "imported:12"), .imported(12))
        XCTAssertNil(ReaderFont(rawValue: "imported:"))
        XCTAssertNil(ReaderFont(rawValue: "comic-sans"))
    }

    func testEverySettingIsKept() throws {
        let defaults = try defaults()
        var settings = ReaderSettings()
        settings.font = .imported(4)
        settings.size = 21.5
        settings.forceFontSize = true
        settings.lineSpacing = 1.8
        settings.horizontalMargin = 56
        settings.verticalMargin = 40
        settings.justify = false
        settings.themeChoice = .black
        settings.layout = .scrolled
        settings.pages = .one
        settings.appDark = true
        settings.save(defaults)
        var loaded = ReaderSettings.load(defaults)
        // The app's appearance isn't a setting.
        XCTAssertFalse(loaded.appDark)
        loaded.appDark = true
        XCTAssertEqual(loaded, settings)
    }

    /// Earlier builds kept one margin as a percentage of the page's width,
    /// which has no size in pixels to carry over.
    func testAKeptPercentageMarginStartsTheMarginsOver() throws {
        let defaults = try defaults()
        defaults.set(Data(#"{"margins":12,"size":20}"#.utf8), forKey: "reader.settings")
        let older = ReaderSettings.load(defaults)
        XCTAssertEqual(older.horizontalMargin, 32)
        XCTAssertEqual(older.verticalMargin, 16)
        XCTAssertEqual(older.size, 20)
    }

    /// A kept copy lacking a setting, as from an earlier build, or holding
    /// one this build can't use, takes that setting's default and keeps the
    /// others, so a setting that later gains or loses an option never
    /// breaks the reader.
    func testASettingThatCantBeUsedTakesItsDefaultAlone() throws {
        let defaults = try defaults()
        defaults.set(Data(#"{"theme":"sepia","layout":"scrolled"}"#.utf8), forKey: "reader.settings")
        let older = ReaderSettings.load(defaults)
        XCTAssertEqual(older.themeChoice, .system)
        XCTAssertEqual(older.layout, .scrolled)
        XCTAssertEqual(older.size, 16)

        defaults.set(Data(#"""
        {"font":"comic-sans","size":80,"lineSpacing":"wide","horizontalMargin":33,"verticalMargin":200,"justify":"yes",
         "themeChoice":"neon","layout":"scrolled","pages":"three","forceFontSize":true}
        """#.utf8), forKey: "reader.settings")
        let odd = ReaderSettings.load(defaults)
        XCTAssertEqual(odd.font, .book)
        XCTAssertEqual(odd.size, 16)
        XCTAssertEqual(odd.lineSpacing, 1.45)
        // In range, so it's kept, on the nearest step.
        XCTAssertEqual(odd.horizontalMargin, 32)
        XCTAssertEqual(odd.verticalMargin, 16)
        XCTAssertTrue(odd.justify)
        XCTAssertEqual(odd.themeChoice, .system)
        XCTAssertEqual(odd.layout, .scrolled)
        XCTAssertEqual(odd.pages, .auto)
        XCTAssertTrue(odd.forceFontSize)
    }

    /// What the page styles the book with: the web reader's settings, the
    /// theme's colors, and the chosen font's faces at the reader's own
    /// addresses.
    func testThePageGetsEverySettingAndTheFontsFaces() throws {
        var settings = ReaderSettings()
        settings.font = .bundled(.libron)
        settings.size = 18
        settings.forceFontSize = true
        settings.lineSpacing = 1.6
        settings.horizontalMargin = 44
        settings.verticalMargin = 24
        settings.justify = false
        settings.themeChoice = .sepia
        settings.pages = .one
        let face = ReaderFonts.face(for: settings.font, imported: [])
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(settings.script(font: face).utf8)) as? [String: Any])
        XCTAssertEqual(json["theme"] as? String, "sepia")
        XCTAssertEqual(json["fg"] as? String, "#5b4636")
        XCTAssertEqual(json["size"] as? Double, 18)
        XCTAssertEqual(json["forceFontSize"] as? Bool, true)
        XCTAssertEqual(json["lineSpacing"] as? Double, 1.6)
        XCTAssertEqual(json["horizontalMargin"] as? Double, 44)
        XCTAssertEqual(json["verticalMargin"] as? Double, 24)
        XCTAssertEqual(json["justify"] as? Bool, false)
        XCTAssertEqual(json["layout"] as? String, "paginated")
        XCTAssertEqual(json["pages"] as? String, "one")
        let font = try XCTUnwrap(json["font"] as? [String: Any])
        XCTAssertEqual(font["family"] as? String, "Libron")
        XCTAssertEqual(font["fallback"] as? String, "serif")
        let faces = try XCTUnwrap(font["faces"] as? [[String: String]])
        XCTAssertEqual(faces.count, 4)
        XCTAssertEqual(faces.first?["src"], "shisho-reader://app/fonts/libron/Libron-Regular.woff2")
        XCTAssertEqual(faces.first?["format"], "woff2")

        let bookFont = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(ReaderSettings().script(font: nil).utf8)) as? [String: Any])
        XCTAssertTrue(bookFont["font"] is NSNull)
    }

    /// A change restyles the page when the page would look different: not
    /// for the app's appearance under a chosen theme, but always for a new
    /// font, even an imported one removed as it's unchosen, which is gone
    /// from the fonts both before and after (#920).
    func testWhatRestylesThePage() {
        var dark = ReaderSettings()
        dark.themeChoice = .sepia
        var light = dark
        light.appDark = true
        XCTAssertFalse(light.restyles(from: dark, imported: []))

        var system = ReaderSettings()
        system.appDark = true
        XCTAssertTrue(system.restyles(from: ReaderSettings(), imported: []))

        var removed = ReaderSettings()
        removed.font = .imported(3)
        XCTAssertTrue(ReaderSettings().restyles(from: removed, imported: []))

        var bigger = ReaderSettings()
        bigger.size = 18
        XCTAssertTrue(bigger.restyles(from: ReaderSettings(), imported: []))
    }
}
