package com.hamzalabs.maktaba.desktop.watch

import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.runComposeUiTest
import com.hamzalabs.maktaba.core.api.Capabilities
import com.hamzalabs.maktaba.desktop.InPlayer
import com.hamzalabs.maktaba.desktop.PlayRequest
import com.hamzalabs.maktaba.desktop.Playback
import com.hamzalabs.maktaba.desktop.Players
import com.hamzalabs.maktaba.desktop.STALL_MS
import com.hamzalabs.maktaba.desktop.TestHome
import com.hamzalabs.maktaba.desktop.Video
import com.hamzalabs.maktaba.desktop.VideoEvents
import com.hamzalabs.maktaba.desktop.ControlsActions
import com.hamzalabs.maktaba.desktop.ControlsBar
import com.hamzalabs.maktaba.core.playback.QualityOption
import com.hamzalabs.maktaba.core.playback.PlaybackValues
import com.hamzalabs.maktaba.core.playback.SubtitleFont
import com.hamzalabs.maktaba.desktop.Watch
import com.hamzalabs.maktaba.desktop.mpv.LibMpv
import com.hamzalabs.maktaba.desktop.mpv.MPV_PROFILE
import com.hamzalabs.maktaba.desktop.mpv.MpvVideo
import com.sun.jna.Pointer
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Collections

/**
 * Story 13.20 on the Watch screen's bar: over a file played as it is by a player that draws its own
 * subtitles, the Subtitles menu lists the home's sidecar, then the file's tracks marked In the
 * file (and Picture), and a choice reaches the player.
 */
@OptIn(ExperimentalTestApi::class)
class WatchSubtitlesTest {
    private val chosen: MutableList<SubtitleOption?> = Collections.synchronizedList(mutableListOf())

    private val drawing = object : Players {
        override val profile = MPV_PROFILE
        override val drawsSubtitles = true
        override suspend fun open(url: String, fromMs: Long, autoplay: Boolean, events: VideoEvents): Video {
            events.subtitleTracks(listOf(FileSubtitle("1", null, "ara", "subrip"), FileSubtitle("2", null, "fra", "hdmv_pgs_subtitle")))
            return object : Video {
                override fun toggle() {}
                override fun pause() {}
                override fun seek(ms: Long) {}
                override fun sound(volume: Float, muted: Boolean) {}
                override fun dispose() {}
                override fun selectSubtitle(option: SubtitleOption?): Boolean {
                    chosen += option
                    return true
                }
            }
        }
    }

