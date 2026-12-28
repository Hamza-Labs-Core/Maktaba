package com.hamzalabs.maktaba.desktop

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.awt.Font
import java.io.File

/** The subtitle font that adds vowel marks, unpacked beside the captions' usual one for libass. */
class MarksFontTest {
    @get:Rule val tmp = TemporaryFolder()

    @Test
    fun theFontIsUnpackedOnceBesideTheUsualOnes() {
        val usual = tmp.newFolder("fonts").also { File(it, "plex.ttf").writeText("the usual face") }
        val base = tmp.newFolder("cache")
        val older = File(base, "fonts-marks-0").apply { mkdirs() }.also { File(it, "MaktabaTashkeel.ttf").writeText("an older app's") }
        val dir = MarksFont.beside(usual, base)!!
        assertEquals("the usual face", File(dir, "plex.ttf").readText())
        val font = File(dir, "MaktabaTashkeel.ttf")
        assertEquals(MarksFont.FAMILY, Font.createFont(Font.TRUETYPE_FONT, font).family)
        assertEquals("only the fonts", setOf("plex.ttf", "MaktabaTashkeel.ttf"), dir.list()!!.toSet())
        assertEquals("nothing half written, nothing older", listOf(dir.name), base.list()!!.toList())
        assertTrue(!older.exists())
        // the licence comes with it
        assertTrue(MarksFont::class.java.classLoader.getResource("OFL-MaktabaTashkeel.txt") != null)
        font.setLastModified(1_000)
        assertEquals(dir, MarksFont.beside(usual, base))
        assertEquals("not unpacked again", 1_000, font.lastModified())
    }

    @Test
    fun aFontThatIsNotWholeIsUnpackedAgain() {
        val base = tmp.newFolder("cache")
        val font = File(MarksFont.beside(null, base)!!, "MaktabaTashkeel.ttf")
        val whole = font.readBytes()
        // cut short, and the right length with other bytes
        for (broken in listOf(whole.copyOf(1000), whole.copyOf().also { it[whole.size / 2] = (it[whole.size / 2] + 1).toByte() })) {
            font.writeBytes(broken)
            MarksFont.beside(null, base)
            assertTrue(font.readBytes().contentEquals(whole))
        }
    }

    @Test
    fun aFolderThatCannotBeMadeLeavesTheUsualFonts() {
        val usual = tmp.newFolder("fonts")
        assertEquals(usual, MarksFont.beside(usual, tmp.newFile("a-file")))
    }

    @Test
    fun javaFxReadsItToo() {
        assertEquals(MarksFont.FAMILY, MarksFont.fx(24.0)?.family)
        assertEquals(30.0, MarksFont.fx(30.0)!!.size, 0.0)
    }
}
