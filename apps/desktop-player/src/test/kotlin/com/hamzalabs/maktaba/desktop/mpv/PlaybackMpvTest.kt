package com.hamzalabs.maktaba.desktop.mpv

import com.hamzalabs.maktaba.core.api.Capabilities
import com.hamzalabs.maktaba.core.api.Feature
import com.hamzalabs.maktaba.core.playback.PlaybackValues
import com.hamzalabs.maktaba.core.playback.SubtitleColour
import com.hamzalabs.maktaba.core.playback.SubtitleFont
import com.hamzalabs.maktaba.core.playback.SubtitleLanguage
import com.hamzalabs.maktaba.core.playback.SubtitleSize
import com.hamzalabs.maktaba.desktop.watch.FileSubtitle
import com.hamzalabs.maktaba.desktop.watch.SubtitleOption
import com.hamzalabs.maktaba.desktop.watch.SubtitleStyle
import com.hamzalabs.maktaba.desktop.AudioOption
import com.hamzalabs.maktaba.desktop.PlayRequest
import com.hamzalabs.maktaba.desktop.Playback
import com.hamzalabs.maktaba.desktop.Players
import com.hamzalabs.maktaba.desktop.TestHome
import com.hamzalabs.maktaba.desktop.Video
import com.hamzalabs.maktaba.desktop.VideoEvents
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.CopyOnWriteArrayList

/**
 * Story 13.18 with a fake libmpv: the profile asked for follows what the home knows (T04), a
 * direct file that does not play opens once more as a transcode (T05), and a direct file's
 * audio track is switched in the player.
 */
class PlaybackMpvTest {
    private val home = TestHome()
    private val thread = Executors.newSingleThreadExecutor { r -> Thread(r, "test-main").apply { isDaemon = true } }
    private val main = thread.asCoroutineDispatcher()
    private val scope = CoroutineScope(SupervisorJob() + main)
    private val background = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val opened = AtomicInteger()

    private class FakeMpv(val events: VideoEvents, val draws: Boolean = true) : Video {
        val selected: MutableList<Int> = CopyOnWriteArrayList()
        /** The subtitles it was asked to draw (story 13.20), in order; null: off. */
        val subtitles: MutableList<SubtitleOption?> = CopyOnWriteArrayList()
        @Volatile override var started = false
        override fun toggle() {}
        override fun pause() {}
        override fun seek(ms: Long) {}
        override fun sound(volume: Float, muted: Boolean) {}
        @Volatile var disposed = false
        override fun dispose() {
            disposed = true
        }
        override fun selectAudio(index: Int): Boolean {
            selected += index
            return true
        }
        override fun selectSubtitle(option: SubtitleOption?): Boolean {
            if (!draws || option?.kind == SubtitleOption.Kind.Stream) return false
            subtitles += option
            return true
        }
    }

    private val made: MutableList<FakeMpv> = CopyOnWriteArrayList()

    /** The probe's report (story 13.19): HEVC 10-bit in hardware, AV1 in software up to 1080p, 5.1 speakers. */
    private val report = DeviceReport().apply {
        probe = ProbeResult(
            "k",
            listOf(
                ClipResult("hevc", 10, decoded = true, hwdec = "vaapi-copy"),
                ClipResult("av1", 10, decoded = true, hwdec = "no", softwareFps = 20.0),
            ),
            900,
        )
        channels = 6
    }

    private val players = object : Players {
        override val profile = MPV_PROFILE
        override val drawsSubtitles = true
        override fun deviceCaps() = report.json()
        override suspend fun open(url: String, fromMs: Long, autoplay: Boolean, events: VideoEvents): Video {
            // as mpv does: an HLS stream's master is read through the proxy
            if (".m3u8" in url) okhttp3.OkHttpClient().newCall(okhttp3.Request.Builder().url(url).build()).execute().close()
            if (made.isNotEmpty()) holdOpen?.let { gate -> withContext(Dispatchers.IO) { gate.await(10, java.util.concurrent.TimeUnit.SECONDS) } }
            return FakeMpv(events).also { made += it }
        }
    }

    /** When set, a reopen's player is made only once it opens. */
    @Volatile private var holdOpen: java.util.concurrent.CountDownLatch? = null

    /** JavaFX's, as the older engine (story 13.21): the `desktop-player` profile. */
    private val fxMade: MutableList<FakeMpv> = CopyOnWriteArrayList()
    private val fx = Players { _, _, _, events -> FakeMpv(events, draws = false).also { fxMade += it } }

    /** The Player's own settings, where Profile keeps the engine (story 13.21). */
    private val prefs = com.hamzalabs.maktaba.desktop.shell.AppPrefs(com.hamzalabs.maktaba.core.MapStore())

    /** The Player's engines, as Main sets them up: libmpv loaded, the setting read at each video's open. */
    private val engines = Engines(
        emptyMap(),
        load = {
            val lib = java.lang.reflect.Proxy.newProxyInstance(LibMpv::class.java.classLoader, arrayOf(LibMpv::class.java)) { _, _, _ -> null } as LibMpv
            MpvLoad.Loaded(lib, java.io.File("libmpv.so.2"))
        },
        mpv = { players },
        fx = fx,
    ).apply { setting = { prefs.engine } }

