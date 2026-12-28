package com.hamzalabs.maktaba.player.profile

import com.hamzalabs.maktaba.core.playback.PlaybackSettings
import com.hamzalabs.maktaba.core.playback.SubtitleSize
import android.app.Application
import android.content.Intent
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.LayoutDirection
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.hamzalabs.maktaba.core.MapStore
import com.hamzalabs.maktaba.core.MemoryTokens
import com.hamzalabs.maktaba.core.jwt
import com.hamzalabs.maktaba.core.session.AppSession
import com.hamzalabs.maktaba.core.session.Home
import com.hamzalabs.maktaba.core.ui.InkAndBrass
import com.hamzalabs.maktaba.core.ui.MaktabaApp
import com.hamzalabs.maktaba.core.ui.MaktabaTheme
import com.hamzalabs.maktaba.core.ui.SessionGate
import com.hamzalabs.maktaba.core.ui.ThemeMode
import com.hamzalabs.maktaba.core.ui.ThemeStore
import com.hamzalabs.maktaba.player.harness.FakeHome
import com.hamzalabs.maktaba.player.harness.FakeHome.Companion.json
import com.hamzalabs.maktaba.player.harness.Window
import com.hamzalabs.maktaba.player.harness.info
import com.hamzalabs.maktaba.player.harness.settledUntil
import com.hamzalabs.maktaba.player.shell.AppScreens
import com.hamzalabs.maktaba.player.shell.LocalPlayerHome
import com.hamzalabs.maktaba.player.shell.PlayerHome
import com.hamzalabs.maktaba.player.shell.PlayerSection
import com.hamzalabs.maktaba.player.shell.PlayerShell
import com.hamzalabs.maktaba.player.shell.Route
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * Profile and Settings (48.31, as 48.22) against the fake home: the theme, the language (per-app
 * locales on Android 13+, the in-app fallback before), history, sessions, sign out, playlists,
 * favorites, help, the playback settings, and the first page's touch targets and labels.
 */
@RunWith(AndroidJUnit4::class)
@Config(qualifiers = "w411dp-h891dp")
class ProfileScreenTest {
    @get:Rule(order = 0) val home = FakeHome()
    // v2: a call the fake home answers resumes on the test's main thread, never on OkHttp's.
    // The v1 rule resumed it on the thread that answered, so a list changed there and
    // Compose redrew off the main thread (CalledFromWrongThreadException, now and then).
    @get:Rule(order = 1) val compose = createAndroidComposeRule<ComponentActivity>()

    private val app: Application get() = ApplicationProvider.getApplicationContext()
    private val drawn = Drawn()
    private val playback = PlaybackSettings(MapStore())
    private var perApp = FakeLocales()
    private var languages = AppLanguages(35, perApp, MapStore())

    @Before
    fun routes() = ProfileHome.install(home)

    private fun open(
        languages: AppLanguages = this.languages,
        screens: com.hamzalabs.maktaba.player.shell.PlayerScreens = AppScreens,
        watchBroadcast: (() -> Unit)? = null,
    ) {
        compose.setProfileShell(home, languages, playback, drawn, screens = screens, watchBroadcast = watchBroadcast)
        compose.onNodeWithTag("section-Profile").performClick()
        compose.waitForIdle()
    }

    private fun waitFor(text: String) =
        compose.settledUntil(5_000) { compose.onAllNodes(hasText(text)).fetchSemanticsNodes().isNotEmpty() }

    private fun waitForTag(tag: String) =
        compose.settledUntil(5_000) { compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty() }

    private fun gone(tag: String) =
        compose.settledUntil(5_000) { compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isEmpty() }

    /** The first page's row [tag], scrolled into view. */
    private fun row(tag: String): SemanticsNodeInteraction {
        compose.onNodeWithTag("profile-root").performScrollToNode(hasTestTag(tag))
        return compose.onNodeWithTag(tag)
    }

    // ---------- theme ----------