    @Test
    fun theMenuListsTheHomesThenTheFilesAndAChoiceReachesThePlayer() = TestHome().use { fake ->
        fake.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        fake.answer("POST /api/stream/sessions", """{"session_id":"s1","mode":"direct","direct_url":"/stream/s1.mkv","stream_sig":"sig"}""")
        fake.answer("GET /api/videos/A/subtitles", """{"items":[{"id":1,"language":"en","format":"srt","source":"external"}]}""")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default.limitedParallelism(1))
        val playback = Playback(fake.client, scope, scope, signedOut = {}, engine = { drawing }, log = {})
        try {
            runComposeUiTest {
                setContent {
                    InPlayer(fake.home()) {
                        // the Watch screen's bar, with this playback's menu (its picture is JavaFX's
                        // or libmpv's, which do not run off screen)
                        ControlsBar(
                            playing = true, positionMs = 0, durationMs = 60_000, chapters = emptyList(), volume = 1f, muted = false,
                            features = Capabilities.AllOn, homeUrl = "http://home", fullScreen = false,
                            subtitles = playback.subtitleOptions, subtitle = playback.subtitle,
                            audioOptions = emptyList(), audio = null, qualities = emptyList(), quality = QualityOption.Auto,
                            on = ControlsActions(subtitle = playback::chooseSubtitle),
                        )
                    }
                }
                runOnIdle { playback.play(PlayRequest("A", "A", startSec = 0)) }
                waitUntil(timeoutMillis = STALL_MS) { onAllNodes(hasTestTag("subtitles")).fetchSemanticsNodes().isNotEmpty() && playback.subtitleOptions.size == 3 }
                onNodeWithTag("subtitles").performClick()
                onNodeWithText("English").assertExists()
                onNodeWithText("Arabic").assertExists()
                onNodeWithText("In the file · Picture").assertExists()
                onNodeWithTag("subtitles-1").performClick()
                waitForIdle()
                assertEquals("1", chosen.single()?.trackId)
            }
        } finally {
            playback.close()
            scope.cancel()
        }
    }

    /** From the home's file to what mpv is told to draw: the font of the marks on speech, the usual one on a verse. */
    @Test
    fun theFontOfTheMarksReachesTheScreenForSpeechOnly() = TestHome().use { fake ->
        val drawn: MutableList<String> = Collections.synchronizedList(mutableListOf())
        val lib = java.lang.reflect.Proxy.newProxyInstance(LibMpv::class.java.classLoader, arrayOf(LibMpv::class.java)) { _, m, a ->
            when (m.name) {
                "mpv_create" -> Pointer(0x1000)
                "mpv_render_context_create" -> { (a[0] as com.sun.jna.ptr.PointerByReference).value = Pointer(0x2000); 0 }
                "mpv_command" -> {
                    @Suppress("UNCHECKED_CAST")
                    val args = (a[1] as Array<String?>).filterNotNull()
                    if (args[0] == "osd-overlay" && args[2] == "ass-events") drawn += args[3]
                    if (args[0] == "quit") over.countDown()
                    0
                }
                "mpv_wait_event" -> com.sun.jna.Memory(64).also { e ->
                    e.clear()
                    if (over.await(20, java.util.concurrent.TimeUnit.MILLISECONDS)) e.setInt(0, com.hamzalabs.maktaba.desktop.mpv.MpvConst.EVENT_SHUTDOWN)
                }
                "mpv_render_context_update" -> 0L
                "mpv_error_string" -> "error"
                else -> if (m.returnType == Integer.TYPE) 0 else null
            }
        } as LibMpv
        var told: VideoEvents? = null
        val players = object : Players {
            override val profile = MPV_PROFILE
            override val drawsSubtitles = true
            override suspend fun open(url: String, fromMs: Long, autoplay: Boolean, events: VideoEvents): Video {
                told = events
                events.subtitleTracks(emptyList())
                return MpvVideo(lib, url, fromMs, autoplay, events, null)
            }
        }
        fake.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv"]}""")
        fake.answer("POST /api/stream/sessions", """{"session_id":"s1","mode":"direct","direct_url":"/stream/s1.mkv","stream_sig":"sig","quran_marked":true}""")
        fake.answer("GET /api/videos/A/subtitles", """{"items":[{"id":1,"language":"ar","format":"vtt","source":"generated"}]}""")
        fake.answer("GET /stream/s1/subs/sidecar/ar.vtt") {
            mockwebserver3.MockResponse.Builder().code(200).setHeader("Content-Type", "text/vtt")
                .body("WEBVTT\n\n00:00.000 --> 00:02.000\nقال الشيخ\n\n00:02.000 --> 00:04.000\n<c.quran>الله الصمد</c>\n").build()
        }
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default.limitedParallelism(1))
        val chosen = PlaybackValues(subtitlesOn = true, subtitleFont = SubtitleFont.Marks)
        val playback = Playback(fake.client, scope, scope, signedOut = {}, settings = { chosen }, engine = { players }, log = {})
        try {
            runComposeUiTest {
                setContent {
                    InPlayer(fake.home()) { Watch(playback, Capabilities.AllOn, "http://home", fullScreen = false, onFullScreen = {}, onClose = {}) }
                }
                runOnIdle { playback.play(PlayRequest("A", "A", startSec = 0)) }
                waitUntil(timeoutMillis = STALL_MS) { drawn.any { "قال الشيخ" in it } }
                assertTrue(drawn.last(), "\\fnMaktaba Tashkeel" in drawn.last())
                told!!.position(3_000)
                waitUntil(timeoutMillis = STALL_MS) { drawn.any { "الله الصمد" in it } }
                assertTrue(drawn.toString(), drawn.none { "الله الصمد" in it && "\\fn" in it })
            }
        } finally {
            playback.close()
            scope.cancel()
        }
    }

    private val over = java.util.concurrent.CountDownLatch(1)
}