    /** Profile → Playback's settings, and what the home has on. */
    @Volatile private var settings = PlaybackValues()
    @Volatile private var features = Capabilities.AllOn

    /** The problem report's lines Playback wrote. */
    private val logged: MutableList<String> = CopyOnWriteArrayList()

    private val playback = Playback(
        home.client, scope, background, signedOut = {}, settings = { settings }, features = { features },
        engine = { engines.players() }, log = { logged += it },
    )

    init {
        home.answer("POST /api/stream/sessions") {
            val n = opened.incrementAndGet()
            TestHome.json("""{"session_id":"s$n","mode":"direct","direct_url":"/stream/s$n.mkv","stream_sig":"SIG$n"}""")
        }
        home.answer("GET /api/videos/v1/subtitles", """{"items":[]}""")
    }

    @After
    fun tearDown() {
        runBlocking(main) { playback.close() }
        home.close()
        thread.shutdown()
    }

    private fun <T> onMain(block: () -> T): T = runBlocking { withContext(main) { block() } }

    private fun until(what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 10_000
        while (!onMain(ok)) {
            if (System.currentTimeMillis() > end) throw AssertionError("never: $what")
            Thread.sleep(20)
        }
    }

    private fun bodies() = home.asked("POST /api/stream/sessions").map { it.body!!.utf8() }