    @Test
    fun darkIsSelectedOnAFreshInstallAndLightChangesTheAppAtOnce() {
        open()
        row("theme-Dark").assertIsSelected()
        compose.onNodeWithTag("theme-Light").assertIsNotSelected()
        assertEquals(InkAndBrass.Dark.background, drawn.background)

        compose.onNodeWithTag("theme-Light").performClick()
        compose.waitForIdle()
        compose.onNodeWithTag("theme-Light").assertIsSelected()
        assertEquals(ThemeMode.Light, home.home.themes.mode.value)
        assertEquals(InkAndBrass.Light.background, drawn.background)
    }

    // ---------- language ----------

    @Test
    fun onAndroid13ArabicIsSetAsThePerAppLocale() {
        open()
        row("language-System").assertIsSelected()
        compose.onNodeWithTag("language-Arabic").performClick()
        compose.waitForIdle()
        assertEquals("ar", perApp.tags)
        compose.onNodeWithTag("language-Arabic").assertIsSelected()
        // the system applies it (it recreates the activity): the app does not draw it itself
        assertEquals(AppLanguage.System, languages.applied.value)
    }

    @Test
    fun onAndroid13TheSystemsLanguagePageOpens() {
        open()
        row("profile-language-settings").performClick()
        val started = requireNotNull(shadowOf(app).nextStartedActivity)
        assertEquals(Settings.ACTION_APP_LOCALE_SETTINGS, started.action)
        assertEquals("package:${app.packageName}", started.dataString)
    }

    @Test
    fun beforeAndroid13ArabicIsDrawnInTheAppAndMirrors() {
        val store = MapStore()
        val old = AppLanguages(32, null, store)
        open(old)
        assertEquals(LayoutDirection.Ltr, drawn.direction)
        compose.onNodeWithTag("profile-language-settings").assertDoesNotExist()

        row("language-Arabic").performClick()
        compose.waitForIdle()
        assertEquals("ar", store.get(AppLanguages.STORAGE_KEY))
        waitFor("الملف الشخصي")
        assertEquals(LayoutDirection.Rtl, drawn.direction)
        row("profile-history").assertExists()
        compose.onNodeWithText("سجل المشاهدة").assertExists()

        row("language-English").performClick()
        waitFor("Watch history")
        assertEquals(LayoutDirection.Ltr, drawn.direction)
    }

    // ---------- history, sessions, sign out ----------

    @Test
    fun historyRemovesOneItem() {
        open()
        row("profile-history").performClick()
        waitForTag("history-v2")
        compose.onNodeWithText("Omar, Episode 1").assertExists()
        compose.onNodeWithText("Watched 3 times").assertDoesNotExist() // completed: "Watched"
        compose.onNodeWithTag("history-remove-v2").performClick()
        gone("history-v2")
        compose.onNodeWithTag("history-v1").assertExists()
        compose.onNodeWithTag("history-v4").assertExists()
        compose.settledUntil(5_000) { home.requests.any { it.method == "DELETE" && it.url.encodedPath == "/api/me/history/v2" } }
    }

    @Test
    fun aRefusedRemovalPutsTheRowBack() {
        home.answer("/api/me/history/v2") { json("""{"title":"boom","status":500}""", 500) }
        open()
        row("profile-history").performClick()
        waitForTag("history-v2")
        compose.onNodeWithTag("history-remove-v2").performClick()
        compose.settledUntil(5_000) { home.requests.any { it.method == "DELETE" } }
        waitForTag("history-v2")
    }

    @Test
    fun aHistoryRowOpensItsVideo() {
        open(screens = { route, nav -> if (route is Route.Video) Text("video ${route.id}") else AppScreens(route, nav) })
        row("profile-history").performClick()
        waitForTag("history-v4")
        compose.onNodeWithTag("history-v4").performClick()
        waitFor("video v4")
    }

