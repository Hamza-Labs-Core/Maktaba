package com.hamzalabs.maktaba.desktop.live

import androidx.compose.ui.test.ComposeUiTest
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.v2.runComposeUiTest
import com.hamzalabs.maktaba.core.api.Feature
import com.hamzalabs.maktaba.core.api.LiveApi
import com.hamzalabs.maktaba.desktop.InPlayer
import com.hamzalabs.maktaba.desktop.Lang
import com.hamzalabs.maktaba.desktop.TestHome
import com.hamzalabs.maktaba.desktop.shell.DesktopHome
import com.hamzalabs.maktaba.desktop.shell.Route
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.Instant
import java.time.temporal.ChronoUnit

/** Story 55.07 T07, and Now opening a channel. */
@OptIn(ExperimentalTestApi::class)
class LiveTvScreenTest {
    @Test
    fun anAdminWithLiveTvOffReadsTheNoteCentred() = TestHome().use { f ->
        f.features.value = TestHome.caps(Feature.LIVE_TV, admin = true)
        val home = f.home(admin = true)
        runComposeUiTest {
            setContent { InPlayer(home, Lang.Ar) { LiveTvContent(LiveTvState(LiveApi(f.client)), home, f.features.value) } }
            onNodeWithText("البث المباشر متوقف على الجهاز الرئيسي.").assertExists()
            onNodeWithTag("feature-turn-on").performClick()
            assertEquals(listOf("${home.webUrl}/settings/components"), f.opened)
        }
        assertEquals("nothing is asked while it is off", 0, f.asked("GET /api/channels/now").size)
    }

    @Test
    fun nowListsTheChannelsAndOneOpens() = TestHome().use { f ->
        f.answer("GET /api/channels/now", """{"channels":[{"channel":{"id":"c1","number":1,"name":"Quran"},
            "current":{"start":"2026-11-06T18:00:00Z","stop":"2026-11-06T18:40:00Z","title":"Tafsir"},
            "next":{"start":"2026-11-06T18:40:00Z","stop":"2026-11-06T19:00:00Z","title":"Adhan"}}]}""")
        val home = f.home()
        runComposeUiTest {
            setContent { InPlayer(home) { LiveTvContent(LiveTvState(LiveApi(f.client)), home, f.features.value) } }
            waitUntil(timeoutMillis = 5_000) { onAllNodes(hasTestTag("now-c1")).fetchSemanticsNodes().isNotEmpty() }
            onNodeWithText("Channel 1, Quran").assertExists()
            onNodeWithText("Tafsir").assertExists()
            onNodeWithTag("now-c1").performClick()
            assertEquals(Route.Channel("c1"), home.nav.current)
        }
    }

    /** The guide with one programme on now and one after it, each with [extra]; [check] runs on it. */
    private fun guide(extra: String, lang: Lang = Lang.En, check: ComposeUiTest.(DesktopHome, String, String) -> Unit) = TestHome().use { f ->
        val now = Instant.now().truncatedTo(ChronoUnit.SECONDS)
        val (from, mid, to) = listOf(now.minusSeconds(600), now.plusSeconds(1200), now.plusSeconds(3600))
        fun p(start: Instant, stop: Instant, title: String) =
            """{"channel_id":"c1","start":"$start","stop":"$stop","title":"$title","desc":"About it.","series":"Stories",$extra"kind":"program"}"""
        f.answer("GET /api/channels/now", """{"channels":[{"channel":{"id":"c1","number":1,"name":"Quran"}}]}""")
        f.answer("GET /api/channels/guide", """{"channels":[{"channel":{"id":"c1","number":1,"name":"Quran"},
            "blocks":[${p(from, mid, "Tafsir")},${p(mid, to, "Adhan")}]}]}""")
        val home = f.home()
        val state = LiveTvState(LiveApi(f.client)).apply { tab = LiveTab.Guide }
        runComposeUiTest {
            setContent { InPlayer(home, lang) { LiveTvContent(state, home, f.features.value) } }
            waitUntil(timeoutMillis = 5_000) { onAllNodes(hasTestTag("programme-c1-$from")).fetchSemanticsNodes().isNotEmpty() }
            check(home, "programme-c1-$from", "programme-c1-$mid")
        }
    }

    private val links = """"video_id":"v1","series_id":"s1","library_id":"l1","library_name":"Lessons","""

    @Test
    fun aProgrammesDetailsOpenItsVideoSeriesAndLibrary() = guide(links) { home, _, later ->
        for ((tag, route) in listOf("video" to Route.Video("v1"), "series" to Route.Series("s1"), "library" to Route.Library("l1"))) {
            onNodeWithTag(later).performClick()
            onNodeWithText("About it.").assertExists()
            onNodeWithText("Stories").assertExists()
            onNodeWithTag("programme-watch").assertDoesNotExist() // it has not started
            onNodeWithTag("programme-$tag").performClick()
            assertEquals(route, home.nav.current)
            onNodeWithTag("programme-dialog").assertDoesNotExist()
        }
    }

    @Test
    fun whatIsOnNowIsWatchedFromItsDetailsAndAChannelStillTunesAtOnce() = guide("") { home, onNow, _ ->
        onNodeWithTag(onNow).performClick()
        for (tag in listOf("video", "series", "library")) onNodeWithTag("programme-$tag").assertDoesNotExist()
        onNodeWithTag("programme-close").performClick()
        onNodeWithTag("programme-dialog").assertDoesNotExist()
        onNodeWithTag(onNow).performClick()
        onNodeWithTag("programme-watch").performClick()
        assertEquals(Route.Channel("c1"), home.nav.current)
        home.nav.back()
        onNodeWithText("Quran").performClick()
        onNodeWithTag("programme-dialog").assertDoesNotExist()
        assertEquals(Route.Channel("c1"), home.nav.current)
    }

    @Test
    fun aProgrammeAboveTheLimitShowsItsTimeAndLeadsNowhere() = guide(links + """"restricted":true,""", Lang.Ar) { _, onNow, _ ->
        onNodeWithTag(onNow).performClick()
        onNodeWithTag("programme-dialog").assertExists()
        onNodeWithText("About it.").assertDoesNotExist()
        for (tag in listOf("watch", "video", "series", "library")) onNodeWithTag("programme-$tag").assertDoesNotExist()
        onNodeWithText("إغلاق").assertExists()
    }
}
