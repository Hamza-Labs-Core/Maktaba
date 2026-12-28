@file:androidx.annotation.OptIn(markerClass = [androidx.media3.common.util.UnstableApi::class])

package com.hamzalabs.maktaba.core.subtitles

import android.content.Context
import android.graphics.Typeface
import android.text.SpannableString
import android.text.Spanned
import android.text.TextPaint
import android.text.style.MetricAffectingSpan
import android.util.Log
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.platform.LocalContext
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.Player
import androidx.media3.common.text.Cue
import androidx.media3.common.text.CueGroup
import androidx.media3.common.text.VoiceSpan
import androidx.media3.common.util.Consumer
import androidx.media3.extractor.text.CuesWithTiming
import androidx.media3.extractor.text.DefaultSubtitleParserFactory
import androidx.media3.extractor.text.SubtitleParser
import androidx.media3.ui.PlayerView
import com.hamzalabs.maktaba.core.api.StreamSession
import java.io.File
import java.io.IOException
import java.util.zip.GZIPInputStream
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

// The subtitle font that adds the vowel marks to Arabic by itself ("Maktaba Tashkeel",
// tools/fonts/bake_tashkeel.py), for the Player and the TV app. It guesses the marks, so it is
// off until chosen, and never draws the Quran. The streaming service writes the Quran's cues as
// <c.quran>…</c>, and says so in the session (`quran_marked`). Media3 drops a WebVTT class it
// does not know, so [SubtitleMarksParser] reads the class and says of every other cue that it is
// speech; only speech is drawn in the font. A cue nobody looked at keeps the usual font.


/** What a [MediaItem] whose session sets the Quran's cues apart carries as its tag. */
object QuranApart

/** Tags the item when [session] sets the Quran's cues apart: the permission goes with the stream. */
fun MediaItem.Builder.quranApart(session: StreamSession): MediaItem.Builder =
    if (session.setsQuranApart) setTag(QuranApart) else this

/** The voice every cue but the Quran's is given by [SubtitleMarksParser]. */
internal const val SPEECH = "maktaba.speech"

/** The voice the Quran's text is given: with it, no other voice makes a cue speech. */
private const val QURAN = "maktaba.quran"

/** Media3's own subtitle parsers, with [SubtitleMarksParser] over the WebVTT one. */
class SubtitleMarksParserFactory(private val base: SubtitleParser.Factory = DefaultSubtitleParserFactory()) : SubtitleParser.Factory {
    override fun supportsFormat(format: Format) = base.supportsFormat(format)
    override fun getCueReplacementBehavior(format: Format) = base.getCueReplacementBehavior(format)
    override fun create(format: Format): SubtitleParser {
        val parser = base.create(format)
        return if (format.sampleMimeType == MimeTypes.TEXT_VTT) SubtitleMarksParser(parser) else parser
    }
}

/**
 * Parses WebVTT with [base], and gives each cue but the Quran's the voice [SPEECH]. The Quran's
 * class is handed to [base] as a voice, which it keeps, on the cue's text.
 */
internal class SubtitleMarksParser(private val base: SubtitleParser) : SubtitleParser {
    override fun getCueReplacementBehavior() = base.cueReplacementBehavior
    override fun reset() = base.reset()

    override fun parse(data: ByteArray, offset: Int, length: Int, options: SubtitleParser.OutputOptions, output: Consumer<CuesWithTiming>) {
        val text = String(data, offset, length, Charsets.UTF_8).replace(QURAN_CLASS, "<v $QURAN>").toByteArray()
        base.parse(text, 0, text.size, options) { cues ->
            output.accept(CuesWithTiming(cues.cues.map(::voiced), cues.startTimeUs, cues.durationUs))
        }
    }

