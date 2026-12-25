package com.hamzalabs.maktaba.desktop.shell

import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.v2.runComposeUiTest
import com.hamzalabs.maktaba.desktop.Lang
import com.hamzalabs.maktaba.desktop.PlayerTheme
import com.hamzalabs.maktaba.desktop.Texts
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeFalse
import org.junit.Test

/** Story 13.15: the Player's own title bar and its menu (shell/PlayerFrame.kt). */
@OptIn(ExperimentalTestApi::class)
class PlayerFrameTest {
    @Test
    fun theBarsIconIsTheFlatMarkNotTheAppIconsArt() {
        val url = checkNotNull(javaClass.classLoader.getResource(FRAME_ICON)) { FRAME_ICON }
        val image = javax.imageio.ImageIO.read(url)
        assertEquals(256, image.width)
        assertEquals(256, image.height)
        // the flat mark's solid gold, which the art (thin lines, soft light) has little of
        var gold = 0
        for (y in 0 until 256) for (x in 0 until 256) {
            val p = image.getRGB(x, y)
            val (a, r, g, b) = listOf(p ushr 24, (p shr 16) and 0xff, (p shr 8) and 0xff, p and 0xff)
            if (a == 255 && r > 0xd0 && g > 0x98 && b < 0x70) gold++
        }
        assertTrue("$gold gold pixels", gold > 256 * 256 / 20)
    }

    @Test
    fun theDecoratedFrameNeedsTheJetBrainsRuntimeAndCanBeTurnedOff() {
        assertFalse(decoratedFrameAvailable(mapOf("MAKTABA_PLAIN_FRAME" to "1")))
        // on the build's JDK (Temurin in CI) the system's frame, with the bar as the page's
        // first row; a developer whose Gradle runs on a JetBrains Runtime skips this half
        val onJbr = System.getProperty("java.vendor").orEmpty().contains("JetBrains")
        assumeFalse(onJbr)
        assertFalse(decoratedFrameAvailable(emptyMap()))
    }

    @Test
    fun aRuntimeTooOldForJewelGetsTheSystemsFrameInsteadOfACrash() {
        // Jewel 0.42 is Java 25 bytecode: on the tests' Java 17 its classes cannot load, and
        // the check must say so rather than let the window's first composition throw
        assumeFalse(Runtime.version().feature() >= 25)
        assertFalse(decoratedFrameAvailable(emptyMap()))
    }

    @Test
    fun f10OpensTheMenu() = runComposeUiTest {
        // PlayerWindow sets this state on F10, as F10 opened the menu bar
        val open = mutableStateOf(false)
        setContent {
            val texts = Texts(Lang.En)
            PlayerTheme(texts, big = false) { FrameBar(texts, FrameMenu(), drawBackground = true, menuOpen = open) }
        }
        onNodeWithText("Check for updates").assertDoesNotExist()
        open.value = true
        waitForIdle()
        onNodeWithText("Check for updates").assertExists()
    }

    @Test
    fun theMenuHoldsWhatTheMenuBarHeldAndActs() = runComposeUiTest {
        val done = mutableListOf<String>()
        var big by mutableStateOf(false)
        var lang by mutableStateOf(Lang.En)
        setContent {
            val texts = Texts(lang)
            PlayerTheme(texts, big = false) {
                FrameBar(
                    texts,
                    FrameMenu(
                        signedInLine = "Signed in as haddad on Living room",
                        approve = { done += "approve" },
                        crashReports = "Send crash reports to Living room" to false,
                        onCrashReports = { done += "crash:$it" },
                        signOut = { done += "signOut" },
                        switchHome = { done += "switchHome" },
                        big = big,
                        onBig = { big = it; done += "big:$it" },
                        lang = lang,
                        onLang = { lang = it },
                        help = { done += "help" },
                        updates = { done += "updates" },
                        reportProblem = { done += "report" },
                    ),
                    drawBackground = true,
                )
            }
        }
        onNodeWithText("Maktaba Player").assertExists()
        onNodeWithContentDescription("Menu").performClick()
        onNodeWithText("Signed in as haddad on Living room").assertIsNotEnabled()
        onNodeWithText("Approve a sign-in").performClick()
        onNodeWithContentDescription("Menu").performClick()
        onNodeWithText("Send crash reports to Living room").performClick()
        onNodeWithContentDescription("Menu").performClick()
        onNodeWithText("Check for updates").performClick()
        onNodeWithTag("frame-big-screen").performClick()
        onNodeWithTag("frame-help").performClick()
        assertEquals(listOf("approve", "crash:true", "updates", "big:true", "help"), done)
        // the language: the menu speaks it at once
        onNodeWithContentDescription("Menu").performClick()
        onNodeWithText("العربية").performClick()
        waitForIdle()
        onNodeWithContentDescription("القائمة").assertExists()
    }

    @Test
    fun aSignedOutPlayerOffersNoAccountActions() = runComposeUiTest {
        setContent {
            val texts = Texts(Lang.En)
            PlayerTheme(texts, big = false) { FrameBar(texts, FrameMenu(), drawBackground = true) }
        }
        onNodeWithContentDescription("Menu").performClick()
        onNodeWithText("Sign out").assertDoesNotExist()
        onNodeWithText("Report a problem…").assertDoesNotExist()
        onNodeWithText("Check for updates").assertExists()
    }

    @Test
    fun theDialogShowsItsTitleWordsAndButtonsInItsOwnStyle() = runComposeUiTest {
        var closed = false
        setContent {
            PlayerTheme(Texts(Lang.En), big = false) {
                MaktabaAlertDialog(
                    onDismissRequest = {},
                    title = { Text("Sign out of Living room?") },
                    text = { Text("You can sign in again with your password or a code.") },
                    dismissButton = { TextButton(onClick = {}) { Text("Cancel") } },
                    confirmButton = { Button(onClick = { closed = true }) { Text("Sign out") } },
                )
            }
        }
        onNodeWithTag("maktaba-dialog").assertExists()
        onNodeWithText("Sign out of Living room?").assertExists()
        onNodeWithText("Sign out").performClick()
        assertTrue(closed)
    }
}
