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

    /// What AVPlayer itself makes of a stream with one line inside `<c.quran>` and the same line
    /// outside it: the font of the marks on the second only.
    @Test func thePlayerKeepsTheQuranOutOfTheMarksFont() async throws {
        let home = try MockHome()
        home.subtitles = """
        WEBVTT
        X-TIMESTAMP-MAP=MPEGTS:126000,LOCAL:00:00:00.000

        00:00:00.000 --> 99:00:00.000 line:20%
        ثم ننتقل إلى الدرس

        00:00:00.000 --> 99:00:00.000 line:70%
        <c.quran>الحمد لله رب العالمين</c>

        """
        try home.start()
        defer { home.stop() }
        let item = AVPlayerItem(url: try #require(URL(string: "\(home.url)/stream/s1/manifest.m3u8")))
        SubtitleStyle.apply(to: item, font: .marks, quranMarked: true)
        let heard = Heard()
        let output = AVPlayerItemLegibleOutput(mediaSubtypesForNativeRepresentation: [])
        output.textStylingResolution = .sourceAndRulesOnly
        output.setDelegate(heard, queue: .main)
        item.add(output)
        let player = AVPlayer(playerItem: item)
        player.isMuted = true
        defer { player.pause() }
        let group = try #require(try await item.asset.loadMediaSelectionGroup(for: .legible))
        item.select(try #require(group.options.last), in: group)
        player.play()
        for _ in 0 ..< 200 where heard.families.count < 2 { try await Task.sleep(for: .milliseconds(100)) }
        #expect(heard.families["ثم ننتقل إلى الدرس"] == ["Maktaba Tashkeel"], "\(heard.families)")
        #expect(heard.families["الحمد لله رب العالمين"] == ["IBM Plex Sans Arabic"], "\(heard.families)")
    }

    /// The font families each line of the player's subtitles came with.
    private final class Heard: NSObject, AVPlayerItemLegibleOutputPushDelegate {
        var families: [String: Set<String>] = [:]

        func legibleOutput(_ output: AVPlayerItemLegibleOutput, didOutputAttributedStrings strings: [NSAttributedString],
                           nativeSampleBuffers: [Any], forItemTime itemTime: CMTime) {
            for s in strings {
                var found: Set<String> = []
                s.enumerateAttribute(.init(kCMTextMarkupAttribute_FontFamilyName as String), in: NSRange(location: 0, length: s.length)) { v, _, _ in
                    found.insert(v as? String ?? "none")
                }
                families[s.string] = found
            }
        }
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
