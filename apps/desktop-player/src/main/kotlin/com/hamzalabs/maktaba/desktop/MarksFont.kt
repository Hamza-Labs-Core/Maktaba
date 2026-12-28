package com.hamzalabs.maktaba.desktop

import com.hamzalabs.maktaba.desktop.mpv.cacheBase
import java.io.File
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.util.zip.GZIPInputStream

/**
 * The subtitle font that adds the vowel marks to Arabic by itself ("Maktaba Tashkeel",
 * tools/fonts/bake_tashkeel.py), packed in the Player's resources. It guesses the marks: off
 * until chosen, and never for the Quran ([Playback.captionMarks]).
 */
object MarksFont {
    const val FAMILY = "Maktaba Tashkeel"
    private const val RESOURCE = "MaktabaTashkeel.ttfgz"
    private var fx: javafx.scene.text.Font? = null
    private var fxFailed = false

    /** For JavaFX's captions, at [size]; null when it cannot be read. Kept: a caption asks for it each time its size changes. */
    @Synchronized
    fun fx(size: Double): javafx.scene.text.Font? {
        if (fx == null && !fxFailed) {
            fx = runCatching { packed()?.use { javafx.scene.text.Font.loadFont(GZIPInputStream(it), size) } }.getOrNull()
            fxFailed = fx == null
        }
        return fx?.let { javafx.scene.text.Font.font(it.family, size) }
    }

    /**
     * A folder for libass with this font and those of [usual], or [usual] when it cannot be made
     * (the captions then keep the usual font). The font is unpacked once, and again when the app
     * brings another.
     */
    @Synchronized
    fun beside(usual: File?, base: File = File(cacheBase(), "maktaba-player/fonts-marks")): File? = runCatching {
        base.mkdirs()
        usual?.listFiles().orEmpty().filter { it.isFile }.forEach { f ->
            val to = File(base, f.name)
            if (to.length() != f.length()) put(to) { out -> f.inputStream().use { it.copyTo(out) } }
        }
        val packed = packed()?.use { it.readBytes() } ?: return usual
        // the packed bytes' own checksum names the file: another font has another name
        val sum = java.util.zip.CRC32().apply { update(packed) }.value.toString(16)
        val font = File(base, "MaktabaTashkeel-$sum.ttf")
        if (!font.isFile) {
            put(font) { out -> GZIPInputStream(packed.inputStream()).use { it.copyTo(out) } }
            base.listFiles().orEmpty().filter { it.name.startsWith("MaktabaTashkeel-") && it != font }.forEach { it.delete() }
        }
        base
    }.getOrDefault(usual)

    /** Written whole or not at all: another Player may be reading the folder. */
    private fun put(to: File, write: (java.io.OutputStream) -> Unit) {
        val part = File.createTempFile("font", ".part", to.parentFile)
        try {
            part.outputStream().use(write)
            Files.move(part.toPath(), to.toPath(), StandardCopyOption.REPLACE_EXISTING)
        } finally {
            part.delete()
        }
    }

    private fun packed() = MarksFont::class.java.classLoader.getResourceAsStream(RESOURCE)
}
