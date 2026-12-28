#if os(macOS)
import AVFoundation
import CoreMedia
import Foundation
import Testing
import MaktabaKit
@testable import Maktaba_Player_Mac

/// Profile → Playback's Subtitle size and Subtitle font reach the player. The size was kept
/// and shown, and nothing read it. Shared Player code. Serialized: they share the app's store.
@MainActor @Suite(.serialized) struct SubtitleSettings {
    private func withSettings(_ body: () throws -> Void) rethrows {
        let s = PlaybackPreferences.shared
        let was = (s.subtitleSize, s.subtitleFont)
        defer { (s.subtitleSize, s.subtitleFont) = was }
        try body()
    }

    private func item() -> AVPlayerItem { AVPlayerItem(url: URL(string: "http://127.0.0.1:9/stream/s/manifest.m3u8")!) }

    @Test func theSizeReachesThePlayer() throws {
        try withSettings {
            let home = URL(string: "http://127.0.0.1:9")!
            let playback = Playback(client: APIClient(home: home, tokens: TokenStore(app: "test.mac.subs", home: home)))
            PlaybackPreferences.shared.subtitleFont = .marks
            PlaybackPreferences.shared.subtitleSize = .large
            let large = item()
            playback.styleSubtitles(of: large)
            let rules = try #require(large.textStyleRules)
            #expect(rules.count == 1, "no session said the Quran is set apart: the usual font")
            #expect(rules[0].textMarkupAttributes[kCMTextMarkupAttribute_RelativeFontSize as String] as? Int == 130)
        }
    }

    /// The app carries the font: a stream that sets the Quran apart is drawn in it, but for the
    /// Quran's cues.
    @Test func theAppCarriesTheFont() throws {
        let item = item()
        SubtitleStyle.apply(to: item, font: .marks, quranMarked: true)
        let rules = try #require(item.textStyleRules)
        #expect(rules.map(\.textSelector) == [nil, ".quran"])
        #expect(Bundle.main.url(forResource: "OFL-MaktabaTashkeel", withExtension: "txt") != nil)
    }

    @Test func theChoiceIsKept() {
        let name = "maktaba.subtitles.mac.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defer { defaults.removePersistentDomain(forName: name) }
        let s = PlaybackPreferences(defaults: defaults)
        #expect(s.subtitleFont == .standard)
        s.subtitleFont = .marks
        #expect(PlaybackPreferences(defaults: defaults).subtitleFont == .marks)
        #expect(PlaybackPreferences.Key.all.contains(SubtitleFont.storageKey))
    }
}
#endif
