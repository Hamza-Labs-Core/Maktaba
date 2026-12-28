package com.hamzalabs.maktaba.desktop.mpv

import androidx.compose.ui.graphics.toAwtImage
import com.hamzalabs.maktaba.desktop.PlayRequest
import com.hamzalabs.maktaba.desktop.Playback
import com.hamzalabs.maktaba.desktop.TestHome
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import mockwebserver3.MockResponse
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import java.io.File
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger

/**
 * Story 13.18 against the libmpv the Player carries, built by libmpv/build.sh (CI's Desktop
 * Player job sets MAKTABA_LIBMPV_DIR to it and MAKTABA_TEST_MEDIA to files ffmpeg made in the
 * job; elsewhere these tests are skipped):
 *  - T01: a 1080p H.264 MKV with AC-3 5.1 plays directly, no playlist asked for, its first
 *    frame within 1.5 s on Linux (the time is printed on both systems);
 *  - T02: a 4K HEVC 10-bit MKV plays directly, and the hardware decoder in use is known;
 *  - T05: a file that does not decode opens once more as a transcode, and plays;
 *  - T07 at run time: the library says it was configured without GPL;
 *  - story 13.19's T04 and T05: the decoder probe on the committed clips, and the audio
 *    device's channels.
 *
 * Story 13.20, on test-media.sh's `subs-ar.mkv` (a black 1280x720 picture; an Arabic SRT, an
 * Arabic ASS whose style names Arial in green, and the committed PGS, each on from 1 s to 29 s)
 * and a sidecar the pretend home serves:
 *  - T05: each, chosen in the menu, is drawn by mpv; the frame is compared on Linux with its
 *    reference (src/test/resources/references/mpv-subs-*.png, reviewed once for Arabic joined
 *    and right to left), as FrameReferencesTest does;
 *  - T06: Large and Yellow: the SRT line yellow and about 1.3 times as tall, the ASS line as
 *    tall too in its own green, the PGS picture as authored;
 *  - a forced track of `subs/forced.mkv` (made with ffmpeg and committed: a small black picture,
 *    silent Arabic and English audio, an Arabic SRT, then a forced Arabic and a forced English
 *    one) shows while subtitles are off, in the language of the audio playing, and again once a
 *    chosen track is turned off.
 *
 * And a video opened paused (a renewed address while paused) shows its picture.
 */
class MpvRealTest {
    private val dir = System.getenv("MAKTABA_LIBMPV_DIR")
    private val media = System.getenv("MAKTABA_TEST_MEDIA")?.let(::File)
    private val home = TestHome()
    private val thread = Executors.newSingleThreadExecutor { r -> Thread(r, "test-main").apply { isDaemon = true } }
    private val main = thread.asCoroutineDispatcher()
    private val scope = CoroutineScope(SupervisorJob() + main)
    private val background = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val opened = AtomicInteger()
    private var playback: Playback? = null

    private fun lib(): LibMpv {
        assumeTrue("MAKTABA_LIBMPV_DIR is not set", dir != null)
        val l = MpvLoad.from(dir)
        assertTrue("libmpv: $l", l is MpvLoad.Loaded)
        return (l as MpvLoad.Loaded).lib
    }

    private fun file(name: String): File {
        assumeTrue("MAKTABA_TEST_MEDIA is not set", media != null)
        return File(media, name).also { assertTrue("$it is missing", it.isFile) }
    }

    @After
    fun tearDown() {
        playback?.let { p -> runBlocking(main) { p.close() } }
        home.close()
        thread.shutdown()
    }