    @Test
    fun sessionsSignsOutOne() {
        open()
        row("profile-sessions").performClick()
        waitForTag("session-s1")
        compose.onNodeWithText("Safari · Mac").assertExists()
        compose.onNodeWithText("Chrome · Windows").assertExists()
        compose.onNodeWithTag("session-sign-out-s1").performClick()
        gone("session-s1")
        compose.onNodeWithTag("session-s2").assertExists()
        assertTrue(home.requests.any { it.method == "DELETE" && it.url.encodedPath == "/api/me/sessions/s1" })
    }

    @Test
    fun signOutReturnsToTheStartScreen() {
        // a session that is signed in to the fake home, as the app's is
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        try {
            home.answer("/api/auth/me") { json("""{"id":"u1","username":"yusuf","home_name":"Family home"}""") }
            val tokens = MemoryTokens(jwt(System.currentTimeMillis() / 1000 + 86_400), "refresh")
            val session = AppSession(MapStore(), scope, { tokens })
            session.use(Home(home.home.client.home.toString().trimEnd('/'), "Family home"))
            val themes = ThemeStore(MapStore())
            compose.setContent {
                MaktabaTheme(ThemeMode.Dark) {
                    CompositionLocalProvider(LocalAppLanguages provides languages, LocalPlaybackSettings provides playback) {
                        Surface {
                            SessionGate(session, MaktabaApp.Player) { user, client ->
                                val signedIn = remember(user, client) { PlayerHome(session, user, client, themes) }
                                CompositionLocalProvider(LocalPlayerHome provides signedIn) {
                                    PlayerShell(sections = PlayerSection.enabled, adaptiveInfo = Window.Phone.info())
                                }
                            }
                        }
                    }
                }
            }
            waitForTag("section-Profile")
            compose.onNodeWithTag("section-Profile").performClick()
            waitForTag("profile-header")
            compose.onNodeWithText("Family home").assertExists()
            row("profile-sign-out").performClick()
            compose.onNodeWithTag("sign-out-confirm").performClick()
            waitForTag("signin-password-tab")
            assertTrue(session.phase.value is AppSession.Phase.SigningIn)
            assertEquals(null, tokens.access)
        } finally {
            scope.cancel()
        }
    }

    // ---------- playlists, favorites ----------

    @Test
    fun aPlaylistListsItsVideosAndPlaysFromTheFirst() {
        open(screens = { route, nav -> if (route is Route.Watch) Text("watch ${route.videoId} at ${route.startSec}") else AppScreens(route, nav) })
        row("profile-playlists").performClick()
        waitForTag("playlist-p1")
        compose.onNodeWithText("2 videos · 1:30:00").assertExists()
        compose.onNodeWithTag("playlist-p1").performClick()
        waitForTag("playlist-item-v3")
        compose.onNodeWithTag("playlist-item-v5").assertExists()
        compose.onNodeWithTag("playlist-play").performClick()
        waitFor("watch v3 at 0")
    }

    @Test
    fun aPlaylistsPlayButtonPlaysIt() {
        open(screens = { route, nav -> if (route is Route.Watch) Text("watch ${route.videoId}") else AppScreens(route, nav) })
        row("profile-playlists").performClick()
        waitForTag("playlist-play-p1")
        compose.onNodeWithTag("playlist-play-p1").performClick()
        waitFor("watch v3")
    }

    @Test
    fun favoritesAreThePersonsOwn() {
        open()
        row("profile-favorites").performClick()
        waitForTag("favorite-v1")
        compose.onNodeWithTag("favorite-v3").assertExists()
        val asked = home.requests.last { it.url.encodedPath == "/api/me/videos" }
        assertEquals("true", asked.url.queryParameter("favorite"))
    }

    @Test
    fun backAndReselectReturnToTheFirstPage() {
        open()
        row("profile-sessions").performClick()
        waitForTag("session-s1")
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        waitForTag("profile-root")
        row("profile-history").performClick()
        waitForTag("history-v2")
        compose.onNodeWithTag("section-Profile").performClick()
        waitForTag("profile-root")
    }

