@file:androidx.annotation.OptIn(markerClass = [androidx.media3.common.util.UnstableApi::class])

package com.hamzalabs.maktaba.player.watch

import android.content.Context
import android.graphics.Typeface
import android.text.Spanned
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.Player
import androidx.media3.common.text.Cue
import androidx.media3.common.text.CueGroup
import androidx.media3.extractor.text.CueDecoder
import androidx.media3.extractor.text.CueEncoder
import androidx.media3.extractor.text.CuesWithTiming
import androidx.media3.extractor.text.SubtitleParser
import androidx.media3.ui.PlayerView
import androidx.test.core.app.ApplicationProvider
import com.google.common.collect.ImmutableList
import com.hamzalabs.maktaba.core.api.StreamSession
import com.hamzalabs.maktaba.core.subtitles.FontSpan
import com.hamzalabs.maktaba.core.subtitles.MarksFont
import com.hamzalabs.maktaba.core.subtitles.SubtitleMarks
import com.hamzalabs.maktaba.core.subtitles.SubtitleMarksParserFactory
import com.hamzalabs.maktaba.core.subtitles.quranApart
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/** The subtitle font that guesses vowel marks draws speech, and never the Quran. */
@RunWith(RobolectricTestRunner::class)
class SubtitleMarksTest {
    private val context: Context = ApplicationProvider.getApplicationContext()
    private val speech = "ثم ننتقل إلى الدرس التالي"
    private val verse = "الحمد لله رب العالمين"

    /** The cues of [vtt] as the player gets them: parsed while the segment loads, encoded, decoded. */
    private fun cues(vararg texts: String, factory: SubtitleParser.Factory = SubtitleMarksParserFactory()): List<Cue> {
        val vtt = "WEBVTT\n\n" + texts.withIndex().joinToString("") { (i, t) -> "00:0$i.000 --> 00:0$i.900\n$t\n\n" }
        val parser = factory.create(Format.Builder().setSampleMimeType(MimeTypes.TEXT_VTT).build())
        val out = mutableListOf<Cue>()
        parser.parse(vtt.toByteArray(), SubtitleParser.OutputOptions.allCues()) { c: CuesWithTiming ->
            val kept = CueEncoder().encode(c.cues, c.durationUs)
            out += CueDecoder().decode(c.startTimeUs, kept, 0, kept.size).cues
        }
        return out
    }

    private class FakePlayer(item: MediaItem, cues: List<Cue>) {
        var listener: Player.Listener? = null
        val player: Player = java.lang.reflect.Proxy.newProxyInstance(Player::class.java.classLoader, arrayOf(Player::class.java)) { _, m, a ->
            when (m.name) {
                "getCurrentMediaItem" -> item
                "getCurrentCues" -> CueGroup(ImmutableList.copyOf(cues), 0)
                "addListener" -> { listener = a[0] as Player.Listener; null }
                "removeListener" -> { listener = null; null }
                "equals" -> false
                "hashCode" -> 0
                else -> null
            }
        } as Player
    }

    private fun session(fields: String) = Json { ignoreUnknownKeys = true }.decodeFromString<StreamSession>("""{"session_id":"s",$fields}""")
    private val marked = session(""""mode":"transcode","manifest_url":"/m","quran_marked":true""")
    private fun item(s: StreamSession) = MediaItem.Builder().setUri("http://h/m").quranApart(s).build()

    /** Each text the view was given, with whether the font of the marks draws it. */
    private fun drawn(s: StreamSession, font: Typeface?, given: List<Cue>): Map<String, Boolean> {
        val view = PlayerView(context)
        // as PlayerView's own listener does, before this one
        view.subtitleView!!.setCues(given)
        val marks = SubtitleMarks(view)
        marks.font = font
        marks.attach(FakePlayer(item(s), given).player)
        return shown(view)
    }

    private fun shown(view: PlayerView): Map<String, Boolean> {
        val seen = mutableMapOf<String, Boolean>()
        val shown = androidx.media3.ui.SubtitleView::class.java.getDeclaredField("cues").apply { isAccessible = true }.get(view.subtitleView)
        @Suppress("UNCHECKED_CAST")
        (shown as List<Cue>).forEach { c -> seen[c.text.toString()] = (c.text as? Spanned)?.getSpans(0, c.text!!.length, FontSpan::class.java)?.isNotEmpty() == true }
        return seen
    }