    @Test
    fun aHomeThatKnowsDesktopMpvIsAskedForIt() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv","desktop-player","generic"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        assertTrue(bodies().single(), bodies().single().contains("\"client_profile\":\"desktop-mpv\""))
    }

    @Test
    fun t02_theEngineChosenInProfileAppliesToTheNextVideo() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv","desktop-player"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("v1 playing") { playback.player != null && playback.player === made.singleOrNull() }
        val v1 = made.single()
        // the older engine chosen in Profile while v1 plays: v1's player and session are untouched
        onMain { prefs.chooseEngine(EngineChoice.Older) }
        Thread.sleep(300)
        assertTrue(onMain { playback.player } === v1)
        assertFalse(v1.disposed)
        assertEquals(1, opened.get())
        assertTrue("v1's session was not closed", home.asked("DELETE /api/stream/sessions/s1").isEmpty())
        // a reopen of v1 (a quality cap) keeps v1's engine: libmpv's players and desktop-mpv
        onMain { playback.chooseQuality(com.hamzalabs.maktaba.core.playback.QualityOption(720, 3000)) }
        until("v1 reopened") { made.size == 2 && playback.player === made[1] }
        assertTrue(bodies()[1], bodies()[1].contains("\"client_profile\":\"desktop-mpv\""))
        assertTrue("no JavaFX player for the video playing", fxMade.isEmpty())
        // the next video opens with JavaFX and asks for desktop-player
        onMain { playback.play(PlayRequest("v2", "v2", startSec = 0)) }
        until("v2 playing") { playback.player != null && playback.player === fxMade.singleOrNull() }
        assertTrue(bodies()[2], bodies()[2].contains("\"client_profile\":\"desktop-player\""))
        assertTrue(made[1].disposed)
        // Automatic again: v2 is untouched; the next video is libmpv's, with desktop-mpv
        onMain { prefs.chooseEngine(EngineChoice.Auto) }
        Thread.sleep(300)
        assertEquals(3, opened.get())
        assertFalse(fxMade.single().disposed)
        assertTrue(onMain { playback.player } === fxMade.single())
        onMain { playback.play(PlayRequest("v3", "v3", startSec = 0)) }
        until("v3 playing") { made.size == 3 && playback.player === made[2] }
        assertTrue(bodies()[3], bodies()[3].contains("\"client_profile\":\"desktop-mpv\""))
        assertEquals(1, fxMade.size)
        // the problem report names each video's engine and why
        val log = engines.logLines().joinToString("\n")
        assertTrue(log, log.contains("libmpv, automatic") && log.contains("JavaFX, chosen in Profile"))
    }

    @Test
    fun aFileThatFailsWithTheOlderEngineIsNotForcedToTranscode() {
        // JavaFX's sessions already ask the home to convert: a failure is the watch loop's
        prefs.chooseEngine(EngineChoice.Older)
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null && playback.player === fxMade.singleOrNull() }
        fxMade.single().started = false
        fxMade.single().events.failed("no decoder")
        Thread.sleep(300)
        assertEquals(1, opened.get())
    }

    @Test
    fun anOlderHomeIsAskedForDesktopPlayer() {
        // a home from before story 13.18: its capabilities list no client profiles
        home.answer("GET /api/stream/capabilities", """{"codecs":["h264"],"hwaccel":"none","max_bitrate_kbps":40000,"supported_containers":["mp4"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        assertTrue(bodies().single(), bodies().single().contains("\"client_profile\":\"desktop-player\""))
    }

    @Test
    fun aDirectFileThatFailsOpensOnceAsATranscode() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        made.single().events.failed("no decoder for this stream")
        until("reopened") { opened.get() == 2 && (playback.player as? FakeMpv) === made.getOrNull(1) }
        val second = bodies()[1]
        assertTrue(second, second.contains("\"force_transcode\":true"))
        // a second failure is not reopened again at once: it is the watch loop's to report
        made[1].events.failed("again")
        Thread.sleep(300)
        assertEquals(2, opened.get())
    }

    /** Story 59.05: that transcode waits for a slot too; the file that does not play is no error meanwhile. */
    @Test
    fun aForcedTranscodeWaitsForAHomeWithNoSlotFree() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        home.answer("POST /api/stream/sessions") {
            val n = opened.incrementAndGet()
            if (n == 2) {
                TestHome.json("""{"title":"Another video is being converted","status":503,"code":"transcode_busy"}""", 503)
                    .newBuilder().setHeader("Retry-After", "1").build()
            } else {
                TestHome.json("""{"session_id":"s$n","mode":"direct","direct_url":"/stream/s$n.mp4"}""")
            }
        }
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        made.single().events.failed("no decoder for this stream")
        until("waiting") { playback.waiting != null }
        assertNull(onMain { playback.problem })
        until("reopened") { opened.get() == 3 && (playback.player as? FakeMpv) === made.getOrNull(1) }
        assertNull(onMain { playback.waiting })
        assertNull(onMain { playback.problem })
        assertTrue(bodies()[2], bodies()[2].contains("\"force_transcode\":true"))
    }

    /** Story 13.19 T06: the report goes with desktop-mpv, not on the forced transcode's reopen. */
    @Test
    fun t06_theReportGoesWithDesktopMpvButNotOnAForcedTranscode() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        val first = bodies().single()
        // the codecs this recorded probe did not reach are listed without limits
        assertTrue(first, first.contains(""""device_caps":{"video":[{"codec":"h264"},{"codec":"hevc","max_height":2160,"bit_depth":10,"hardware":true},{"codec":"vp9"},{"codec":"av1","max_height":1080,"bit_depth":10,"hardware":false},{"codec":"mpeg2video"}],"max_audio_channels":6}"""))
        made.single().events.failed("no decoder for this stream")
        until("reopened") { opened.get() == 2 }
        val second = bodies()[1]
        assertTrue(second, second.contains("\"force_transcode\":true"))
        assertFalse(second, second.contains("device_caps"))
    }

    /** T06: an older home (desktop-player) is sent no report, nor is JavaFX's engine. */
    @Test
    fun t06_noReportWithDesktopPlayer() {
        home.answer("GET /api/stream/capabilities", """{"codecs":["h264"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        assertTrue(bodies().single(), bodies().single().contains("\"client_profile\":\"desktop-player\""))
        assertFalse(bodies().single(), bodies().single().contains("device_caps"))
        // JavaFX's players have no report
        assertEquals(null, com.hamzalabs.maktaba.desktop.FxPlayers.deviceCaps())
    }

    /** T06: before the probe has run, a video opens with the profile alone. */
    @Test
    fun beforeTheProbeAVideoOpensWithTheProfileAlone() {
        report.probe = null
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        assertTrue(bodies().single(), bodies().single().contains("\"client_profile\":\"desktop-mpv\""))
        assertFalse(bodies().single(), bodies().single().contains("device_caps"))
    }

    /**
     * Story 13.19 T07: a home whose session body reader refuses device_caps: the stream opens
     * without it on the same open, and the Player sends this home no report again.
     */
    @Test
    fun t07_aHomeThatRefusesTheReportIsAskedAgainWithoutIt() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        home.answer("POST /api/stream/sessions") { r ->
            if (r.body!!.utf8().contains("device_caps")) {
                TestHome.json("""{"type":"https://maktaba.dev/problems/invalid-json","title":"invalid json","status":400,"detail":"json: unknown field \"device_caps\""}""", 400)
            } else {
                val n = opened.incrementAndGet()
                TestHome.json("""{"session_id":"s$n","mode":"direct","direct_url":"/stream/s$n.mkv"}""")
            }
        }
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        assertEquals(null, playback.problem)
        assertEquals(2, bodies().size)
        assertTrue(bodies()[0].contains("device_caps"))
        assertFalse(bodies()[1].contains("device_caps"))
        // the next video: no report sent to this home
        onMain { playback.play(PlayRequest("v2", "v2", startSec = 0)) }
        until("the second plays") { opened.get() == 2 && made.size == 2 }
        assertEquals(3, bodies().size)
        assertFalse(bodies()[2], bodies()[2].contains("device_caps"))
    }

    @Test
    fun aFailureAfterThePictureStartedIsNotTheFiles() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        made.single().started = true
        made.single().events.failed("the relay dropped")
        Thread.sleep(300)
        assertEquals("no transcode for a file that played", 1, opened.get())
    }

    @Test
    fun aDirectFilesAudioTrackIsSwitchedInThePlayer() {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        val tracks = listOf(AudioOption("English", "en", index = 0), AudioOption("العربية", "ar", index = 1))
        made.single().events.ready(60_000, tracks)
        until("tracks offered") { playback.audioOptions.size == 2 }
        onMain { playback.chooseAudio(tracks[1]) }
        until("switched") { playback.audio == tracks[1] }
        assertEquals(listOf(1), made.single().selected)
        assertEquals("no new session for a track", 1, opened.get())
        // the next player of this video (a renewal, a quality change) plays the same track
        assertEquals(1, made.single().events.audioIndex)
    }

    // ---------- story 13.20: subtitles drawn by mpv ----------

    /** A file's own tracks: an Arabic SRT, an English ASS, a PGS, and a forced SRT. */
    private val fileTracks = listOf(
        FileSubtitle("1", null, "ara", "subrip"),
        FileSubtitle("2", "English", "eng", "ass"),
        FileSubtitle("3", null, null, "hdmv_pgs_subtitle"),
        FileSubtitle("4", "Signs", "eng", "subrip", forced = true),
    )

    /** Plays v1 with libmpv's players; its player reports [tracks] once open. */
    private fun playDirect(tracks: List<FileSubtitle> = fileTracks): FakeMpv {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        val p = made.last()
        p.events.subtitleTracks(tracks)
        return p
    }

    @Test
    fun t04_theMenuInDirectPlayAndWhatMpvIsAskedToDraw() {
        home.answer(
            "GET /api/videos/v1/subtitles",
            """{"items":[{"id":7,"language":"en","format":"srt","source":"external"},{"id":8,"language":"ar","format":"vtt","source":"generated"},{"id":9,"language":"ar","format":"srt","source":"embedded"}]}""",
        )
        val p = playDirect()
        until("the menu") { playback.subtitleOptions.size == 5 }
        val menu = onMain { playback.subtitleOptions }
        assertEquals(
            listOf(SubtitleOption.Kind.Home, SubtitleOption.Kind.Home, SubtitleOption.Kind.File, SubtitleOption.Kind.File, SubtitleOption.Kind.File),
            menu.map { it.kind },
        )
        // the home's, through the stream proxy, under the session's path, signed with its stream_sig
        val sidecar = menu[0].url!!
        assertTrue(sidecar, sidecar.startsWith("http://127.0.0.1:") && sidecar.endsWith("/stream/s1/subs/sidecar/en.vtt?sig=SIG1"))
        // Maktaba's transcription is served at the same path, by language
        assertTrue(menu[1].url!!, menu[1].url!!.endsWith("/stream/s1/subs/sidecar/ar.vtt?sig=SIG1"))
        assertEquals(listOf("1", "2", "3"), menu.drop(2).map { it.trackId })
        // subtitles off by default: nothing chosen
        assertEquals(emptyList<SubtitleOption?>(), p.subtitles.toList())

        onMain { playback.chooseSubtitle(menu[2]) }
        onMain { playback.chooseSubtitle(menu[0]) }
        onMain { playback.chooseSubtitle(null) }
        assertEquals(listOf("1", null, null), p.subtitles.map { it?.trackId })
        assertEquals(listOf(SubtitleOption.Kind.File, SubtitleOption.Kind.Home, null), p.subtitles.map { it?.kind })
        assertEquals(sidecar, p.subtitles[1]!!.url)
        // the choice is kept for the next video, by language
        assertEquals(true, playback.choice.textOff)
        // S: on again, in the first track
        onMain { playback.toggleSubtitles() }
        assertEquals(menu[0], onMain { playback.subtitle })
        // a reopen's player draws the same (not an HLS rendition's)
        assertEquals(menu[0], p.events.subtitleChoice)
    }

    @Test
    fun subtitlesOnInArabicPickTheFilesArabicTrackWithNoSidecar() {
        settings = PlaybackValues(subtitlesOn = true, subtitleLanguage = SubtitleLanguage.Arabic)
        val p = playDirect(listOf(FileSubtitle("1", null, "eng", "subrip"), FileSubtitle("2", null, "ara", "subrip")))
        until("on") { p.subtitles.isNotEmpty() }
        assertEquals("2", p.subtitles.single()!!.trackId)
        assertEquals("2", onMain { playback.subtitle }!!.trackId)
    }

    @Test
    fun theHomesComesFirstWhenTwoShareALanguage() {
        settings = PlaybackValues(subtitlesOn = true, subtitleLanguage = SubtitleLanguage.Arabic)
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":8,"language":"ar","format":"vtt","source":"generated"}]}""")
        val p = playDirect(listOf(FileSubtitle("1", null, "ara", "subrip")))
        until("on") { p.subtitles.isNotEmpty() }
        assertEquals(SubtitleOption.Kind.Home, p.subtitles.single()!!.kind)
    }

    @Test
    fun aHomeThatCannotListItsSubtitlesLeavesTheFilesAndSaysWhyInTheLog() {
        home.answer("GET /api/videos/v1/subtitles", """{"title":"boom","status":500}""", 500)
        playDirect()
        until("the menu") { playback.subtitleOptions.size == 3 }
        assertTrue(onMain { playback.subtitleOptions }.all { it.kind == SubtitleOption.Kind.File })
        assertTrue(logged.toString(), logged.any { it == "subtitles: the home's list of v1 was not read: HTTP 500" })
    }

    @Test
    fun aTransportErrorListingSubtitlesDoesNotLeakTheHomesAddress() {
        val sentinel = "secret-home.local:8443"
        val http = com.hamzalabs.maktaba.core.api.ApiClient.defaultHttp.newBuilder()
            .addInterceptor { chain ->
                if (chain.request().url.encodedPath == "/api/videos/v1/subtitles") {
                    throw java.io.IOException("failed to connect to $sentinel")
                }
                chain.proceed(chain.request())
            }
            .build()
        val client = com.hamzalabs.maktaba.core.api.ApiClient(
            home.server.url("/"),
            com.hamzalabs.maktaba.core.MemoryTokens(com.hamzalabs.maktaba.core.jwt(4_000_000_000L), "r"),
            http,
        )
        val p2 = Playback(
            client, scope, background, signedOut = {}, settings = { settings }, features = { features },
            engine = { engines.players() }, log = { logged += it },
        )
        try {
            home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
            val tracks = listOf(
                FileSubtitle("1", "English", "eng", "subrip"),
                FileSubtitle("2", "Arabic", "ara", "subrip"),
            )
            onMain { p2.play(PlayRequest("v1", "v1", startSec = 0)) }
            until("mpv") { p2.player is FakeMpv }
            made.last().events.subtitleTracks(tracks)
            until("the menu") { p2.subtitleOptions.size == 2 }
            assertTrue(logged.toString(), logged.any { it == "subtitles: the home's list of v1 was not read: transport error" })
            assertTrue(logged.toString(), logged.none { it.contains(sentinel) })
        } finally {
            runBlocking(main) { p2.close() }
        }
    }

    @Test
    fun subtitlesOffOnTheHomeOfferNoTrackAtAll() {
        features = TestHome.caps(Feature.SUBTITLES)
        settings = PlaybackValues(subtitlesOn = true)
        val p = playDirect()
        Thread.sleep(300)
        assertTrue(onMain { playback.subtitleOptions }.isEmpty())
        assertTrue(p.subtitles.isEmpty())
        // the player is told: not even a forced track of the file's shows
        assertFalse(p.events.subtitlesOn)
        features = com.hamzalabs.maktaba.core.api.Capabilities.AllOn
        assertTrue(p.events.subtitlesOn)
    }

    @Test
    fun theOlderEngineHasTheMenuAsBefore() {
        prefs.chooseEngine(EngineChoice.Older)
        settings = PlaybackValues(subtitlesOn = true)
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        fxMade.single().events.subtitleTracks(fileTracks)
        Thread.sleep(300)
        assertTrue("a direct file with JavaFX offers no subtitles", onMain { playback.subtitleOptions }.isEmpty())
        assertTrue(home.asked("GET /api/videos/v1/subtitles").isEmpty())
    }

    @Test
    fun theSizeAndColourAreTakenWhenAVideoOpens() {
        settings = PlaybackValues(subtitleSize = SubtitleSize.Large, subtitleColour = SubtitleColour.Yellow)
        val p = playDirect()
        until("styled") { playback.subtitleStyle == SubtitleStyle(SubtitleSize.Large, SubtitleColour.Yellow) }
        assertEquals(SubtitleStyle(SubtitleSize.Large, SubtitleColour.Yellow), p.events.subtitleStyle)
        // changed in Profile: the open video keeps its style; the next one takes the new
        settings = PlaybackValues()
        Thread.sleep(200)
        assertEquals(SubtitleColour.Yellow, onMain { playback.subtitleStyle }.colour)
        home.answer("GET /api/videos/v2/subtitles", """{"items":[]}""")
        onMain { playback.play(PlayRequest("v2", "v2", startSec = 0)) }
        until("next styled") { playback.subtitleStyle == SubtitleStyle() }
    }

    @Test
    fun aHomesFileThePlayerCannotAddLeavesTheChoiceBeforeIt() {
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":7,"language":"en","format":"srt","source":"external"}]}""")
        val p = playDirect()
        until("the menu") { playback.subtitleOptions.size == 4 }
        val menu = onMain { playback.subtitleOptions }
        onMain { playback.chooseSubtitle(menu[1]) }
        // chosen twice before mpv answers: the choice before it is still the file's track
        onMain { playback.chooseSubtitle(menu[0]) }
        onMain { playback.chooseSubtitle(menu[0]) }
        p.events.subtitleFailed(menu[0], "loading failed")
        until("back") { playback.subtitle == menu[1] }
        assertEquals("ara", playback.choice.textLanguage)
        assertTrue(logged.toString(), logged.any { it.startsWith("subtitles: en from the home could not be shown: loading failed") })
    }

    @Test
    fun aHomesFilePickedByTheSettingsThatCannotBeAddedGivesWayToTheFilesOwnTrack() {
        settings = PlaybackValues(subtitlesOn = true, subtitleLanguage = SubtitleLanguage.Arabic)
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":7,"language":"ar","format":"srt","source":"external"}]}""")
        val p = playDirect(listOf(FileSubtitle("1", null, "ara", "subrip")))
        until("the home's") { playback.subtitle?.kind == SubtitleOption.Kind.Home }
        val menu = onMain { playback.subtitleOptions }
        p.events.subtitleFailed(menu[0], "loading failed")
        until("the file's own") { playback.subtitle?.let { it.kind != SubtitleOption.Kind.Home && it.language == "ara" } == true }
        // that one cannot be drawn either: off, not back to the first
        p.events.subtitleFailed(onMain { playback.subtitle!! }, "no")
        until("off") { playback.subtitle == null }
    }

    @Test
    fun theHomesAddressesAreTheSessionsInUseAfterTheWait() {
        // the file's tracks come late: the addresses are made then, for the session then playing
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":7,"language":"en","format":"srt","source":"external"}]}""")
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
        until("playing") { playback.player != null }
        onMain { playback.chooseQuality(com.hamzalabs.maktaba.core.playback.QualityOption(720, 3000)) }
        until("reopened") { made.size == 2 && playback.player === made[1] }
        made[1].events.subtitleTracks(fileTracks)
        until("the menu") { playback.subtitleOptions.size == 4 }
        val url = onMain { playback.subtitleOptions }[0].url!!
        assertTrue(url, url.endsWith("/stream/s2/subs/sidecar/en.vtt?sig=SIG2"))
    }

    @Test
    fun aReopenAsHlsOffersTheMastersSubtitlesInsteadOfTheFilesOwn() {
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":7,"language":"en","format":"srt","source":"external"}]}""")
        home.answer("POST /api/stream/sessions") {
            val n = opened.incrementAndGet()
            if (n == 1) TestHome.json("""{"session_id":"s1","mode":"direct","direct_url":"/stream/s1.mkv","stream_sig":"SIG1"}""")
            else TestHome.json("""{"session_id":"s$n","mode":"transcode","manifest_url":"/stream/s$n/master.m3u8","stream_sig":"SIG$n"}""")
        }
        val master = "#EXTM3U\n#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=\"Arabic\",LANGUAGE=\"ar\",URI=\"subs/ar.m3u8\"\n" +
            "#EXT-X-STREAM-INF:BANDWIDTH=3000000,SUBTITLES=\"subs\"\n720p.m3u8\n"
        home.answer("GET /stream/s2/master.m3u8") {
            mockwebserver3.MockResponse.Builder().code(200).setHeader("Content-Type", "application/vnd.apple.mpegurl").body(master).build()
        }
        home.answer("GET /stream/s2/720p.m3u8") {
            mockwebserver3.MockResponse.Builder().code(200).setHeader("Content-Type", "application/vnd.apple.mpegurl")
                .body("#EXTM3U\n#EXTINF:6,\nseg0.ts\n").build()
        }
        val p = playDirect()
        until("the menu") { playback.subtitleOptions.size == 4 }
        val arabic = onMain { playback.subtitleOptions }.first { it.trackId == "1" }
        onMain { playback.chooseSubtitle(arabic) }
        // a quality cap: the home converts, and the stream is HLS
        onMain { playback.chooseQuality(com.hamzalabs.maktaba.core.playback.QualityOption(720, 3000)) }
        until("the master's menu") { playback.subtitleOptions.map { it.kind } == listOf(SubtitleOption.Kind.Stream) }
        assertEquals("ar", onMain { playback.subtitleOptions }.single().language)
        // the file's track left with the file; the person's language picks the master's rendition
        until("Arabic again") { playback.subtitle?.kind == SubtitleOption.Kind.Stream }
        assertEquals(null, made.last().events.subtitleChoice)
        assertTrue(p.subtitles.isNotEmpty())
    }

    // the subtitle font that guesses vowel marks: never on the Quran, nor on what nobody marked

    private val spoken = "قال الشيخ في درسه"
    private val verse = "قل هو الله أحد"
    private val markedFile = "WEBVTT\n\n00:00.000 --> 00:02.000\n$spoken\n\n00:02.000 --> 00:04.000\n<c.quran>$verse</c>\n\n" +
        "00:05.000 --> 00:07.000\n$spoken\n\n00:06.000 --> 00:08.000\n<c.quran>$verse</c>\n"

    private fun vtt(body: String) = mockwebserver3.MockResponse.Builder().code(200).setHeader("Content-Type", "text/vtt").body(body).build()

    /** Plays v1 directly with the home's subtitle in [language] on screen; the home marks the Quran when [marked]. */
    private fun playHomes(marked: Boolean, language: String = "ar", font: SubtitleFont = SubtitleFont.Marks): FakeMpv {
        settings = PlaybackValues(subtitlesOn = true, subtitleFont = font)
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":7,"language":"$language","format":"vtt","source":"generated"}]}""")
        home.answer("POST /api/stream/sessions") {
            val n = opened.incrementAndGet()
            TestHome.json("""{"session_id":"s$n","mode":"direct","direct_url":"/stream/s$n.mkv","stream_sig":"SIG$n","quran_marked":$marked}""")
        }
        return playDirect(emptyList()).also { until("the home's") { playback.subtitle?.kind == SubtitleOption.Kind.Home } }
    }

    private fun at(p: FakeMpv, ms: Long): Pair<String?, Boolean> = onMain {
        p.events.position(ms)
        playback.caption to playback.captionMarks
    }

    @Test
    fun theFontOfTheMarksDrawsTheHomesSpeechAndNotTheVerse() {
        home.answer("GET /stream/s1/subs/sidecar/ar.vtt") { vtt(markedFile) }
        val p = playHomes(marked = true)
        until("the cues") { playback.caption != null }
        val asked = home.asked("GET /stream/s1/subs/sidecar/ar.vtt").single().url
        assertEquals("1", asked.queryParameter("quran"))
        assertEquals("SIG1", asked.queryParameter("sig"))
        assertEquals(spoken to true, at(p, 1_000))
        assertEquals(verse to false, at(p, 3_000))
        assertEquals("both on screen: neither", "$spoken\n$verse" to false, at(p, 6_500))
        assertEquals(spoken to true, at(p, 5_500))
        // mpv draws nothing of its own meanwhile, and its next player neither
        assertTrue(p.subtitles.toString(), p.subtitles.none { it?.kind == SubtitleOption.Kind.Home })
        assertEquals(SubtitleOption.Kind.Stream, onMain { p.events.subtitleChoice }?.kind)
        // a reopen: the same cues go on
        onMain { playback.chooseQuality(com.hamzalabs.maktaba.core.playback.QualityOption(720, 3000)) }
        until("reopened") { made.size == 2 && playback.player === made[1] }
        assertEquals(verse to false, at(made[1], 3_000))
        assertEquals(spoken to true, at(made[1], 1_000))
        // off: nothing left
        onMain { playback.chooseSubtitle(null) }
        assertEquals(null to false, at(made[1], 1_000))
        assertEquals(null, onMain { made[1].events.subtitleChoice })
    }

    @Test
    fun mpvDrawsTheHomesFileInTheUsualFontOtherwise() {
        // a home that marks nothing; another language; the usual font
        for ((marked, language, font) in listOf(Triple(false, "ar", SubtitleFont.Marks), Triple(true, "en", SubtitleFont.Marks), Triple(true, "ar", SubtitleFont.Standard))) {
            made.clear()
            opened.set(0)
            val p = playHomes(marked, language, font)
            until("mpv draws it") { p.subtitles.lastOrNull()?.kind == SubtitleOption.Kind.Home }
            assertEquals(null to false, at(p, 1_000))
            assertTrue(home.asked("GET /stream/s1/subs/sidecar/$language.vtt").isEmpty())
            onMain { playback.stop() }
        }
    }

    @Test
    fun aMarkedFileThatCannotBeReadIsMpvsToDraw() {
        home.answer("GET /stream/s1/subs/sidecar/ar.vtt", "{}", 500)
        val p = playHomes(marked = true)
        until("mpv draws it") { p.subtitles.lastOrNull()?.kind == SubtitleOption.Kind.Home }
        assertEquals(SubtitleOption.Kind.Home, onMain { p.events.subtitleChoice }?.kind)
        assertEquals(null to false, at(p, 1_000))
    }

    @Test
    fun anHlsRenditionTakesTheFontOnlyFromAHomeThatMarksTheQuran() {
        for (marked in listOf(true, false)) {
            made.clear()
            opened.set(0)
            settings = PlaybackValues(subtitlesOn = true, subtitleFont = SubtitleFont.Marks)
            home.answer("POST /api/stream/sessions") {
                val n = opened.incrementAndGet()
                TestHome.json("""{"session_id":"s$n","mode":"transcode","manifest_url":"/stream/s$n/master.m3u8","stream_sig":"SIG$n","quran_marked":$marked}""")
            }
            fun playlist(body: String) = mockwebserver3.MockResponse.Builder().code(200).setHeader("Content-Type", "application/vnd.apple.mpegurl").body(body).build()
            home.answer("GET /stream/s1/master.m3u8") {
                playlist("#EXTM3U\n#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=\"Arabic\",LANGUAGE=\"ar\",URI=\"subs/ar.vtt\"\n#EXT-X-STREAM-INF:BANDWIDTH=3000000,SUBTITLES=\"subs\"\n720p.m3u8\n")
            }
            home.answer("GET /stream/s1/720p.m3u8") { playlist("#EXTM3U\n#EXTINF:6,\nseg0.ts\n") }
            home.answer("GET /stream/s1/subs/ar.vtt") { vtt(markedFile) }
            home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
            onMain { playback.play(PlayRequest("v1", "v1", startSec = 0)) }
            until("the cues") { playback.caption != null }
            assertEquals(spoken to marked, at(made.single(), 1_000))
            assertEquals(verse to false, at(made.single(), 3_000))
            onMain { playback.stop() }
        }
    }

    @Test
    fun aChoiceThatFailsPutsTheCaptionsBeforeItBackOn() {
        home.answer("GET /stream/s1/subs/sidecar/ar.vtt") { vtt(markedFile) }
        settings = PlaybackValues(subtitlesOn = true, subtitleLanguage = SubtitleLanguage.Arabic, subtitleFont = SubtitleFont.Marks)
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":7,"language":"ar","format":"vtt","source":"generated"},{"id":8,"language":"en","format":"vtt","source":"external"}]}""")
        home.answer("POST /api/stream/sessions") {
            TestHome.json("""{"session_id":"s${opened.incrementAndGet()}","mode":"direct","direct_url":"/stream/s1.mkv","stream_sig":"SIG","quran_marked":true}""")
        }
        val p = playDirect(emptyList())
        until("the cues") { playback.caption != null }
        val english = onMain { playback.subtitleOptions }.single { it.language == "en" }
        onMain { playback.chooseSubtitle(english) }
        assertEquals(null, onMain { playback.caption })
        p.events.subtitleFailed(english, "loading failed")
        until("the Arabic captions again") { playback.subtitle?.language == "ar" && playback.caption != null }
        assertEquals(verse to false, at(p, 3_000))
        assertEquals(spoken to true, at(p, 1_000))
    }

    @Test
    fun aReadBegunForAnEarlierChoiceChangesNothing() {
        val first = java.util.concurrent.CountDownLatch(1)
        val asked = AtomicInteger()
        home.answer("GET /stream/s1/subs/sidecar/ar.vtt") {
            if (asked.incrementAndGet() == 1) {
                first.await(10, java.util.concurrent.TimeUnit.SECONDS)
                TestHome.json("{}", 500)
            } else vtt(markedFile)
        }
        val p = playHomes(marked = true)
        until("asked") { asked.get() == 1 }
        val arabic = onMain { playback.subtitle!! }
        onMain { playback.chooseSubtitle(null) }
        onMain { playback.chooseSubtitle(arabic) }
        until("the second read's cues") { playback.caption != null }
        // the first read fails only now: mpv is not asked to draw the file under the captions
        first.countDown()
        Thread.sleep(300)
        assertTrue(p.subtitles.toString(), p.subtitles.none { it?.kind == SubtitleOption.Kind.Home })
        assertEquals(spoken to true, at(p, 1_000))
    }

    @Test
    fun aFileOfASessionThatMarksNothingIsNeverTakenForMarked() {
        // reopened on a home whose streaming service does not mark: it answers quran=1 with the bare verse
        val opening = java.util.concurrent.CountDownLatch(1)
        home.answer("GET /stream/s1/subs/sidecar/ar.vtt") { vtt(markedFile) }
        home.answer("GET /stream/s2/subs/sidecar/ar.vtt") { vtt("WEBVTT\n\n00:00.000 --> 00:09.000\n$verse\n") }
        val p = playHomes(marked = true)
        until("the cues") { playback.caption != null }
        val arabic = onMain { playback.subtitle!! }
        onMain { playback.chooseSubtitle(null) }
        home.answer("POST /api/stream/sessions") {
            TestHome.json("""{"session_id":"s${opened.incrementAndGet()}","mode":"direct","direct_url":"/stream/s2.mkv","stream_sig":"SIG2","quran_marked":false}""")
        }
        holdOpen = opening
        onMain { playback.chooseQuality(com.hamzalabs.maktaba.core.playback.QualityOption(720, 3000)) }
        until("the new session's addresses") { playback.subtitleOptions.single().url!!.contains("/s2/") }
        // chosen while its player is still being made, the old one playing
        onMain { playback.chooseSubtitle(arabic.copy(url = playback.subtitleOptions.single().url)) }
        Thread.sleep(300)
        assertFalse(at(p, 1_000).second)
        opening.countDown()
        until("reopened") { made.size == 2 && playback.player === made[1] }
        assertFalse(at(made[1], 1_000).second)
        assertTrue(home.asked("GET /stream/s2/subs/sidecar/ar.vtt").none { it.url.queryParameter("quran") == "1" })
    }

    @Test
    fun offChosenRightAfterASubtitleStaysOff() {
        home.answer("GET /stream/s1/subs/sidecar/ar.vtt") { vtt(markedFile) }
        val p = playHomes(marked = true)
        until("the cues") { playback.caption != null }
        val arabic = onMain { playback.subtitle!! }
        // all before the read begins
        onMain {
            playback.chooseSubtitle(null)
            playback.chooseSubtitle(arabic)
            playback.chooseSubtitle(null)
        }
        Thread.sleep(300)
        assertEquals(null to false, at(p, 1_000))
    }
}