    private fun voiced(cue: Cue): Cue {
        val text = cue.text ?: return cue
        if (text.isEmpty() || text.voices().any { it.name == QURAN }) return cue
        val speech = SpannableString(text)
        speech.setSpan(VoiceSpan(SPEECH), 0, speech.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
        return cue.buildUpon().setText(speech).build()
    }

    private companion object {
        const val QURAN_CLASS = "<c.quran>"
    }
}

private fun CharSequence.voices(): List<VoiceSpan> =
    (this as? Spanned)?.getSpans(0, length, VoiceSpan::class.java)?.toList().orEmpty()

/** The cues with [font] on those that are speech; the others as they are. */
internal fun List<Cue>.inMarks(font: Typeface): List<Cue> = map { cue ->
    val text = cue.text
    val voices = text?.voices().orEmpty()
    // a subtitle file names its own voices: one called as SPEECH is does not outweigh the Quran's
    if (text == null || voices.none { it.name == SPEECH } || voices.any { it.name == QURAN }) return@map cue
    val drawn = SpannableString(text)
    drawn.setSpan(FontSpan(font), 0, drawn.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
    cue.buildUpon().setText(drawn).build()
}

/** A text's typeface (TypefaceSpan takes one only from Android 9). */
class FontSpan(val font: Typeface) : MetricAffectingSpan() {
    override fun updateMeasureState(paint: TextPaint) { paint.typeface = font }
    override fun updateDrawState(paint: TextPaint) { paint.typeface = font }
}

/**
 * Draws a [PlayerView]'s subtitles in the font of the marks, while the choice is on and the
 * item that plays sets the Quran's cues apart. Attach after the view has its player: its own
 * listener puts the cues up first.
 */
class SubtitleMarks(private val view: PlayerView) : Player.Listener {
    private var player: Player? = null

    /** null: the usual font. A change is drawn at once. */
    var font: Typeface? = null
        set(value) {
            if (field === value) return
            field = value
            player?.let { view.subtitleView?.setCues(drawn(it.currentCues.cues)) }
        }

    fun attach(next: Player?) {
        if (next === player) return
        player?.removeListener(this)
        player = next
        next?.addListener(this)
        next?.let { onCues(it.currentCues) }
    }

    override fun onCues(cueGroup: CueGroup) {
        if (font != null) view.subtitleView?.setCues(drawn(cueGroup.cues))
    }

    private fun drawn(cues: List<Cue>): List<Cue> {
        val font = font
        val apart = player?.currentMediaItem?.localConfiguration?.tag === QuranApart
        return if (font != null && apart) cues.inMarks(font) else cues
    }
}

/** The font while it is chosen ([on]), once it is read; null until then, and in an app that does not carry it. */
@Composable
fun marksFont(on: Boolean): Typeface? {
    val context = LocalContext.current.applicationContext
    val font by produceState<Typeface?>(null, on) { value = if (on) withContext(Dispatchers.IO) { MarksFont.of(context) } else null }
    return font
}

/** The font, unpacked from the app's assets to its files once (Android reads no packed font). */
object MarksFont {
    private const val ASSET = "MaktabaTashkeel.ttfgz"
    private var font: Typeface? = null
    private var failed = false

    /** The font; null when the app does not carry it or it could not be read. Reads files: call it off the main thread first. */
    @Synchronized
    fun of(context: Context): Typeface? {
        font?.let { return it }
        if (failed) return null
        return try {
            // named after the app's build: an update may bring another font
            val built = context.packageManager.getPackageInfo(context.packageName, 0).lastUpdateTime
            val file = File(context.codeCacheDir, "MaktabaTashkeel-$built.ttf")
            if (!file.exists()) {
                val part = File.createTempFile("tashkeel", null, context.codeCacheDir)
                context.assets.open(ASSET).use { packed -> GZIPInputStream(packed).use { from -> part.outputStream().use(from::copyTo) } }
                if (!part.renameTo(file)) throw IOException("the font could not be kept")
            }
            Typeface.createFromFile(file).also { font = it }
        } catch (e: Exception) {
            failed = true
            Log.w("Maktaba", "the subtitle font is not available", e)
            null
        }
    }
}