    // ---------- help, about, playback ----------

    @Test
    fun helpOpensTheHomesPageForThisApp() {
        open()
        row("profile-help").performClick()
        val started = requireNotNull(shadowOf(app).nextStartedActivity)
        assertEquals(Intent.ACTION_VIEW, started.action)
        assertEquals(home.home.client.home.resolve("/help/android-apps").toString(), started.dataString)
    }

    @Test
    fun aboutShowsTheHomesVersion() {
        open()
        row("profile-about")
        waitFor("The home: 0.3.52")
    }

    @Test
    fun playbackSettingsStartAtTheirDefaultsAndPersist() {
        open()
        row("profile-playback").performClick()
        compose.onNodeWithTag("playback-autoplay").assertIsOn()
        compose.onNodeWithTag("playback-resume").assertIsOn()
        compose.onNodeWithTag("playback-subtitles").assertIsOff()
        compose.onNodeWithTag("subtitle-size-Medium").assertIsSelected()
        compose.onNodeWithTag("playback-autoplay").performClick()
        compose.onNodeWithTag("subtitle-size-Large").performClick()
        compose.onNodeWithTag("subtitle-font-Standard").assertIsSelected()
        compose.onNodeWithTag("playback-settings").performScrollToNode(hasTestTag("subtitle-font-Marks"))
        compose.onNodeWithTag("subtitle-font-Marks").performClick()
        compose.onNodeWithTag("playback-settings").performScrollToNode(hasTestTag("quality-mobile-P480"))
        compose.onNodeWithTag("quality-mobile-P480").performClick()
        compose.waitForIdle()
        val p = playback.value.value
        assertEquals(false, p.autoplayNext)
        assertEquals(SubtitleSize.Large, p.subtitleSize)
        assertEquals(com.hamzalabs.maktaba.core.playback.SubtitleFont.Marks, p.subtitleFont)
        assertEquals(1_500, p.qualityMobile.maxBitrateKbps)
    }

    // ---------- approving a TV (it was hard to find under Account) ----------

    @Test
    fun approveATvIsTheFirstRowUnderTheHeaderAndOpensApprove() {
        open()
        waitForTag("profile-root")
        val label = app.getString(com.hamzalabs.maktaba.core.R.string.approve_tv)
        assertEquals("Approve a TV or device", label)
        val header = compose.onNodeWithTag("profile-header").fetchSemanticsNode().boundsInRoot
        val approve = compose.onNodeWithTag("profile-approve").fetchSemanticsNode()
        val history = compose.onNodeWithTag("profile-history").fetchSemanticsNode().boundsInRoot
        assertTrue("right under the header: $header, ${approve.boundsInRoot}", approve.boundsInRoot.top >= header.bottom - 1f && approve.boundsInRoot.bottom <= history.top + 1f)
        compose.onNode(hasText(label) and hasAnyAncestor(hasTestTag("profile-approve")), useUnmergedTree = true).assertExists()
        compose.onNodeWithTag("profile-approve").performClick()
        waitForTag("approve-code")
    }

    // ---------- Watch a broadcast (story 50.27) ----------

    @Test
    fun watchABroadcastOpensFromSettingsAndHidesUnderAParentalLimit() {
        var opened = 0
        open(watchBroadcast = { opened++ })
        waitForTag("profile-root")
        // fails closed: nothing until the home has said this sign-in's limit
        row("theme-Dark")
        gone("profile-watch-broadcast")
        home.answer("/api/me/parental") { json("""{"restricted":false,"allow_only":false,"version":1}""") }
        runBlocking { home.home.parental.refresh() }
        compose.settledUntil(5_000) { home.home.parental.known }
        val label = app.getString(com.hamzalabs.maktaba.core.R.string.guest_watch_broadcast)
        row("profile-watch-broadcast")
        compose.onNode(hasText(label) and hasAnyAncestor(hasTestTag("profile-watch-broadcast")), useUnmergedTree = true).assertExists()
        compose.onNodeWithTag("profile-watch-broadcast").performClick()
        compose.waitForIdle()
        assertEquals(1, opened)

        // a guardian puts the sign-in under a limit: a broadcast is outside the home's ratings
        home.answer("/api/me/parental") { json("""{"restricted":true,"max_tier":9,"allow_only":false,"version":2}""") }
        runBlocking { home.home.parental.refresh() }
        compose.settledUntil(5_000) { home.home.parental.mine.value.limited }
        // the row sat just above the theme's choices: with them in view it would be drawn
        row("theme-Dark")
        gone("profile-watch-broadcast")
        assertEquals(1, opened)
    }

