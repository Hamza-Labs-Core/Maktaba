package com.hamzalabs.maktaba.remote.demo

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.github.takahirom.roborazzi.RoborazziOptions
import com.github.takahirom.roborazzi.captureRoboImage
import com.hamzalabs.maktaba.core.DemoLibrary
import com.hamzalabs.maktaba.remote.FakeRemoteHome
import com.hamzalabs.maktaba.remote.R
import com.hamzalabs.maktaba.remote.RemoteForTest
import com.hamzalabs.maktaba.remote.adaptiveInfo
import com.hamzalabs.maktaba.remote.has
import com.hamzalabs.maktaba.remote.settledUntil
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject
import org.junit.After
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.util.TimeZone

/**
 * The Remote's product screenshots (story 60.09), its Google Play phone shots: the Queue, Needs
 * attention and Machines, dark, in English and Arabic, on the demo library's home
 * (`tests/fixtures/demo-library`: its name, and its films' titles in that language). The demo
 * has no admin routes, so the queue, the failures and the machines are made up here, as Apple's
 * `MockHome(demo:)` makes up its Remote's queue: no person's name, no other product's name.
 * 411 × 822 dp at xxhdpi is 1233 × 2466 px, exactly 1:2, so Play takes it uncropped
 * (`apps/play-store/render.sh`). Written to
 * `src/test/screenshots/demo/android-remote-<screen>-<lang>.png`; CI's `verifyRoborazziDebug`
 * fails when one no longer matches.
 */
