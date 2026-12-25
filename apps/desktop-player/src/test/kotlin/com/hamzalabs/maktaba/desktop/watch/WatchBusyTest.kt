package com.hamzalabs.maktaba.desktop.watch

import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.v2.runComposeUiTest
import com.hamzalabs.maktaba.core.api.Capabilities
import com.hamzalabs.maktaba.desktop.InPlayer
import com.hamzalabs.maktaba.desktop.PlayRequest
import com.hamzalabs.maktaba.desktop.Playback
import com.hamzalabs.maktaba.desktop.Players
import com.hamzalabs.maktaba.desktop.STALL_MS
import com.hamzalabs.maktaba.desktop.TestHome
import com.hamzalabs.maktaba.desktop.Watch
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import org.junit.Assert.assertEquals
import org.junit.Test

/** Story 59.05: a home with no transcode slot free shows the waiting sentence, not a failure. */
@OptIn(ExperimentalTestApi::class)
class WatchBusyTest {
    @Test
    fun aBusyHomeSaysAnotherVideoIsBeingConverted() = TestHome().use { fake ->
        fake.answer("POST /api/stream/sessions") {
            TestHome.json("""{"title":"busy","status":503,"code":"transcode_busy"}""", 503)
        }
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default.limitedParallelism(1))
        val playback = Playback(fake.client, scope, scope, signedOut = {}, engine = { Players { _, _, _, _ -> error("nothing opens") } })
        try {
            runComposeUiTest {
                setContent {
                    InPlayer(fake.home()) { Watch(playback, Capabilities.AllOn, "http://home", fullScreen = false, onFullScreen = {}, onClose = {}) }
                }
                runOnIdle { playback.play(PlayRequest("A", "A", startSec = 0)) }
                val busy = hasText("Another video is being converted on this home. Yours will start when it finishes.")
                waitUntil(timeoutMillis = STALL_MS) { onAllNodes(busy).fetchSemanticsNodes().isNotEmpty() }
                assertEquals(null, playback.problem)
            }
        } finally {
            playback.close()
            scope.cancel()
        }
    }
}