    @Test
    fun watchABroadcastIsNotInSettingsWhereTheAppHidesIt() {
        open(watchBroadcast = null)
        waitForTag("profile-root")
        row("theme-Dark")
        gone("profile-watch-broadcast")
    }

    // ---------- accessibility ----------

    @Test
    fun everyControlOnTheFirstPageIsLabelledAnd48dpTall() {
        open()
        waitForTag("profile-root")
        val minPx = 48 * app.resources.displayMetrics.density - 0.5f
        val problems = mutableListOf<String>()
        // scroll through the page, checking each control as it is laid out
        val tags = listOf("profile-history", "profile-sessions", "theme-Dark", "language-Arabic", "profile-playback", "profile-diagnostics")
        for (tag in tags) {
            row(tag)
            compose.onAllNodes(hasClickAction()).fetchSemanticsNodes().forEach { node ->
                val c = node.config
                val label = c.getOrNull(SemanticsProperties.Text)?.joinToString { it.text }
                    ?: c.getOrNull(SemanticsProperties.ContentDescription)?.joinToString()
                if (label.isNullOrBlank()) problems += "unlabelled control ${c.getOrNull(SemanticsProperties.TestTag)}"
                if (node.size.height < minPx && node.boundsInRoot.height > 0) problems += "${label ?: "?"} is ${node.size.height}px tall"
            }
        }
        assertTrue(problems.distinct().joinToString("\n"), problems.isEmpty())
    }

    // ---------- shown again (a page read last shows at once while it is read again) ----------

    private val release = java.util.concurrent.CountDownLatch(1)

    @After
    fun letGo() = release.countDown()

