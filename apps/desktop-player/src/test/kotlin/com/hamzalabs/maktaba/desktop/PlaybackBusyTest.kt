package com.hamzalabs.maktaba.desktop

import com.hamzalabs.maktaba.core.api.ErrorKind
import com.hamzalabs.maktaba.core.playback.QualityOption
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test
import java.util.concurrent.atomic.AtomicInteger

/**
 * Epic 59 story 59.05 in the desktop Player: a home whose transcode slots are all taken answers
 * 503 `transcode_busy`. The Player shows no error, keeps the waiting sentence, and asks again
 * after the home's `Retry-After` (10 s) until a stream opens, as the phone and the TV do.
 */
class PlaybackBusyTest {
    private val home = TestHome()
    private val main = TestMain(home)
    private val asked = AtomicInteger()

    /** How many opens more answer 503 before one opens. */
    private val busy = AtomicInteger()
    private var retryAfter: String? = "10"

    private class FakeVideo : Video {
        override fun toggle() {}
        override fun pause() {}
        override fun seek(ms: Long) {}
        override fun sound(volume: Float, muted: Boolean) {}
        override fun dispose() {}
    }

    private val players = Players { _, _, _, _ -> FakeVideo() }
    private val playback = Playback(home.client, main.scope, main.background, signedOut = {}, engine = { players }, nowMs = main.nowMs)

    init {
        home.answer("POST /api/stream/sessions") {
            val n = asked.incrementAndGet()
            if (busy.getAndUpdate { if (it > 0) it - 1 else 0 } > 0) {
                TestHome.json(
                    """{"type":"https://maktaba.tv/problems/transcode-busy","title":"Another video is being converted","status":503,"code":"transcode_busy"}""",
                    503,
                ).newBuilder().apply { retryAfter?.let { setHeader("Retry-After", it) } }.build()
            } else {
                TestHome.json("""{"session_id":"s$n","mode":"direct","direct_url":"/stream/s$n.mp4"}""")
            }
        }
    }

    @After
    fun tearDown() {
        main.run { playback.close() }
        main.close()
        home.close()
    }

    private fun play() {
        main.run { playback.play(PlayRequest("A", "A", startSec = 0)) }
        main.until("the first open answered") { asked.get() == 1 && (playback.waiting != null || playback.player != null) }
    }

    @Test
    fun aBusyHomeIsAskedAgainUntilItHasASlot() {
        busy.set(2)
        play()
        assertEquals(ErrorKind.TranscodeBusy, main.run { playback.waiting?.kind })
        assertNull("it is no error", main.run { playback.problem })
        main.pass(9_000)
        assertEquals("not before the home's Retry-After", 1, asked.get())
        main.pass(1_000)
        assertEquals(2, asked.get())
        main.pass(10_000)
        main.until("the video plays") { playback.player != null }
        assertEquals(3, asked.get())
        assertNull(main.run { playback.waiting })
        assertNull(main.run { playback.problem })
    }

    @Test
    fun aHomeThatNamesNoTimeIsAskedAgainAfterTenSeconds() {
        retryAfter = null
        busy.set(1)
        play()
        main.pass(9_000)
        assertEquals(1, asked.get())
        main.pass(1_000)
        main.until("the video plays") { playback.player != null }
    }

    /** A stream that plays is left playing when a change of quality finds the home busy. */
    @Test
    fun aPlayingStreamPlaysOnWhenAnotherQualityFindsTheHomeBusy() {
        play()
        main.until("the video plays") { playback.player != null }
        val playing = main.run { playback.player }
        busy.set(1)
        main.run { playback.chooseQuality(QualityOption(720, 3000)) }
        main.until("the change refused") { playback.note != null }
        assertSame(playing, main.run { playback.player })
        assertNull("nothing waits: the stream plays", main.run { playback.waiting })
        assertNull(main.run { playback.problem })
        assertEquals(QualityOption.Auto, main.run { playback.quality })
        main.pass(15_000)
        assertEquals("the change is not asked for again by itself", 2, asked.get())
        assertSame(playing, main.run { playback.player })
    }

    @Test
    fun closingTheVideoEndsTheWait() {
        busy.set(10)
        play()
        main.run { playback.stop() }
        assertNull(main.run { playback.waiting })
        main.pass(30_000)
        assertEquals(1, asked.get())
    }
}