@RunWith(AndroidJUnit4::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DemoScreenshotTest {
    @get:Rule(order = 0) val home = FakeRemoteHome()
    @get:Rule(order = 1) val compose = createAndroidComposeRule<ComponentActivity>()

    private val zone: TimeZone = TimeZone.getDefault()

    @After
    fun restoreZone() = TimeZone.setDefault(zone)

    private fun lang() = if (RuntimeEnvironment.getQualifiers().split('-').contains("ar")) "ar" else "en"

    /** The demo's films in this language, in `GET /api/videos`' order: id to title. */
    private fun films(demo: DemoLibrary): List<Pair<String, String>> =
        Json.parseToJsonElement(demo.text("get-videos.json")).jsonObject["items"]!!.jsonArray.map {
            val o = it.jsonObject
            o["id"]!!.jsonPrimitive.content to o["title"]!!.jsonPrimitive.content
        }

    /** The Remote, signed in to the demo's home, on [place] ("Attention" first). */
    private fun open(place: String) {
        // times as the library's clock zone shows them: the same on every machine
        TimeZone.setDefault(TimeZone.getTimeZone("UTC"))
        val demo = DemoLibrary.load(lang())
        val films = films(demo).toMap()
        fun title(id: String) = requireNotNull(films[id]) { "the demo has no $id" }
        home.answer("/api/issues") { FakeRemoteHome.json(ISSUES) }
        home.answer("/api/queues") { FakeRemoteHome.json(QUEUES) }
        home.answer("/api/queues/running") { FakeRemoteHome.json(running(::title)) }
        home.answer("/api/cluster") { FakeRemoteHome.json(cluster(demo.homeName, MACHINES.getValue(lang()))) }
        home.answer("/api/system/processes") { FakeRemoteHome.json(PROCESSES) }
        compose.setContent { RemoteForTest(home, adaptiveInfo(411, 822)) }
        compose.settledUntil { compose.has("place-$place") }
        if (place != "Attention") compose.onNodeWithTag("place-$place").performClick()
    }

    private fun showing(text: String): Boolean =
        compose.onAllNodes(hasText(text), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    private fun shoot(screen: String) {
        compose.waitForIdle()
        compose.onRoot().captureRoboImage("src/test/screenshots/demo/android-remote-$screen-${lang()}.png", roborazziOptions = options)
    }

    private fun queueScreen() {
        open("Queue")
        val first = films(DemoLibrary.load(lang())).first { it.first == RUNNING.first() }.second
        // the stage's title in the app's own words, not the label the home sends
        val stage = RuntimeEnvironment.getApplication().getString(R.string.w_queue_stage_subtitle_gen_title)
        compose.settledUntil { showing(first) && showing(stage) }
        shoot("queue")
    }

    private fun attentionScreen() {
        open("Attention")
        compose.settledUntil { compose.has("group-probe:file_missing") && compose.has("group-subtitle_gen:nas_timeout") }
        shoot("attention")
    }

    private fun machinesScreen() {
        open("Machines")
        val homeName = DemoLibrary.load(lang()).homeName
        // the processes load on their own after the machines: wait for them, or a slower machine
        // (CI) shoots "Loading…" under Processes
        val loading = RuntimeEnvironment.getApplication().getString(R.string.loading)
        compose.settledUntil { showing(homeName) && showing(MACHINES.getValue(lang()).first()) && !showing(loading) }
        shoot("machines")
    }

    @Test @Config(qualifiers = QUALIFIERS)
    fun queueEnglish() = queueScreen()

    @Test @Config(qualifiers = "ar-$QUALIFIERS")
    fun queueArabic() = queueScreen()

    @Test @Config(qualifiers = QUALIFIERS)
    fun attentionEnglish() = attentionScreen()

    @Test @Config(qualifiers = "ar-$QUALIFIERS")
    fun attentionArabic() = attentionScreen()

    @Test @Config(qualifiers = QUALIFIERS)
    fun machinesEnglish() = machinesScreen()

    @Test @Config(qualifiers = "ar-$QUALIFIERS")
    fun machinesArabic() = machinesScreen()

    private companion object {
        /** 1233 × 2466 px: Play's 1:2 at most, so the shot needs no crop. */
        const val QUALIFIERS = "w411dp-h822dp-xxhdpi"

        // text is drawn by the host's font rasteriser: a reference recorded on a Mac still matches
        // on CI's Linux within a small share of pixels
        val options = RoborazziOptions(compareOptions = RoborazziOptions.CompareOptions(changeThreshold = 0.02f))

        /** The films with a running job, in the list's order. */
        val RUNNING = listOf("v-curiosity", "v-saturn-rings", "v-llamigos", "v-moon-phases")

        /**
         * Each one's stage, done and total (0: not counted yet, just claimed). No step: a step is
         * the stage's own English word, shown as sent, and the stage's label already says it.
         */
        private val JOBS = listOf(
            Triple("subtitle_gen", 42, 60),
            Triple("chapter_thumbs", 9, 12),
            Triple("probe", 1, 3),
            Triple("fingerprint", 0, 0),
        )

        /** A household's other machines, as named in each language (no person's name, no product's). */
        val MACHINES = mapOf("en" to listOf("Study desktop", "Garage server"), "ar" to listOf("حاسوب المكتب", "خادم المرآب"))

        /** The stages the demo home runs, their counts and the health strip. */
        val QUEUES = """{"paused_all":false,"issues_count":6,
            "health":{"cpu":{"pct":38},"backlog":{"ready":14,"oldest_waiting_sec":540},"nas":{"reads_busy":3,"reads_limit":8,"timeouts_10m":0}},
            "stages":[
              {"stage":"probe","label":"Probe","lane":"a","enabled":true,"hidden":false,"paused":false},
              {"stage":"fingerprint","label":"Fingerprint","lane":"a","enabled":true,"hidden":false,"paused":false},
              {"stage":"subtitle_gen","label":"Subtitles","lane":"b","enabled":true,"hidden":false,"paused":false},
              {"stage":"chapter_thumbs","label":"Chapter pictures","lane":"b","enabled":true,"hidden":false,"paused":false}],
            "queues":[
              {"stage":"probe","counts":{"pending":0,"ready":2,"running":1,"failed_open":2,"done_24h":38},"rate_per_min":1.5},
              {"stage":"fingerprint","counts":{"pending":0,"ready":5,"running":1,"failed_open":0,"done_24h":36},"rate_per_min":1.2},
              {"stage":"subtitle_gen","counts":{"pending":0,"ready":4,"running":1,"failed_open":1,"done_24h":11},"rate_per_min":0.2},
              {"stage":"chapter_thumbs","counts":{"pending":0,"ready":3,"running":1,"failed_open":1,"done_24h":24},"rate_per_min":0.8}]}"""

        /** The running jobs, one on each of [RUNNING]'s films, titled in the demo's language. */
        fun running(title: (String) -> String): String = buildJsonObject {
            put("host", "")
            putJsonArray("jobs") {
                RUNNING.zip(JOBS).forEachIndexed { i, (film, job) ->
                    val (stage, done, total) = job
                    addJsonObject {
                        put("id", 100 + i)
                        put("stage", stage)
                        put("state", if (total == 0) "claimed" else "running")
                        put("subject_kind", "video")
                        put("subject_id", film)
                        put("subject_label", title(film))
                        put("attempts", 1)
                        put("max_attempts", 3)
                        if (total != 0) {
                            putJsonObject("progress") {
                                put("done_units", done)
                                put("total_units", total)
                            }
                        }
                    }
                }
            }
        }.toString()

        /**
         * Needs attention: failures a home really has, each with the home's English sample (a
         * film's name inside one is a jumble of directions in Arabic; the Queue names the films).
         */
        val ISSUES: String = JsonObject(
            mapOf(
                "groups" to JsonArray(
                    listOf(
                        group("probe", "file_missing", "File is missing on disk", 2, "open: no such file or directory"),
                        group("subtitle_gen", "nas_timeout", "NAS read timed out", 1, "read: no answer in 30 s"),
                        group("scan", "permission_denied", "No permission to read the file", 1, "read: permission denied", "open_settings"),
                        group("fingerprint", "readback_mismatch", "Write did not read back correctly", 1, "the second read did not match the first"),
                        group("chapter_thumbs", "disk_full", "No space left on the disk", 1, "write: no space left on device"),
                    ),
                ),
            ),
        ).toString()

        private fun group(stage: String, cause: String, label: String, count: Int, sample: String, action: String = "retry") = buildJsonObject {
            put("stage", stage)
            put("cause", cause)
            put("label", label)
            put("count", count)
            put("action", action)
            put("sample_message", sample)
        }

        /** This home (the demo's name) and the two [machines] that work for it. */
        fun cluster(homeName: String, machines: List<String>): String = buildJsonObject {
            putJsonObject("home") {
                put("name", homeName)
                put("version", "0.3.184")
            }
            putJsonArray("nodes") {
                addJsonObject {
                    put("id", "n1"); put("name", machines[0]); put("state", "approved"); put("online", true)
                    put("os", "windows"); put("arch", "amd64"); put("version", "0.3.184")
                }
                addJsonObject {
                    put("id", "n2"); put("name", machines[1]); put("state", "approved"); put("online", true); put("drain", true)
                    put("os", "linux"); put("arch", "amd64"); put("version", "0.3.184")
                }
            }
        }.toString()

        /** The supervisor's processes on the home: all running, no crash. */
        const val PROCESSES = """{"available":true,"host":"","processes":[
            {"role":"api","state":"running","pid":101,"restarts":0,"crash_loop":false,"uptime_sec":266400},
            {"role":"streaming","state":"running","pid":102,"restarts":0,"crash_loop":false,"uptime_sec":266380},
            {"role":"pipeline","state":"running","pid":103,"restarts":0,"crash_loop":false,"uptime_sec":266370},
            {"role":"tv-slot","instance":"blue","state":"running","pid":104,"restarts":0,"crash_loop":false,"uptime_sec":266300}],
            "events":[]}"""
    }
}
