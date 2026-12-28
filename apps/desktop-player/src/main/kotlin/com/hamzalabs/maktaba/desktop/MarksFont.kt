package com.hamzalabs.maktaba.desktop

import com.hamzalabs.maktaba.desktop.mpv.cacheBase
import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.util.zip.CRC32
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
     * (the captions then keep the usual font). Its name has the font's checksum: another version
     * has another folder, and libass never finds two of one family. What is in it is checked each
     * time, and unpacked again when it is not whole.
     */
    @Synchronized
    fun beside(usual: File?, base: File = File(cacheBase(), "maktaba-player")): File? = runCatching {
        val packed = packed()?.use { it.readBytes() } ?: return usual
        // gzip ends with the checksum and the length of what it holds
        val end = ByteBuffer.wrap(packed, packed.size - 8, 8).order(ByteOrder.LITTLE_ENDIAN)
        val sum = end.int.toLong() and 0xffffffffL
        val size = end.int.toLong() and 0xffffffffL
        val dir = File(base, "$DIR${sum.toString(16)}").apply { mkdirs() }
        usual?.listFiles().orEmpty().filter { it.isFile }.forEach { f ->
            put(File(dir, f.name), f.length(), sum(f)) { out -> f.inputStream().use { it.copyTo(out) } }
        }
        put(File(dir, "MaktabaTashkeel.ttf"), size, sum) { out -> GZIPInputStream(packed.inputStream()).use { it.copyTo(out) } }
        base.listFiles().orEmpty().filter { it.name.startsWith(DIR) && it != dir }.forEach { it.deleteRecursively() }
        dir
    }.getOrDefault(usual)

    /** [to] as [write] makes it, unless it is there and whole. Moved into place whole: another Player may be reading the folder. */
    private fun put(to: File, size: Long, sum: Long, write: (java.io.OutputStream) -> Unit) {
        fun whole() = to.length() == size && sum(to) == sum
        if (whole()) return
        // not in the folder itself, where libass reads every file
        val part = File.createTempFile("font", ".part", to.parentFile.parentFile)
        try {
            part.outputStream().use(write)
            Files.move(part.toPath(), to.toPath(), StandardCopyOption.REPLACE_EXISTING)
        } catch (e: java.io.IOException) {
            // another Player put it there first, and has it open (Windows)
            if (!whole()) throw e
        } finally {
            part.delete()
        }
    }

    private fun sum(f: File): Long = CRC32().also { crc ->
        f.inputStream().use { from ->
            val buffer = ByteArray(1 shl 16)
            while (true) crc.update(buffer, 0, from.read(buffer).takeIf { it > 0 } ?: break)
        }
    }.value

    private const val DIR = "fonts-marks-"

    private fun packed() = MarksFont::class.java.classLoader.getResourceAsStream(RESOURCE)
}
