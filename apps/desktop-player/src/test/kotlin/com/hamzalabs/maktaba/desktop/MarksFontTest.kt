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
        val base = File(tmp.root, "marks").apply { mkdirs() }
        File(base, "MaktabaTashkeel-0.ttf").writeText("an older app's")
        val dir = MarksFont.beside(usual, base)
        assertEquals(base, dir)
        assertEquals("the usual face", File(base, "plex.ttf").readText())
        val font = base.listFiles()!!.single { it.name.startsWith("MaktabaTashkeel") }
        assertEquals(MarksFont.FAMILY, Font.createFont(Font.TRUETYPE_FONT, font).family)
        assertEquals("nothing half written is left", 2, base.listFiles()!!.size)
        // the licence comes with it
        assertTrue(MarksFont::class.java.classLoader.getResource("OFL-MaktabaTashkeel.txt") != null)
        font.setLastModified(1_000)
        MarksFont.beside(usual, base)
        assertEquals("not unpacked again", 1_000, font.lastModified())
    }

    @Test
    fun aFolderThatCannotBeMadeLeavesTheUsualFonts() {
        val usual = tmp.newFolder("fonts")
        assertEquals(usual, MarksFont.beside(usual, File(tmp.newFile("a-file"), "marks")))
    }

    @Test
    fun javaFxReadsItToo() {
        assertEquals(MarksFont.FAMILY, MarksFont.fx(24.0)?.family)
        assertEquals(30.0, MarksFont.fx(30.0)!!.size, 0.0)
    }
}