    /** Serves [f] with ranges, as the home does: mpv reads a track chosen later by seeking back. */
    private fun serve(path: String, f: File) = home.answer("GET $path") { r ->
        val bytes = f.readBytes()
        val m = Regex("bytes=(\\d+)-(\\d*)").matchEntire(r.headers["Range"].orEmpty())
        val from = m?.groupValues?.get(1)?.toInt() ?: 0
        val to = m?.groupValues?.get(2)?.toIntOrNull()?.coerceAtMost(bytes.size - 1) ?: (bytes.size - 1)
        val b = MockResponse.Builder().addHeader("Content-Type", "video/x-matroska").addHeader("Accept-Ranges", "bytes")
        when {
            m == null -> b.code(200)
            from >= bytes.size -> return@answer b.code(416).addHeader("Content-Range", "bytes */${bytes.size}").build()
            else -> b.code(206).addHeader("Content-Range", "bytes $from-$to/${bytes.size}")
        }
        b.body(Buffer().apply { write(bytes, from, to - from + 1) }).build()
    }

    /** Plays the sessions [paths] answer in turn and returns the time to the first frame, in ms. */
    private fun firstFrameMs(lib: LibMpv, vararg paths: String): Long {
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv","desktop-player"]}""")
        home.answer("POST /api/stream/sessions") {
            val n = opened.incrementAndGet()
            val path = paths[(n - 1).coerceAtMost(paths.size - 1)]
            TestHome.json("""{"session_id":"s$n","mode":"direct","direct_url":"$path"}""")
        }
        val p = Playback(home.client, scope, background, signedOut = {}, engine = { MpvPlayers(lib, null) })
        playback = p
        val start = System.nanoTime()
        runBlocking { withContext(main) { p.play(PlayRequest("v1", "v1", startSec = 0)) } }
        val end = System.currentTimeMillis() + 20_000
        while (System.currentTimeMillis() < end) {
            val v = runBlocking { withContext(main) { p.player } } as? MpvVideo
            if (v != null) {
                v.resize(1280, 720)
                if (v.frame != null && opened.get() == paths.size) return (System.nanoTime() - start) / 1_000_000
            }
            Thread.sleep(5)
        }
        throw AssertionError("no frame in 20 s; the home was asked ${home.seen.map { it.method + " " + it.url.encodedPath }}")
    }

    private fun bodies() = home.asked("POST /api/stream/sessions").map { it.body!!.utf8() }

    @Test
    fun t01_aFileWithAc3FiveOnePlaysDirectlyAndStartsWithinASecondAndAHalf() {
        val lib = lib()
        serve("/stream/film.mkv", file("h264-ac3-51-1080p.mkv"))
        val ms = firstFrameMs(lib, "/stream/film.mkv")
        println("T01 time to first frame (libmpv, direct, ${System.getProperty("os.name")}): $ms ms")
        assertTrue(bodies().single(), bodies().single().contains("\"client_profile\":\"desktop-mpv\""))
        assertTrue("a playlist was asked for", home.seen.none { it.url.encodedPath.endsWith(".m3u8") })
        if (System.getProperty("os.name").startsWith("Linux")) assertTrue("first frame after $ms ms", ms < 1_500)
    }

    @Test
    fun t02_hevcTenBitPlaysDirectlyAndTheDecoderIsKnown() {
        val lib = lib()
        serve("/stream/hevc.mkv", file("hevc-10bit-2160p.mkv"))
        val ms = firstFrameMs(lib, "/stream/hevc.mkv")
        val v = runBlocking { withContext(main) { playback!!.player } } as MpvVideo
        val end = System.currentTimeMillis() + 5_000
        while (v.hwdec == null && System.currentTimeMillis() < end) Thread.sleep(20)
        println("T02 HEVC 10-bit 2160p: first frame $ms ms, hwdec-current ${v.hwdec}")
        assertTrue("hwdec-current unknown", v.hwdec != null)
    }

    @Test
    fun t05_aFileThatDoesNotDecodeOpensOnceAsATranscode() {
        val lib = lib()
        home.answer("GET /stream/broken.mkv") { MockResponse.Builder().code(200).body("this is not a video").build() }
        serve("/stream/film.mkv", file("h264-ac3-51-1080p.mkv"))
        firstFrameMs(lib, "/stream/broken.mkv", "/stream/film.mkv")
        assertTrue(bodies()[1], bodies()[1].contains("\"force_transcode\":true"))
    }

    /**
     * Story 13.19 T04: the decoder probe on the committed clips. Every codec decodes, mpv's
     * hwdec-current is read for each ("no" on the runners, which have no GPU decoder), the
     * report is built, and it takes under 5 s on the Linux runner (asserted there only; Windows'
     * time and each clip's speed are printed, for both).
     */
    @Test
    fun t1319_04_theProbeDecodesEveryClip() {
        val lib = lib()
        val dir = kotlin.io.path.createTempDirectory("probe").toFile()
        try {
            val clips = Probe.extractClips(File(dir, "clips"))
            val decoder = MpvProbeDecoder(lib)
            try {
                val key = ProbeKey.of(decoder.version)
                val start = System.nanoTime()
                val r = Probe(decoder, clips, ProbeCache(File(dir, "probe.json")), key.toString()).run()
                val ms = (System.nanoTime() - start) / 1_000_000
                val report = DeviceReport().apply { probe = r }
                println("T04 probe (${System.getProperty("os.name")}): $ms ms; ${report.describe()}")
                assertTrue("incomplete: $r", r.complete && r.clips.size == Probe.CLIPS.size)
                for (c in r.clips) {
                    assertTrue("${c.codec} ${c.bitDepth}-bit did not decode", c.decoded)
                    assertTrue("${c.codec}: hwdec-current not read", c.hwdec != null)
                    if (!c.hardware) assertTrue("${c.codec}: no speed", (c.softwareFps ?: 0.0) > 0)
                }
                val caps = DesktopCaps.build(r.clips, null)
                assertEquals(DesktopCaps.CODECS, caps.video.map { it.codec })
                // the 5 s budget is held on the Linux runner only; Windows' time is printed, and
                // both stay within the probe's own 20 s bound
                assertTrue("the probe took $ms ms, over its bound", ms < Probe.BOUND_MS)
                if (System.getProperty("os.name").startsWith("Linux")) assertTrue("the probe took $ms ms on Linux, over 5 s", ms < 5_000)
                for (c in r.clips) println("T04   ${c.codec} ${c.bitDepth}-bit: hwdec ${c.hwdec}, %.1f fps at 2160p".format(c.softwareFps ?: 0.0))
                // run again with the same key: read back, nothing decoded
                val again = System.nanoTime()
                assertEquals(r, Probe(decoder, clips, ProbeCache(File(dir, "probe.json")), key.toString()).run())
                assertTrue((System.nanoTime() - again) / 1_000_000 < 500)
            } finally {
                decoder.close()
            }
        } finally {
            dir.deleteRecursively()
        }
    }

    /**
     * Story 13.19 T05: the audio device's channels, on the runner's audio (none on the Linux
     * runner, the default device on Windows): a count, or the field left out, with no error.
     */
    @Test
    fun t1319_05_theAudioDevicesChannels() {
        val lib = lib()
        val dir = kotlin.io.path.createTempDirectory("probe").toFile()
        try {
            val clips = Probe.extractClips(dir)
            val decoder = MpvProbeDecoder(lib)
            try {
                val start = System.nanoTime()
                val n = decoder.channels(File(clips, Probe.SILENCE), 3_000)
                println("T05 audio channels (${System.getProperty("os.name")}): ${n ?: "no device"} in ${(System.nanoTime() - start) / 1_000_000} ms")
                assertTrue("channels: $n", n == null || n in 1..64)
                val j = DesktopCaps.build(emptyList(), n).toJson()
                assertEquals(n != null, "max_audio_channels" in j)
            } finally {
                decoder.close()
            }
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test
    fun t07_theLibraryIsNotConfiguredGpl() {
        val lib = lib()
        val c = lib.mpv_create()!!
        try {
            // properties are read once the handle is initialized; nothing to show or play here
            lib.mpv_set_option_string(c, "vo", "null")
            lib.mpv_set_option_string(c, "ao", "null")
            assertTrue("mpv_initialize", lib.mpv_initialize(c) >= 0)
            val p = lib.mpv_get_property_string(c, "mpv-configuration")!!
            val conf = p.getString(0, "UTF-8").also { lib.mpv_free(p) }
            println("mpv-configuration: $conf")
            assertTrue(conf, conf.contains("gpl=false"))
        } finally {
            lib.mpv_terminate_destroy(c)
        }
    }

    // ---------- story 13.20: subtitles drawn by mpv ----------

    @get:org.junit.Rule val tmp = org.junit.rules.TemporaryFolder()

    /** mpv's log of each player made (build/reports/mpv/). */
    private val mpvLogs: MutableList<File> = java.util.Collections.synchronizedList(mutableListOf())

    /** The Player's caption face, from its resources, in a folder libass reads (as Engine's). */
    private fun fonts(): File = tmp.newFolder().also { d ->
        for (name in listOf("ibm_plex_sans_arabic_regular.ttf", "ibm_plex_sans_arabic_semibold.ttf")) {
            javaClass.classLoader.getResourceAsStream(name)?.use { File(d, name).writeBytes(it.readBytes()) }
        }
    }

    /**
     * subs-ar.mkv played directly from 3 s with [values]' size and colour, the pretend home
     * offering an English sidecar; returns once the menu has the sidecar and the file's three tracks.
     */
    private fun playSubtitled(lib: LibMpv, values: com.hamzalabs.maktaba.core.playback.PlaybackValues): Playback {
        serve("/stream/subs.mkv", file("subs-ar.mkv"))
        home.answer("GET /api/stream/capabilities", """{"client_profiles":["desktop-mpv","desktop-player"]}""")
        home.answer("POST /api/stream/sessions") {
            val n = opened.incrementAndGet()
            TestHome.json("""{"session_id":"s$n","mode":"direct","direct_url":"/stream/subs.mkv","stream_sig":"sig$n"}""")
        }
        home.answer("GET /api/videos/v1/subtitles", """{"items":[{"id":1,"language":"en","format":"srt","source":"external"}]}""")
        // the position posted every 10 s: a home that does not know the session would end the stream
        for (n in 1..4) home.answer("POST /api/stream/sessions/s$n/progress", "{}")
        home.answer("GET /stream/s1/subs/sidecar/en.vtt") {
            MockResponse.Builder().code(200).addHeader("Content-Type", "text/vtt")
                .body("WEBVTT\n\n00:00:01.000 --> 00:00:29.000\nWelcome to Maktaba\n").build()
        }
        val fonts = fonts()
        // mpv's own log for each player, kept with the job's reports
        val extra = {
            val f = File("build/reports/mpv/${System.nanoTime()}.log").absoluteFile.also { it.parentFile.mkdirs() }
            mpvLogs += f
            mapOf("log-file" to f.path, "msg-level" to "all=v")
        }
        val p = Playback(home.client, scope, background, signedOut = {}, settings = { values }, engine = { MpvPlayers(lib, fonts, extra) }, log = { println("log: $it") })
        playback = p
        // from the start: each line is on from 1 s to 29 s
        runBlocking { withContext(main) { p.play(PlayRequest("v1", "v1", startSec = 0)) } }
        val end = System.currentTimeMillis() + 20_000
        while (runBlocking { withContext(main) { p.subtitleOptions.size } } < 4) {
            if (System.currentTimeMillis() > end) throw AssertionError("no subtitles menu: ${runBlocking { withContext(main) { p.subtitleOptions } }}")
            Thread.sleep(20)
        }
        return p
    }

    /** A drawn line: its box in the lower part of the picture, and the mean colour of its brightest pixels. */
    private data class Line(val pixels: Int, val height: Int, val r: Int, val g: Int, val b: Int, val green: Int = 0, val white: Int = 0)

    private fun line(img: java.awt.image.BufferedImage): Line {
        var n = 0
        var top = Int.MAX_VALUE
        var bottom = -1
        var core = 0
        var green = 0
        var white = 0
        var r = 0L
        var g = 0L
        var b = 0L
        for (y in img.height * 6 / 10 until img.height) for (x in 0 until img.width) {
            val p = img.getRGB(x, y)
            val (pr, pg, pb) = Triple(p shr 16 and 255, p shr 8 and 255, p and 255)
            val m = maxOf(pr, pg, pb)
            if (m > 96) {
                n++
                top = minOf(top, y)
                bottom = maxOf(bottom, y)
            }
            if (pg > 180 && pr < 100 && pb < 100) green++
            if (pr > 200 && pg > 200 && pb > 200) white++
            if (m > 200) {
                core++
                r += pr
                g += pg
                b += pb
            }
        }
        return if (core == 0) Line(n, 0, 0, 0, 0, green, white)
        else Line(n, bottom - top + 1, (r / core).toInt(), (g / core).toInt(), (b / core).toInt(), green, white)
    }

    /** Chooses [title]'s subtitle (null: the home's sidecar) and returns the frame once a line is on it. */
    /**
     * How each track's line is told apart on screen, chosen in the order SRT, ASS, PGS (so the
     * frame is never the track's before): the ASS is green, the others are not.
     */
    private fun looks(title: String): (Line) -> Boolean = when (title) {
        "ASS" -> { l -> l.green > 100 }
        else -> { l -> l.pixels > 300 && l.green == 0 }
    }

    private fun drawn(p: Playback, title: String?, shows: (Line) -> Boolean = { it.pixels > 300 }): java.awt.image.BufferedImage {
        runBlocking {
            withContext(main) {
                val o = if (title == null) p.subtitleOptions.first { it.kind == com.hamzalabs.maktaba.desktop.watch.SubtitleOption.Kind.Home }
                else p.subtitleOptions.first { it.name == title }
                p.chooseSubtitle(o)
            }
        }
        val end = System.currentTimeMillis() + 15_000
        var last: Line? = null
        while (System.currentTimeMillis() < end) {
            val v = runBlocking { withContext(main) { p.player } } as? MpvVideo
            v?.resize(1280, 720)
            val f = v?.frame
            if (f != null) {
                val img = f.toAwtImage()
                last = line(img)
                if (shows(last)) return img
            }
            Thread.sleep(50)
        }
        val v = runBlocking { withContext(main) { p.player } } as? MpvVideo
        val state = listOf("time-pos", "sid", "sub-text", "current-tracks/sub/codec", "track-list/count", "vo-configured", "osd-dimensions/w")
            .joinToString(", ") { "$it=${v?.property(it)}" }
        val playing = runBlocking { withContext(main) { "position ${p.positionMs} ms, playing ${p.playing}, problem ${p.problem}, note ${p.note}, sessions ${opened.get()}, players ${mpvLogs.size}, frame ${v?.frame != null}" } }
        last?.let { _ ->
            (runBlocking { withContext(main) { p.player } } as? MpvVideo)?.frame?.let { f ->
                javax.imageio.ImageIO.write(f.toAwtImage(), "png", File("build/reports/mpv/${title ?: "sidecar"}-missed.png").also { it.parentFile.mkdirs() })
            }
        }
        val lines = mpvLogs.flatMap { f -> listOf("--- ${f.name}") + f.takeIf { it.isFile }?.readLines().orEmpty().filter { l -> "[d]" !in l }.takeLast(40) }
        throw AssertionError("${title ?: "the sidecar"}: no line drawn (last $last); mpv: $state; $playing\n" + lines.joinToString("\n"))
    }

    /** The frames with no committed reference yet. */
    private val missing = mutableListOf<String>()

    /**
     * As FrameReferencesTest, but within the line ([SubtitleReference]): compared on Linux with
     * src/test/resources/references/[name].png; a missing one is written and fails.
     */
    private fun reference(name: String, img: java.awt.image.BufferedImage) {
        val build = File("build")
        File(build, "mpv-references").also { it.mkdirs() }.let { javax.imageio.ImageIO.write(img, "png", File(it, "$name.png")) }
        if (!System.getProperty("os.name").orEmpty().startsWith("Linux")) return
        val ref = File("src/test/resources/references/$name.png")
        if (!ref.exists()) {
            File(build, "new-references").also { it.mkdirs() }.let { javax.imageio.ImageIO.write(img, "png", File(it, "$name.png")) }
            missing += name // each is drawn and written before the test says so
            return
        }
        val want = javax.imageio.ImageIO.read(ref)
        val why = SubtitleReference.differs(want, img) ?: return
        File(build, "reference-diffs").also { it.mkdirs() }.let { javax.imageio.ImageIO.write(img, "png", File(it, "$name.png")) }
        throw AssertionError("$name: $why")
    }

    @Test
    fun s13_20_t05_eachSubtitleIsDrawnByMpv() {
        val lib = lib()
        val p = playSubtitled(lib, com.hamzalabs.maktaba.core.playback.PlaybackValues())
        val names = runBlocking { withContext(main) { p.subtitleOptions.map { it.kind to (it.name ?: it.language) } } }
        println("13.20 T05 menu: $names")
        for (title in listOf("SRT", "ASS", "PGS")) {
            val img = drawn(p, title, looks(title))
            println("13.20 T05 $title: ${line(img)}")
            reference("mpv-subs-${title.lowercase()}", img)
        }
        // the sidecar after the ASS: its own white line shows, and the ASS's green one is gone
        val ass = line(drawn(p, "ASS", looks("ASS")))
        assertTrue("the ASS line is green: $ass", ass.green > 100)
        val sidecar = drawn(p, null) { it.green == 0 && it.white > 300 }
        println("13.20 T05 sidecar: ${line(sidecar)}")
        reference("mpv-subs-sidecar", sidecar)
        assertTrue("no committed reference for $missing; this run wrote build/new-references (look at each: the Arabic joined and right to left; commit it)", missing.isEmpty())
        assertTrue("the sidecar was asked for through the proxy, signed", home.seen.any { it.url.encodedPath == "/stream/s1/subs/sidecar/en.vtt" && it.url.queryParameter("sig") == "sig1" })
    }

    @Test
    fun s13_20_t06_largeAndYellowApplyToTextWithoutItsOwnStyle() {
        val lib = lib()
        val plain = playSubtitled(lib, com.hamzalabs.maktaba.core.playback.PlaybackValues())
        val srt = line(drawn(plain, "SRT", looks("SRT")))
        val ass = line(drawn(plain, "ASS", looks("ASS")))
        val pgs = line(drawn(plain, "PGS", looks("PGS")))
        runBlocking { withContext(main) { plain.close() } }
        opened.set(0)
        val big = playSubtitled(
            lib,
            com.hamzalabs.maktaba.core.playback.PlaybackValues(
                subtitleSize = com.hamzalabs.maktaba.core.playback.SubtitleSize.Large,
                subtitleColour = com.hamzalabs.maktaba.core.playback.SubtitleColour.Yellow,
            ),
        )
        val srtBig = line(drawn(big, "SRT", looks("SRT")))
        val assBig = line(drawn(big, "ASS", looks("ASS")))
        val pgsBig = line(drawn(big, "PGS", looks("PGS")))
        println("13.20 T06 SRT $srt -> $srtBig; ASS $ass -> $assBig; PGS $pgs -> $pgsBig")
        // the SRT: white, then yellow (#FFE14D: red and green high, blue low), about 1.3 times as tall
        assertTrue("SRT white: $srt", srt.b > 200 && srt.g > 200)
        assertTrue("SRT yellow: $srtBig", srtBig.r > 200 && srtBig.g > 180 && srtBig.b < 140)
        val srtRatio = srtBig.height.toDouble() / srt.height
        assertTrue("SRT larger: $srtRatio", srtRatio in 1.15..1.5)
        // the ASS: its own green both times, larger too (sub-ass-override=scale)
        assertTrue("ASS green: $ass, $assBig", ass.g > 200 && ass.r < 100 && assBig.g > 200 && assBig.r < 100)
        val assRatio = assBig.height.toDouble() / ass.height
        assertTrue("ASS larger: $assRatio", assRatio in 1.15..1.5)
        // the PGS picture as authored: neither size nor colour
        assertTrue("PGS the same size: $pgs, $pgsBig", kotlin.math.abs(pgsBig.height - pgs.height) <= 2)
        assertTrue("PGS white: $pgsBig", pgsBig.b > 200)
    }

    /** What a video alone (no [Playback]) tells; [on]: the home has subtitles. */
    private class Told(on: Boolean = true) : com.hamzalabs.maktaba.desktop.VideoEvents {
        override val volume = 1f
        override val muted = false
        override val subtitlesOn = on
        @Volatile var audio: List<com.hamzalabs.maktaba.desktop.AudioOption>? = null
        @Volatile var subs: List<com.hamzalabs.maktaba.desktop.watch.FileSubtitle>? = null
        val failed: MutableList<String> = java.util.Collections.synchronizedList(mutableListOf())
        override fun ready(durationMs: Long?, audio: List<com.hamzalabs.maktaba.desktop.AudioOption>) {
            this.audio = audio
        }
        override fun subtitleTracks(tracks: List<com.hamzalabs.maktaba.desktop.watch.FileSubtitle>) {
            subs = tracks
        }
        override fun position(ms: Long) {}
        override fun playing(on: Boolean) {}
        override fun failed(why: String) {
            failed += why
        }
        override fun ended() {}
    }

    private fun until(v: MpvVideo, told: Told, what: String, ok: () -> Boolean) {
        val end = System.currentTimeMillis() + 20_000
        while (!ok()) {
            if (System.currentTimeMillis() > end) throw AssertionError("never: $what (failed ${told.failed}; sid ${v.property("sid")}; frame ${v.frame != null}; mpv ${v.state()})")
            Thread.sleep(20)
        }
    }

    @Test
    fun s13_22_aVideoOpenedPausedShowsItsPicture() {
        val lib = lib()
        val told = Told()
        // the size is known before the first frame, as when a reopen replaces a player on screen
        val v = MpvVideo(lib, file("h264-ac3-51-1080p.mkv").absolutePath, 10_000, autoplay = false, told, null)
        try {
            v.resize(1280, 720)
            until(v, told, "a frame of a video opened paused") { v.frame != null }
            assertEquals("yes", v.property("pause"))
            val img = v.frame!!.toAwtImage()
            var bright = 0
            for (y in 0 until img.height) for (x in 0 until img.width) {
                val p = img.getRGB(x, y)
                if (maxOf(p shr 16 and 255, p shr 8 and 255, p and 255) > 96) bright++
            }
            val share = bright.toDouble() / (img.width * img.height)
            println("13.22 a video opened paused: ${"%.2f".format(share)} of its picture is bright (${v.state()})")
            // testsrc2 is colour bars all over: a black frame has none
            assertTrue("a black frame: $share of it is bright", share > 0.25)
            // the same while it stays paused: the picture does not go
            Thread.sleep(500)
            assertTrue("the picture went", v.shown != null && told.failed.isEmpty())
        } finally {
            v.dispose()
        }
    }

    @Test
    fun s13_20_offShowsTheForcedTrackOfTheAudiosLanguage() {
        val lib = lib()
        val path = File("src/test/resources/subs/forced.mkv").also { assertTrue("$it is missing", it.isFile) }.absolutePath
        val told = Told()
        val v = MpvVideo(lib, path, 0, autoplay = true, told, null)
        try {
            v.resize(320, 180)
            until(v, told, "its tracks") { told.subs?.size == 3 && told.audio?.size == 2 }
            // from the start: Arabic is heard, its forced track (the second) shows
            until(v, told, "the forced Arabic track at the start") { v.property("sid") == "2" }
            val arabic = com.hamzalabs.maktaba.desktop.watch.SubtitleOption("Full", "ara", com.hamzalabs.maktaba.desktop.watch.SubtitleOption.Kind.File, trackId = "1")
            v.selectSubtitle(arabic)
            until(v, told, "the track chosen") { v.property("sid") == "1" }
            // off: the chosen track goes, the forced one is back
            v.selectSubtitle(null)
            until(v, told, "the forced Arabic track once off") { v.property("sid") == "2" }
            // another audio: the forced track of its language
            v.selectAudio(1)
            until(v, told, "the forced English track") { v.property("sid") == "3" }
            // a chosen track stays with another audio
            v.selectSubtitle(arabic)
            until(v, told, "the track chosen again") { v.property("sid") == "1" }
            v.selectAudio(0)
            until(v, told, "the Arabic audio") { v.property("aid") == "1" }
            Thread.sleep(300)
            assertEquals("1", v.property("sid"))
            println("13.20 forced tracks follow the audio while subtitles are off")
        } finally {
            v.dispose()
        }
        // the home has no subtitles: none at all
        val none = Told(on = false)
        val w = MpvVideo(lib, path, 0, autoplay = true, none, null)
        try {
            w.resize(320, 180)
            until(w, none, "its picture") { w.frame != null && none.subs?.size == 3 }
            assertEquals("no", w.property("sid"))
        } finally {
            w.dispose()
        }
    }

    /**
     * The real font through the real libass. The words have no dots, so in a usual face they are
     * three pieces; the marks are pieces of their own. The same caption where libass has no such
     * font is the control: it falls back to the usual face, as large, and adds none.
     */
    @Test
    fun theFontOfTheMarksDrawsMarksOnACaption() {
        val lib = lib()
        val usual = java.nio.file.Files.createTempDirectory("fonts").toFile()
        val cache = java.nio.file.Files.createTempDirectory("cache").toFile()
        val face = "ibm_plex_sans_arabic_regular.ttf"
        File(usual, face).writeBytes(javaClass.classLoader.getResourceAsStream(face)!!.use { it.readBytes() })
        val path = File("src/test/resources/subs/forced.mkv").absolutePath
        fun pieces(fonts: File?, marks: Boolean): Int {
            val told = Told()
            val v = MpvVideo(lib, path, 0, autoplay = false, told, usual, captionFontsDir = fonts)
            try {
                v.resize(1280, 720)
                until(v, told, "its picture") { v.frame != null }
                v.caption("سلام محمد", rtl = true, scale = 1.3f, marks = marks)
                until(v, told, "the caption") { v.frame!!.toAwtImage().pieces() > 0 }
                Thread.sleep(300)
                return v.frame!!.toAwtImage().pieces()
            } finally {
                v.dispose()
            }
        }
        try {
            val plain = pieces(usual, marks = false)
            val without = pieces(usual, marks = true)
            val marked = pieces(com.hamzalabs.maktaba.desktop.MarksFont.beside(usual, cache), marks = true)
            println("the font of the marks: $plain pieces in the usual font, $without with no such font, $marked in it")
            assertEquals("the control: a missing font adds nothing", plain, without)
            assertTrue("$marked pieces are not $plain and marks", marked >= plain + 3)
        } finally {
            usual.deleteRecursively()
            cache.deleteRecursively()
        }
    }

    /** How many separate white shapes are over the black picture (specks left out). */
    private fun java.awt.image.BufferedImage.pieces(): Int {
        val lit = Array(height) { y -> BooleanArray(width) { x -> (getRGB(x, y) and 255) > 160 } }
        var count = 0
        for (y in 0 until height) for (x in 0 until width) {
            if (!lit[y][x]) continue
            var size = 0
            val next = ArrayDeque(listOf(x to y))
            lit[y][x] = false
            while (next.isNotEmpty()) {
                val (cx, cy) = next.removeLast()
                size++
                for (ny in cy - 1..cy + 1) for (nx in cx - 1..cx + 1) {
                    if (ny in 0 until height && nx in 0 until width && lit[ny][nx]) {
                        lit[ny][nx] = false
                        next += nx to ny
                    }
                }
            }
            if (size >= 6) count++
        }
        return count
    }
}