    @Test
    fun historyShownAgainIsTheLastOneAtOnceThenItsUpdateInPlace() {
        var reads = 0
        home.answer("/api/me/history") {
            reads++
            if (reads == 1) return@answer json(ProfileHome.HISTORY)
            release.await(20, java.util.concurrent.TimeUnit.SECONDS)
            json(ProfileHome.HISTORY.replace("Omar, Episode 1", "Omar, Episode 1 (new cut)"))
        }
        open()
        row("profile-history").performClick()
        waitForTag("history-v2")

        compose.onNodeWithTag("section-Home").performClick()
        compose.waitForIdle()
        compose.onNodeWithTag("section-Profile").performClick()
        compose.waitForIdle()

        // at once: the rows read last, a thin bar while they are read again; never the spinner
        compose.onNodeWithTag("history-v2").assertExists()
        assertTrue(compose.onAllNodes(hasTestTag("profile-loading")).fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodes(hasTestTag("revalidating"), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty())

        release.countDown()
        waitFor("Omar, Episode 1 (new cut)")
        compose.onNodeWithTag("history-v2").assertExists()
        gone("revalidating")
    }

    @Test
    fun aReadAgainThatFailsKeepsTheRows() {
        var reads = 0
        home.answer("/api/me/history") {
            reads++
            if (reads == 1) json(ProfileHome.HISTORY) else json("""{"title":"boom","status":500}""", 500)
        }
        open()
        row("profile-history").performClick()
        waitForTag("history-v2")
        compose.onNodeWithTag("section-Home").performClick()
        compose.waitForIdle()
        compose.onNodeWithTag("section-Profile").performClick()
        compose.settledUntil(5_000) { reads >= 2 }
        compose.waitForIdle()
        // the rows stay; the failure is a snackbar, not the page's error
        compose.onNodeWithTag("history-v2").assertExists()
        compose.onNodeWithTag("history-v4").assertExists()
    }

    // ---------- a change while the list is read again (the read's older answer must not undo it) ----------

    /** Shows [page] ([tag] on it), then shows it again with its read of [path] held. */
    private fun shownAgainHeld(page: String, tag: String, path: String, body: String): FakeHome.Held {
        open()
        row(page).performClick()
        waitForTag(tag)
        // answered as the home has it when asked, held
        val held = home.hold(path) { json(body) }
        compose.onNodeWithTag("section-Home").performClick()
        compose.waitForIdle()
        compose.onNodeWithTag("section-Profile").performClick()
        compose.settledUntil(5_000) { held.wasAsked }
        return held
    }

    /** The held read is let go and answered: the home has nothing more under way. */
    private fun answered(held: FakeHome.Held) {
        held.release()
        compose.registerIdlingResource(home.idling)
        compose.waitForIdle()
        gone("revalidating")
    }

    @Test
    fun aHistoryRowForgottenWhileTheHistoryIsReadAgainStaysGone() {
        val held = shownAgainHeld("profile-history", "history-v2", "/api/me/history", ProfileHome.HISTORY)
        compose.onNodeWithTag("history-remove-v2").performClick()
        compose.settledUntil(5_000) { home.requests.any { it.method == "DELETE" && it.url.encodedPath == "/api/me/history/v2" } }
        gone("history-v2")

        answered(held)
        assertTrue("the forgotten row stays gone", compose.onAllNodes(hasTestTag("history-v2")).fetchSemanticsNodes().isEmpty())
        compose.onNodeWithTag("history-v1").assertExists()
    }

    @Test
    fun aSessionSignedOutWhileTheSessionsAreReadAgainStaysGone() {
        val held = shownAgainHeld("profile-sessions", "session-s1", "/api/me/sessions", ProfileHome.SESSIONS)
        compose.onNodeWithTag("session-sign-out-s1").performClick()
        compose.settledUntil(5_000) { home.requests.any { it.method == "DELETE" && it.url.encodedPath == "/api/me/sessions/s1" } }
        gone("session-s1")

        answered(held)
        assertTrue("the signed-out session stays gone", compose.onAllNodes(hasTestTag("session-s1")).fetchSemanticsNodes().isEmpty())
        compose.onNodeWithTag("session-s2").assertExists()
    }

    @Test
    fun loadMoreAnsweredAfterARowIsForgottenDoesNotPutItBack() = runBlocking {
        val more = """{"items":[{"video_id":"v5","title":"Andalusia, a History","duration_sec":2700,"times_watched":1,"total_watch_sec":300,"best_percent":10,"last_watched_at":"2026-10-10T09:00:00Z","position_sec":300,"completed":false}],"limit":50,"offset":3}"""
        val state = ProfileState(home.home.client) {}
        state.loadHistory()
        // Load more: answered as the home has it when asked, held
        val held = home.hold("/api/me/history") { r -> json(if (r.url.queryParameter("offset") != null) more else ProfileHome.HISTORY) }
        val page = launch { state.moreHistory() }
        withContext(Dispatchers.IO) { held.awaitAsked() }
        state.forget((state.history as Load.Ready).value.first { it.videoId == "v2" })

        held.release()
        page.join()
        val shown = (state.history as Load.Ready).value.map { it.videoId }
        assertTrue("the forgotten row stays gone: $shown", "v2" !in shown)
        assertEquals(null, state.problem)
    }
}

/** Android 13's per-app locales, in memory. */
class FakeLocales(var tags: String = "") : PerAppLocales {
    override fun get(): String = tags
    override fun set(tags: String) {
        this.tags = tags
    }
}