    @Test
    fun theFontDrawsSpeechAndNotTheQuran() {
        val cues = cues(speech, "<c.quran>$verse</c>", "<v الشيخ><c.quran>الله الصمد</c>", "<v الشيخ>شكرا")
        assertEquals(
            mapOf(speech to true, verse to false, "الله الصمد" to false, "شكرا" to true),
            drawn(marked, Typeface.SERIF, cues),
        )
    }

    /** The view's own pixels: the font changes how speech looks, and leaves a verse as it was. */
    @Test
    @org.robolectric.annotation.GraphicsMode(org.robolectric.annotation.GraphicsMode.Mode.NATIVE)
    fun theMarksAreOnThePictureOfSpeechOnly() {
        fun picture(text: String, on: Boolean): android.graphics.Bitmap {
            val view = PlayerView(context)
            val marks = SubtitleMarks(view)
            marks.attach(FakePlayer(item(marked), cues(text)).player)
            if (!on) view.subtitleView!!.setCues(cues(text))
            if (on) marks.font = MarksFont.of(context)
            val w = android.view.View.MeasureSpec.makeMeasureSpec(960, android.view.View.MeasureSpec.EXACTLY)
            val h = android.view.View.MeasureSpec.makeMeasureSpec(540, android.view.View.MeasureSpec.EXACTLY)
            view.measure(w, h)
            view.layout(0, 0, 960, 540)
            val b = android.graphics.Bitmap.createBitmap(960, 540, android.graphics.Bitmap.Config.ARGB_8888)
            view.subtitleView!!.draw(android.graphics.Canvas(b))
            System.getenv("MAKTABA_SHOTS")?.let { d -> java.io.File(d, "android-${text.hashCode()}-$on.png").outputStream().use { b.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it) } }
            return b
        }
        assertFalse("speech gets the marks", picture(speech, false).sameAs(picture(speech, true)))
        assertTrue("a verse does not", picture("<c.quran>$verse</c>", false).sameAs(picture("<c.quran>$verse</c>", true)))
    }

    /** A subtitle file names its own voices, and may name one as speech is named here. */
    @Test
    fun aVoiceInTheFileCannotPassAVerseForSpeech() {
        val cues = cues("<v maktaba.speech><c.quran>$verse</c>", "<v maktaba.speech>$speech <c.quran>الله الصمد</c>")
        assertEquals(mapOf(verse to false, "$speech الله الصمد" to false), drawn(marked, Typeface.SERIF, cues))
    }

    @Test
    fun withoutTheChoiceNothingChanges() {
        val given = cues(speech, "<c.quran>$verse</c>")
        assertEquals(mapOf(speech to false, verse to false), drawn(marked, null, given))
        // chosen, then turned off, while it plays
        val view = PlayerView(context)
        view.subtitleView!!.setCues(given)
        val marks = SubtitleMarks(view)
        marks.attach(FakePlayer(item(marked), given).player)
        marks.font = Typeface.SERIF
        assertEquals(mapOf(speech to true, verse to false), shown(view))
        marks.font = null
        assertEquals(mapOf(speech to false, verse to false), shown(view))
    }

    @Test
    fun aHomeThatDoesNotMarkTheQuranOrAFilePlayedDirectlyNeverGetsTheFont() {
        for (s in listOf(
            session(""""mode":"transcode","manifest_url":"/m""""),
            session(""""mode":"transcode","manifest_url":"/m","quran_marked":false"""),
            session(""""mode":"direct","direct_url":"/d","quran_marked":true"""),
        )) assertEquals(mapOf(speech to false), drawn(s, Typeface.SERIF, cues(speech)))
    }

    /** Cues another parser made say nothing of whose they are: the usual font. */
    @Test
    fun aCueNobodyLookedAtKeepsTheUsualFont() {
        val plain = cues(speech, factory = androidx.media3.extractor.text.DefaultSubtitleParserFactory())
        assertEquals(mapOf(speech to false), drawn(marked, Typeface.SERIF, plain))
    }

    @Test
    fun theAppCarriesTheFontAndItsLicence() {
        assertNotNull(MarksFont.of(context))
        val size = java.util.zip.GZIPInputStream(context.assets.open("MaktabaTashkeel.ttfgz")).use { it.readBytes().size }
        assertTrue("$size bytes", size > 5_000_000)
        assertTrue(context.assets.open("OFL-MaktabaTashkeel.txt").use { it.readBytes().decodeToString() }.contains("Open Font License"))
    }
}
