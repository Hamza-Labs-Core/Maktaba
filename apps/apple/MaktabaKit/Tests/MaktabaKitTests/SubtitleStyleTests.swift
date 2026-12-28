import AVFoundation
import CoreMedia
import CoreText
import Foundation
import Testing
@testable import MaktabaKit

/// The subtitles' size and font (`AVPlayerItem.textStyleRules`): the font that guesses vowel
/// marks never draws the Quran.
@Suite struct SubtitleStyles {
    private let family = kCMTextMarkupAttribute_FontFamilyName as String
    private let size = kCMTextMarkupAttribute_RelativeFontSize as String

    @Test func theUsualSizeAndFontAreTheSystems() {
        #expect(SubtitleStyle.rules(marks: false, scale: 1) == nil)
    }

    @Test func aSizeScalesEveryCue() throws {
        let rules = try #require(SubtitleStyle.rules(marks: false, scale: 1.3))
        #expect(rules.count == 1)
        #expect(rules[0].textSelector == nil)
        #expect(rules[0].textMarkupAttributes[size] as? Int == 130)
        #expect(rules[0].textMarkupAttributes[family] == nil)
    }

    @Test func theMarksFontLeavesTheQuranOut() throws {
        let rules = try #require(SubtitleStyle.rules(marks: true, scale: 0.8))
        #expect(rules.count == 2)
        #expect(rules[0].textMarkupAttributes[family] as? String == "Maktaba Tashkeel")
        #expect(rules[0].textMarkupAttributes[size] as? Int == 80)
        #expect(rules[1].textSelector == ".quran")
        #expect(rules[1].textMarkupAttributes[family] as? String == SubtitleStyle.plainFamily)
    }

    /// The plain font's family is one the apps really register: a verse asked for in a font
    /// that is not there could fall back to the one that adds marks.
    @Test func thePlainFontIsThere() {
        #expect(Brand.registerFonts())
        let font = CTFontCreateWithName(Brand.bodyFont as CFString, 20, nil)
        #expect(CTFontCopyFamilyName(font) as String == SubtitleStyle.plainFamily)
    }

    /// The repo's own file, which the apps bundle, registers under the family the rule names.
    @Test func theFontFileIsTheOneTheRuleNames() throws {
        var root = URL(fileURLWithPath: #filePath)
        for _ in 0..<6 { root.deleteLastPathComponent() }
        let file = root.appending(path: "web/src/assets/fonts/\(SubtitleStyle.marksFile).woff2")
        #expect(SubtitleStyle.register(file))
        #expect(SubtitleStyle.register(file), "a second time is no failure")
        let font = CTFontCreateWithName("MaktabaTashkeel-Regular" as CFString, 20, nil)
        #expect(CTFontCopyFamilyName(font) as String == SubtitleStyle.marksFamily)
    }

    /// Only a stream whose home marks the Quran may use the font: not an older home's, and not
    /// a file played directly, which shows the subtitles inside it.
    @Test(arguments: [
        (#""mode":"transcode","manifest_url":"/m","quran_marked":true"#, true),
        (#""mode":"remux","manifest_url":"/m","quran_marked":true"#, true),
        (#""mode":"transcode","manifest_url":"/m","quran_marked":false"#, false),
        (#""mode":"transcode","manifest_url":"/m""#, false),
        (#""mode":"direct","direct_url":"/d","quran_marked":true"#, false),
        (#""mode":"direct","manifest_url":"/m","quran_marked":true"#, false),
    ]) func onlyAStreamThatSetsTheQuranApart(fields: String, apart: Bool) throws {
        let s = try JSONDecoder().decode(StreamSession.self, from: Data(#"{"session_id":"s",\#(fields)}"#.utf8))
        #expect(s.setsQuranApart == apart)
    }

    /// An app that does not carry the font (this test's process) keeps the usual one, and the
    /// size still counts.
    @MainActor @Test func withoutTheFontTheSizeStillCounts() {
        let item = AVPlayerItem(url: URL(string: "http://127.0.0.1:9/m.m3u8")!)
        SubtitleStyle.apply(to: item, font: .marks, scale: 1.3, quranMarked: true)
        #expect(item.textStyleRules?.count == 1)
        SubtitleStyle.apply(to: item, font: .marks, quranMarked: false)
        #expect(item.textStyleRules == nil)
    }

    @Test func theChoiceIsStandardUntilPicked() {
        let name = "maktaba.subtitles.tests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defer { defaults.removePersistentDomain(forName: name) }
        #expect(SubtitleFont.stored(in: defaults) == .standard)
        defaults.set("marks", forKey: SubtitleFont.storageKey)
        #expect(SubtitleFont.stored(in: defaults) == .marks)
        defaults.set("comic", forKey: SubtitleFont.storageKey)
        #expect(SubtitleFont.stored(in: defaults) == .standard)
    }

    @Test func theWordsAreInArabicToo() {
        let ar = Locale(identifier: "ar")
        #expect(SubtitleFont.title(ar) == "خط الترجمة")
        #expect(SubtitleFont.marks.label(ar) == "مع التشكيل (آلي)")
        #expect(SubtitleFont.standard.label(ar) == "العادي")
        #expect(SubtitleFont.hint(ar) != SubtitleFont.hint(Locale(identifier: "en")))
    }
}
