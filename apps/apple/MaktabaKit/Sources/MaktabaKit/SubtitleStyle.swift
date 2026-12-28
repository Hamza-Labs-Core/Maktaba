import AVFoundation
import CoreMedia
import CoreText
import Foundation

/// The font a person picked for subtitles, kept on this device (`storageKey`). `marks` is
/// Maktaba Tashkeel, which adds the vowel marks to Arabic by itself. It guesses them, so it is
/// off until picked, and the Quran is never drawn in it (`SubtitleStyle`).
public enum SubtitleFont: String, CaseIterable, Identifiable, Sendable {
    case standard
    case marks

    public static let storageKey = "playback.subtitle_font"

    public var id: String { rawValue }

    public static func stored(in defaults: UserDefaults = .standard) -> SubtitleFont {
        defaults.string(forKey: storageKey).flatMap(SubtitleFont.init(rawValue:)) ?? .standard
    }

    public var label: String { label(AppLanguage.locale) }

    func label(_ locale: Locale) -> String {
        switch self {
        case .standard: kit("Standard", locale)
        case .marks: kit("With vowel marks (automatic)", locale)
        }
    }

    /// The setting's name, and the line under it.
    public static var title: String { title(AppLanguage.locale) }
    public static var hint: String { hint(AppLanguage.locale) }

    static func title(_ locale: Locale) -> String { kit("Subtitle font", locale) }
    static func hint(_ locale: Locale) -> String {
        kit("Adds vowel marks to Arabic subtitles. They are guessed, so some are wrong. Quran verses the home recognises are left without them. Used from the next video you open.", locale)
    }
}

/// How AVPlayer draws a stream's subtitles: `AVPlayerItem.textStyleRules`.
public enum SubtitleStyle {
    /// Maktaba Tashkeel (tools/fonts/bake_tashkeel.py), a resource of the Player and TV apps.
    static let marksFile = "MaktabaTashkeel"
    static let marksFamily = "Maktaba Tashkeel"
    /// What the Quran's cues are drawn in beside it: the brand's body font, which adds nothing.
    static let plainFamily = "IBM Plex Sans Arabic"

    /// Draws `item`'s subtitles at `scale` of the usual size, in `font`. The font of the marks
    /// is used only when the home sets the Quran's cues apart in this stream (`quranMarked`),
    /// and when both it and the plain font are there to draw with.
    @MainActor public static func apply(to item: AVPlayerItem, font: SubtitleFont = .standard, scale: Double = 1,
                                        quranMarked: Bool) {
        let marks = font == .marks && quranMarked && Brand.registerFonts() && marksRegistered
        item.textStyleRules = rules(marks: marks, scale: scale)
    }

    /// nil: as the system draws them.
    static func rules(marks: Bool, scale: Double) -> [AVTextStyleRule]? {
        var all: [String: Any] = [:]
        if scale != 1 { all[kCMTextMarkupAttribute_RelativeFontSize as String] = Int((scale * 100).rounded()) }
        if marks { all[kCMTextMarkupAttribute_FontFamilyName as String] = marksFamily }
        guard !all.isEmpty else { return nil }
        guard let every = AVTextStyleRule(textMarkupAttributes: all) else { return nil }
        guard marks else { return [every] }
        // the streaming service writes the Quran's cues as <c.quran>…</c>. Without this rule
        // they would get guessed marks: no rule, no font.
        guard let quran = AVTextStyleRule(textMarkupAttributes: [kCMTextMarkupAttribute_FontFamilyName as String: plainFamily],
                                          textSelector: ".quran") else { return rules(marks: false, scale: scale) }
        return [every, quran]
    }

    /// Registers the font for this process, once; false in an app that does not carry it.
    private static let marksRegistered: Bool = {
        guard let url = Bundle.main.url(forResource: marksFile, withExtension: "woff2") else { return false }
        return register(url)
    }()

    static func register(_ url: URL) -> Bool {
        var error: Unmanaged<CFError>?
        if CTFontManagerRegisterFontsForURL(url as CFURL, .process, &error) { return true }
        let code = error.map { CFErrorGetCode($0.takeRetainedValue()) } ?? 0
        if code == CTFontManagerError.alreadyRegistered.rawValue { return true }
        Log.ui.error("the subtitle font did not register (\(code))")
        return false
    }
}
