package com.hamzalabs.maktaba.core.session

import com.hamzalabs.maktaba.core.api.ApiClient
import com.hamzalabs.maktaba.core.api.ApiException
import com.hamzalabs.maktaba.core.api.AuthTokens
import com.hamzalabs.maktaba.core.api.HomeTrust
import com.hamzalabs.maktaba.core.api.PinnedNames
import com.hamzalabs.maktaba.core.api.Capabilities
import com.hamzalabs.maktaba.core.api.CapabilitiesAnswer
import com.hamzalabs.maktaba.core.api.capabilities
import com.hamzalabs.maktaba.core.api.DeviceCode
import com.hamzalabs.maktaba.core.api.DeviceSignIn
import com.hamzalabs.maktaba.core.api.ErrorKind
import com.hamzalabs.maktaba.core.api.errorKind
import com.hamzalabs.maktaba.core.api.Me
import com.hamzalabs.maktaba.core.api.User
import com.hamzalabs.maktaba.core.compat.Compat
import com.hamzalabs.maktaba.core.compat.CompatApp
import com.hamzalabs.maktaba.core.compat.CompatVerdict
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * A home this app knows: its address in use (under the web's base path when it has one), a
 * name to show (its address until it says its name), its instance id when it said it, and the
 * name the person gave it here ([nickname], shown before the home's own).
 *
 * [addresses] are its other addresses (story 42.7: the local one and the relay's through
 * Maktaba Cloud, from `/api/discovery/home`, a link or the cloud), tried when the one in use
 * does not answer. Tokens stay with the address that issued them: another address signs in
 * afresh (through the cloud without a password, when [cloudServer] and a cloud sign-in allow).
 */
@Serializable
data class Home(
    val url: String,
    val name: String,
    val id: String? = null,
    val nickname: String? = null,
    val addresses: List<String> = emptyList(),
    /** The home's id in Maktaba Cloud, when the person chose it there. */
    val cloudServer: String? = null,
    /**
     * The addresses Maktaba Cloud gave for it (its relay, its own): the only ones a cloud
     * sign-in is sent to. An address the home announced about itself may be another machine
     * on another network, and a cloud assertion caught there would work at the real home
     * for its minute.
     */
    val cloudAddresses: List<String> = emptyList(),
    /**
     * Whether the last person signed in here from this app was the home's admin (null: no one
     * yet): Update the home (story 58.01) speaks to an admin or to anyone else before sign-in.
     */
    val admin: Boolean? = null,
) {
    val httpUrl: HttpUrl get() = url.toHttpUrl()

    /** What the app shows: the person's name for it, else the home's. */
    val label: String get() = nickname?.takeIf { it.isNotBlank() } ?: name

    /** The address without its scheme, as a row shows it under the name. */
    val address: String get() = url.substringAfter("://")

    companion object {
        /**
         * The home's address from what a person types: https added when there is no scheme, an
         * `http://` one moved to https ([secure]), no path, no query, no trailing slash.
         */
        fun normalize(text: String): String? {
            var s = text.trim()
            if (s.isEmpty()) return null
            if (!s.contains("://")) s = "https://$s"
            val u = s.toHttpUrlOrNull()?.let(::secure) ?: return null
            if (u.host.isEmpty()) return null
            return u.newBuilder().encodedPath("/").query(null).fragment(null).build().toString().trimEnd('/')
        }

        /**
         * [url] over HTTPS (story 35.17: the apps never speak plain HTTP to a home): an
         * `http://` address moves to `https://` on the same host and port (its default port 80
         * becomes 443, a reverse proxy's). Loopback stays as it is.
         */
        fun secure(url: HttpUrl): HttpUrl =
            if (url.isHttps || loopback(url.host)) url else url.newBuilder().scheme("https").build()

        /** This device itself (its traffic never leaves it): the one place plain HTTP stays. */
        fun loopback(host: String): Boolean {
            val h = host.removeSurrounding("[", "]").lowercase()
            return h == "localhost" || h.startsWith("127.") || h == "::1" || h == "0:0:0:0:0:0:0:1"
        }

        /** [secure] of an address as text (unchanged when it is not one). */
        fun secure(url: String): String {
            val u = url.toHttpUrlOrNull()?.takeIf { !it.isHttps } ?: return url
            val s = secure(u).toString()
            return if (!url.endsWith("/") && s.endsWith("/")) s.dropLast(1) else s
        }

        /**
         * As [normalize], keeping the path: a home served under a base path
         * (`https://example.com/maktaba`), as a home's link or `path=` gives it.
         */
        fun normalizeWithPath(text: String): String? {
            val root = normalize(text) ?: return null
            var s = text.trim()
            if (!s.contains("://")) s = root.substringBefore("://") + "://" + s
            val u = s.toHttpUrlOrNull()?.let(::secure) ?: return root
            return u.newBuilder().query(null).fragment(null).build().toString().trimEnd('/')
        }

        fun isLocal(hostPort: String): Boolean {
            val host = hostPort.substringBefore(':')
            return host == "localhost" || host.endsWith(".local") || host.startsWith("192.168.") ||
                host.startsWith("10.") || host.startsWith("127.") ||
                Regex("""^172\.(1[6-9]|2\d|3[01])\.""").containsMatchIn(host)
        }

        private fun String.toHttpUrl(): HttpUrl = toHttpUrlOrNull() ?: error("not a home address: $this")
    }
}

/**
 * The app's state the screens follow: the homes it knows, the one in use, who is signed in
 * there, and what connecting is doing right now ([progress]). One per app ([app] names it: its
 * tokens and homes are its own).
 *
 * [now] and [sleep] are the clock and the wait between tries (a busy home's Retry-After, a
 * code's polling): replaced in tests. [progressState] is where [progress] is kept: a test or a
 * screenshot may hold a step there to show it.
 */
class AppSession(
    private val store: KeyValueStore,
    private val scope: CoroutineScope,
    private val tokensFor: (home: String) -> TokenStore,
    private val clientFor: (HttpUrl, TokenStore) -> ApiClient = { url, t -> ApiClient(url, t) },
    val now: () -> Long = System::currentTimeMillis,
    private val sleep: suspend (Long) -> Unit = { delay(it) },
    progressState: MutableStateFlow<ConnectProgress?> = MutableStateFlow(null),
    /**
     * Story 51.11's build switch ([com.hamzalabs.maktaba.core.api.capabilitiesGate] of the app's
     * build; on when the app does not say): off, [capabilities] stays every feature on.
     */
    val capabilitiesGate: Boolean = true,
    /**
     * This app's build for the compatibility contract (Epic 58 story 58.01): each time the app
     * reaches a home it decides, from the home's API level and client floor, whether to carry on
     * or show Update the home or Update this app ([compatBlock]). null: no check.
     */
    val compatApp: CompatApp? = null,
) {
    sealed interface Phase {
        data object ChoosingHome : Phase
        data object SigningIn : Phase
        data class SignedIn(val user: User, val client: ApiClient) : Phase
    }

    init {
        SavedCloudHomes.pinAll(store) // the homes reached by LAN address (story 50.15 §3)
        HomeTrust.load(store) // each home's own CA, pinned when the person confirmed its code (story 35.17)
        HomeTrust.ask = ::askTrust
    }

    /**
     * A home's certificate the person is asked about (story 35.17): its [code] (compared with the
     * home's Settings → This home), at [address]; [changed]: another CA was trusted there before.
     */
    data class TrustQuestion(val address: String, val code: String, val changed: Boolean)

    private val trustLock = Mutex()
    private val _trust = MutableStateFlow<Pair<TrustQuestion, CompletableDeferred<Boolean>>?>(null)

    /** The question the screens show while a home waits for the person to confirm its code. */
    val trustQuestion: StateFlow<TrustQuestion?> = _trust.map { it?.first }.stateIn(scope, SharingStarted.Eagerly, null)

    /** The person's answer to [trustQuestion]: it matches ([matches]), or Cancel. */
    fun answerTrust(matches: Boolean) {
        _trust.value?.second?.complete(matches)
    }

    /** Asks the person ([trustQuestion]), one question at a time, and waits for the answer. */
    private suspend fun askTrust(contact: HomeTrust.FirstContact, changed: Boolean): Boolean = trustLock.withLock {
        val answer = CompletableDeferred<Boolean>()
        val q = TrustQuestion(shown(contact.url).trimEnd('/'), contact.code, changed)
        _trust.value = q to answer
        try {
            answer.await()
        } finally {
            _trust.value = null
        }
    }

    private val _homes = MutableStateFlow(loadHomes())
    val homes: StateFlow<List<Home>> = _homes.asStateFlow()

    private val _current = MutableStateFlow<Home?>(null)
    val current: StateFlow<Home?> = _current.asStateFlow()

    private val _phase = MutableStateFlow<Phase>(Phase.ChoosingHome)
    val phase: StateFlow<Phase> = _phase.asStateFlow()

    private val _capabilities = MutableStateFlow(Capabilities.AllOn)

    /**
     * What the home in use has on (story 51.11): every feature on until it answers, and the last
     * good answer kept when a refresh fails (an app never hides a feature because the home did
     * not answer). Asked at sign-in, when the app comes to the front and every
     * [CAPABILITIES_EVERY_MS] while it is there ([followCapabilities]); another home, or signing
     * out, starts again from every feature on.
     */
    val capabilities: StateFlow<Capabilities> = _capabilities.asStateFlow()

    /** The client [capabilities] were answered by (null: none yet). */
    private var capabilitiesOf: ApiClient? = null
    private val capabilitiesLock = Mutex()

    /**
     * Asks the signed-in home what it has on, with the answer's ETag (a 304 keeps it). A failure
     * keeps the last good answer; an answer from a client no longer in use is dropped.
     */
    suspend fun refreshCapabilities() {
        if (!capabilitiesGate) return
        val c = (_phase.value as? Phase.SignedIn)?.client ?: return
        capabilitiesLock.withLock {
            if (c !== client) return
            val etag = if (capabilitiesOf === c) _capabilities.value.etag else null
            val answer = try {
                c.capabilities(etag)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                return // the last good answer stays
            }
            if (c !== client) return
            when (answer) {
                is CapabilitiesAnswer.Updated -> {
                    _capabilities.value = answer.capabilities.copy(etag = answer.etag)
                    capabilitiesOf = c
                }
                CapabilitiesAnswer.NotModified -> capabilitiesOf = c
            }
        }
    }

    /**
     * Keeps [capabilities] fresh while the app is in front: asks now, then every
     * [CAPABILITIES_EVERY_MS]. The apps run it while they are started (`ON_START` to `ON_STOP`),
     * so coming to the front asks again and nothing is asked in the background.
     */
    suspend fun followCapabilities(everyMs: Long = CAPABILITIES_EVERY_MS) {
        while (true) {
            refreshCapabilities()
            delay(everyMs)
        }
    }

    /** Another home or signed out: every feature on again until that home answers. */
    private fun forgetCapabilities() {
        capabilitiesOf = null
        _capabilities.value = Capabilities.AllOn
    }

    /** Why this app and the home in use cannot work together (story 58.01), the page shown instead of signing in. */
    data class CompatBlock(
        val verdict: CompatVerdict,
        val homeUrl: String,
        val homeName: String,
        val homeVersion: String?,
        /** Whether the person is known to run the home (null: not known). */
        val admin: Boolean?,
        /** This app's platform, as `X-Maktaba-Client` names it: which store's words to use. */
        val platform: String,
    )

    private val _compatBlock = MutableStateFlow<CompatBlock?>(null)
    /** Update the home or Update this app, when the app and the home in use are too far apart; null: carry on. */
    val compatBlock: StateFlow<CompatBlock?> = _compatBlock.asStateFlow()

    /**
     * Whether this app can carry on at [home], from what it [said] of itself; else [compatBlock]
     * says why. Always true without [compatApp].
     */
    private fun admit(home: Home, said: HomeInfo): Boolean {
        val app = compatApp ?: return true
        val verdict = Compat.decide(said.compat, app)
        if (verdict == CompatVerdict.Ok) return true
        block(verdict, home, said.version)
        return false
    }

    private fun block(verdict: CompatVerdict, home: Home, version: String?) {
        _compatBlock.value = CompatBlock(verdict, home.url, home.label, version, home.admin, compatApp?.platform ?: "")
        _progress.value = null
    }

    /**
     * Whether [e] is the home refusing this build (426 `client_too_old`, below its client floor):
     * then Update this app shows.
     */
    private fun refusedAsTooOld(e: Exception, home: Home): Boolean {
        if (e !is ApiException.Status || e.code != 426) return false
        block(CompatVerdict.UpdateApp, home, null)
        return true
    }

    /**
     * Whether [home]'s address is not trusted yet (story 35.17): a home of its own (not one of
     * Maktaba Cloud's addresses, which carry public certificates) whose CA is not pinned.
     */
    /** Asks the home in use again, after it or the app was updated (the pages' Try again). */
    fun recheckCompat() {
        val home = _current.value ?: return
        _compatBlock.value = null
        use(home)
    }

    /**
     * Asks the home whether this app can carry on there before its kept sign-in is used. A home
     * that does not answer is not decided here: the restore says why it failed.
     */
    private suspend fun compatAllows(home: Home, c: ApiClient): Boolean {
        val said = try {
            probe.probe(home.url)
        } catch (e: CancellationException) {
            throw e
        } catch (e: NotAHome) {
            // story 35.17: not confirmed, or a home without HTTPS: said, and its sign-in waits
            if (e.reason == FailReason.Untrusted || e.reason == FailReason.NeedsHttps) {
                if (c === client) _progress.value = ConnectProgress.Failed(e.reason, listOf(shown(home.url)), ConnectStage.Connect, 1)
                again = { use(home) }
                return false
            }
            return c === client
        } catch (e: Exception) {
            return c === client
        }
        if (c !== client) return false
        return admit(home, said)
    }

    private val _restoreProblem = MutableStateFlow<ErrorKind?>(null)
    /** Why the kept sign-in could not be checked (the home did not answer): try again, or sign in. */
    val restoreProblem: StateFlow<ErrorKind?> = _restoreProblem.asStateFlow()

    /** Guards [looking] and a failed restore's [progress] and [restoreProblem] against [heard]. */
    private val restoreLock = Any()

    private val _progress = progressState

    /**
     * What connecting is doing now (story 48.37): finding the home, each address tried, found,
     * signing in, waiting for a code's approval, reconnecting on launch, the home busy, or why
     * it failed. Null when nothing is under way. Every connect, sign-in and restore screen
     * shows it.
     */
    val progress: StateFlow<ConnectProgress?> = _progress.asStateFlow()

    /** What is being tried, and how many times in a row (Retry counts up). */
    private var trying: Any? = null
    private var tries = 0

    /** The attempt number for [what]: one more when it is what was tried last, else 1. */
    private fun attemptFor(what: Any): Int {
        tries = if (what == trying) tries + 1 else 1
        trying = what
        return tries
    }

    /** It worked: the next try of anything starts at attempt 1. */
    private fun succeeded() {
        trying = null
        tries = 0
    }

    /** Clears [progress] when it still shows [mine] (a cancelled step leaves no spinner behind). */
    private fun clearIf(mine: ConnectProgress) {
        _progress.compareAndSet(mine, null)
    }

    /** What Retry does for the last failure of a connect or restore ([retry]). */
    private var again: (suspend () -> Unit)? = null

    /**
     * Tries the last failed connect or restore again (its attempt number one more). Its
     * failure is in [progress].
     */
    fun retry() {
        val a = again ?: return
        scope.launch {
            try {
                a()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // said in progress (Failed)
            }
        }
    }

    /** The client for the current home (null while choosing one). */
    var client: ApiClient? = null
        private set

    private val _link = MutableStateFlow<ConnectLink?>(null)
    /** A home's link the app was opened with (`maktaba://connect`), waiting for the person to confirm. */
    val link: StateFlow<ConnectLink?> = _link.asStateFlow()

    /** Shows [link] for the person to confirm (opening it never switches homes by itself). */
    fun offer(link: ConnectLink) {
        _link.value = link
    }

    /** The link an activity was opened with (`Intent.dataString`), when it is a `maktaba:` home link: offered. */
    fun openLink(data: String?): Boolean {
        if (data == null || !data.trim().startsWith(ConnectLink.SCHEME + ":", ignoreCase = true)) return false
        val link = ConnectLink.parse(data) ?: return false
        offer(link)
        return true
    }

    fun dismissLink() {
        _link.value = null
    }

    /**
     * Connects to the home [link] names (a typed address, a scanned QR, a `maktaba://` link):
     * tries its addresses in order, keeps the first where a Maktaba home answers (the home
     * the link names, when it names one), and uses it. [NotAHome] when none answers.
     */
    suspend fun connect(link: ConnectLink, probe: HomeProbe = HomeProbe()): Home {
        val attempt = attemptFor(Tried(ConnectStage.Connect, link.urls + listOfNotNull(link.id)))
        again = { connect(link, probe) }
        val r = find(link.urls, link.id, probe, ConnectStage.Connect, attempt)
        val name = r.info.name?.trim()?.takeIf { it.isNotEmpty() } ?: link.name ?: r.url.substringAfter("://")
        // its other addresses as the home that answered says them (a link's that did not answer
        // are unchecked: never kept)
        val others = r.info.urls.mapNotNull { Home.normalizeWithPath(it) }
        _progress.value = ConnectProgress.Found(name, attempt)
        succeeded()
        val found = Home(r.url, name, r.info.id ?: link.id, addresses = others)
        // the home just answered: its level decides here, with no second request
        val known = _homes.value.firstOrNull { it.url == found.url }
        val allowed = admit(known?.copy(name = name) ?: found, r.info)
        use(found, checked = true, allowed = allowed)
        if (_link.value == link) _link.value = null
        return _current.value!!
    }

    /**
     * Finds the home at [urls] (the first that answers as it), saying each step in [progress]:
     * finding, each address tried, and why none did ([NotAHome], rethrown).
     */
    private suspend fun find(urls: List<String>, expectId: String?, probe: HomeProbe, stage: ConnectStage, attempt: Int): Reached {
        _progress.value = ConnectProgress.Finding(attempt)
        try {
            return probe.first(urls, expectId) { u, i, n -> _progress.value = ConnectProgress.Trying(shown(u), i, n, attempt) }
        } catch (e: NotAHome) {
            _progress.value = ConnectProgress.Failed(e.reason, urls.map(::shown), stage, attempt)
            throw e
        } catch (e: CancellationException) {
            if (_progress.value.let { it is ConnectProgress.Finding || it is ConnectProgress.Trying }) _progress.value = null
            throw e
        }
    }

    init {
        store.get(KEY_HOME)?.let { last -> _homes.value.firstOrNull { it.url == last }?.let(::use) }
    }

    /**
     * Picks a home: its client, and signed in at once when its tokens are still kept. Homes
     * are known by their exact address: a home's id (mDNS, `/api/discovery/home`, a link) is
     * what it says of itself, unauthenticated, so the same id at another address is another
     * entry and signs in afresh; tokens never move to another address.
     */
    fun use(home: Home) = use(home, checked = false)

    /**
     * [use], [checked]: the home's compatibility was just decided from its answer ([allowed]:
     * carry on), so it is not asked again.
     */
    private fun use(home: Home, checked: Boolean, allowed: Boolean = true) {
        val known = _homes.value
        // the same entry: at this address, or one of its other addresses (then it moves there)
        val previous = known.firstOrNull { it.url == home.url } ?: known.firstOrNull { home.url in it.addresses }
        val chosen = (previous?.let {
            it.copy(
                url = home.url,
                id = it.id ?: home.id,
                addresses = it.addresses + it.url + home.addresses,
                cloudServer = home.cloudServer ?: it.cloudServer,
                cloudAddresses = (it.cloudAddresses + home.cloudAddresses).distinct(),
            )
        } ?: home).let { h -> h.copy(addresses = h.addresses.filter { it != h.url }.distinct()) }
        _homes.value = if (previous == null) known + chosen else known.map { if (it === previous) chosen else it }
        if (previous != chosen) saveHomes()
        _current.value = chosen
        store.put(KEY_HOME, chosen.url)
        val tokens = tokensFor(chosen.url)
        val c = clientFor(chosen.httpUrl, tokens)
        client = c
        forgetCapabilities()
        _phase.value = Phase.SigningIn
        _restoreProblem.value = null
        // the home just found stays said ("Found …") over the sign-in; anything else is over
        _progress.value.let { if (it != null && it !is ConnectProgress.Found) _progress.value = null }
        if (!checked) _compatBlock.value = null
        when {
            !allowed -> {}
            // story 58.01: the home's level decides before its kept sign-in is used
            compatApp != null && !checked -> scope.launch {
                if (compatAllows(chosen, c) && tokens.access != null && c === client) restore(c)
            }
            tokens.access != null -> restore(c)
        }
    }

    /** Signs in again with the kept tokens, if the home answers (its attempt number one more). */
    fun retryRestore() {
        client?.let(::restore)
    }

    private fun restore(c: ApiClient) {
        val home = _current.value ?: return
        val what = Tried(ConnectStage.Restore, listOf(home.url))
        val attempt = attemptFor(what)
        again = { restore(c) }
        _progress.value = ConnectProgress.Reconnecting(home.label, attempt)
        scope.launch { restoring(c, home, what, attempt) }
    }

    /**
     * Checks the kept sign-in at [home]: "Reconnecting to …"; a busy or starting home
     * (429/503) is tried again after its Retry-After, counted down in [progress]; an address
     * that does not answer tries the home's others; else why it failed.
     */
    private suspend fun restoring(c: ApiClient, home: Home, what: Tried, first: Int) {
        var attempt = first
        var waits = 0
        var trustAsked = false
        while (true) {
            if (c !== client) return
            _progress.value = ConnectProgress.Reconnecting(home.label, attempt)
            try {
                signedIn(c, c.whoami())
                _restoreProblem.value = null
                succeeded()
                _progress.value = null
                return
            } catch (e: ApiException.SignedOut) {
                // the kept sign-in ended: the sign-in form, nothing failed
                _restoreProblem.value = null
                succeeded()
                _progress.value = null
                return
            } catch (e: CancellationException) {
                clearIf(ConnectProgress.Reconnecting(home.label, attempt))
                throw e
            } catch (e: ApiException.Status) {
                if (c === client && refusedAsTooOld(e, home)) return
                if ((e.code == 429 || e.code == 503) && waits < BUSY_TRIES && c === client) {
                    waits++
                    val wait = (e.retryAfterSec ?: BUSY_WAIT_SEC).coerceIn(1, MAX_WAIT_SEC) * 1000
                    _progress.value = ConnectProgress.HomeBusy(home.label, now() + wait, attempt)
                    sleep(wait)
                    if (trying != what) return // something else started meanwhile
                    attempt = attemptFor(what)
                    continue
                }
                if (c === client) failRestore(home, e, attempt)
                return
            } catch (e: ApiException.Transport) {
                // story 35.17: a home whose CA is not pinned yet (one added before HTTPS, or
                // whose CA changed) is asked about once, by the probe, then tried again
                if (e.untrusted && !trustAsked && c === client) {
                    trustAsked = true
                    if (compatAllows(home, c) && c === client) continue
                    return
                }
                // this address does not answer (the local one, away from home): another might
                if (c === client && !reachElsewhere(attempt)) {
                    val fail = {
                        failWith(
                            e.errorKind(),
                            ConnectProgress.Failed(
                                FailReason.NoAnswer, (listOf(home.url) + home.addresses).map(::shown), ConnectStage.Restore, attempt,
                            ),
                        )
                    }
                    // or the home announces itself at a new address: looked for on the network
                    if (browsing != null && home.id != null) lookNearby(c, home, attempt, fail) else fail()
                }
                return
            } catch (e: Exception) {
                if (c === client) failRestore(home, e, attempt)
                return
            }
        }
    }

    /**
     * "Looking for your home on this network…" until it is announced ([heard] asks it there)
     * or [LOOK_MS] passes ([missed]: why it failed shows). The look starts, and ends in
     * [missed], under [restoreLock], so an announcement [heard] on the browsing thread at any
     * moment is either seen here or asks the home there: none falls between.
     */
    private suspend fun lookNearby(c: ApiClient, home: Home, attempt: Int, missed: () -> Unit) {
        val at = synchronized(restoreLock) { announced(home, _nearby.value).also { if (it == null) looking = home.url } }
        if (at != null) return moveTo(home, at)
        _progress.value = ConnectProgress.LookingNearby(attempt)
        sleep(LOOK_MS)
        synchronized(restoreLock) {
            if (looking != home.url || c !== client) return
            looking = null
            missed()
        }
    }

    private fun failRestore(home: Home, e: Exception, attempt: Int) =
        failWith(e.errorKind(), ConnectProgress.Failed(reasonFor(e), listOf(shown(home.url)), ConnectStage.Restore, attempt))

    /**
     * A kept sign-in that could not be checked: why ([failed]) is said first, then the
     * [problem] (Retry), both under [restoreLock]. The restore ends on OkHttp's thread while
     * the screens (and [heard]) read these on theirs: whoever sees the problem sees why.
     */
    private fun failWith(problem: ErrorKind, failed: ConnectProgress.Failed) = synchronized(restoreLock) {
        _progress.value = failed
        _restoreProblem.value = problem
    }

    /** Checks an address before the app moves to it (replaceable in tests). */
    internal var probe: HomeProbe = HomeProbe()

    /**
     * The home in use did not answer at its address: tries its other addresses, and moves to
     * the first where the same home answers. There the app uses that address's own tokens, or
     * signs in through Maktaba Cloud (no password) when it can, or asks the person to sign in.
     * False when no other address answers.
     */
    suspend fun reachElsewhere(): Boolean = reachElsewhere(_progress.value?.attempt ?: 1)

    private suspend fun reachElsewhere(attempt: Int): Boolean {
        val home = _current.value ?: return false
        for ((i, other) in home.addresses.withIndex()) {
            if (_current.value?.url == home.url) {
                _progress.value = ConnectProgress.Trying(shown(other), i + 1, home.addresses.size, attempt)
            }
            val info = try {
                probe.probe(other)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                continue
            }
            // the same home only: an address this home gave may belong to another machine on
            // another network (a local address away from home), and an unknown id proves nothing
            if (home.id == null || info.id == null || !sameHome(home.id, info.id)) continue
            if (_current.value?.url != home.url) return true
            use(home.copy(url = other))
            val cloud = this.cloud
            if (tokensFor(other).access == null && cloud?.signedIn == true && other in home.cloudAddresses) {
                runCatching { signInWithCloud() }
            }
            return true
        }
        return false
    }

    /**
     * Where the homes on this network come from (mDNS: the platform's, set before [discover]).
     */
    var discovery: (() -> Flow<List<FoundHome>>)? = null

    private val _nearby = MutableStateFlow<List<FoundHome>>(emptyList())
    /** The homes announced on this network now, while the app is in front ([discover]). */
    val nearby: StateFlow<List<FoundHome>> = _nearby.asStateFlow()

    private var browsing: Job? = null

    /**
     * Browses for homes while the app is in front (its screens call it as it comes and goes):
     * afresh each time it comes back, stopped in the background.
     */
    fun discover(front: Boolean) {
        browsing?.cancel()
        browsing = null
        _nearby.value = emptyList()
        val homes = discovery
        if (!front || homes == null) return
        browsing = scope.launch {
            // a network that cannot be browsed (no permission, no Wi-Fi) lists nothing
            homes().catch { }.collect(::heard)
        }
    }

    /** Browses afresh (another network, the permission just given), when browsing at all. */
    fun rediscover() {
        if (browsing != null) discover(true)
    }

    /**
     * The homes announced now. The saved homes are matched to them by id: an address a saved
     * home is announced at is kept among its others; the home in use, when it did not answer
     * at any of its addresses (looked for on the network, or its kept sign-in could not be
     * checked), is asked where it is announced, and its entry moves there when the same home
     * answers. A home that answers where it is is not moved: its tokens are that address's.
     */
    private fun heard(found: List<FoundHome>) {
        _nearby.value = found
        // matched before its addresses learn the announced one
        val home = _current.value
        val at = home?.let { announced(it, found) }
        learn(found)
        if (home == null || at == null) return
        synchronized(restoreLock) {
            if (_phase.value != Phase.SigningIn || (looking != home.url && _restoreProblem.value == null)) return
            looking = null
        }
        scope.launch { moveTo(home, at) }
    }

    /** Where [home] is announced, other than the addresses it has. */
    private fun announced(home: Home, found: List<FoundHome>): String? =
        found.firstOrNull { sameHome(home.id, it.id) && it.url != home.url && it.url !in home.addresses }?.url

    /** Saved homes announced at an address they do not list: kept among their others. */
    private fun learn(found: List<FoundHome>) {
        val known = _homes.value
        val learned = known.map { h ->
            val more = found.filter { sameHome(h.id, it.id) && it.url != h.url && it.url !in h.addresses }.map { it.url }
            if (more.isEmpty()) h else h.copy(addresses = (h.addresses + more).distinct())
        }
        if (learned == known) return
        _homes.value = learned
        _current.value?.let { c -> _current.value = learned.firstOrNull { it.url == c.url } ?: c }
        saveHomes()
    }

    /** The home in use, none of whose addresses answered, looked for on the network. */
    private var looking: String? = null

    private suspend fun moveTo(home: Home, url: String) {
        val attempt = _progress.value?.attempt ?: 1
        _progress.value = ConnectProgress.Trying(shown(url), 1, 1, attempt)
        val info = try {
            probe.probe(url)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            null
        }
        if (_current.value?.url != home.url) return
        // an announcement is what an address says of itself: the home's own answer decides
        if (info == null || !sameHome(home.id, info.id)) {
            val why = if (info == null) FailReason.NoAnswer else FailReason.OtherHome
            _progress.value = ConnectProgress.Failed(why, (listOf(home.url) + home.addresses + url).map(::shown), ConnectStage.Restore, attempt)
            return
        }
        val moved = home.copy(url = url, addresses = (home.addresses + home.url).filter { it != url }.distinct())
        _homes.value = _homes.value.map { if (it.url == home.url) moved else it }
        saveHomes()
        use(moved)
    }

    /** Signed in to Maktaba Cloud (in memory only: the app asks again after it restarts). */
    var cloud: CloudSession? = null

    private val _cloudSaved = MutableStateFlow<SavedCloudHomes?>(null)

    /**
     * The saved home list shown because Maktaba Cloud can't be reached (story 50.13), with the
     * time it was saved; null when the list is the cloud's own answer.
     */
    val cloudSaved: StateFlow<SavedCloudHomes?> = _cloudSaved.asStateFlow()

    /** The homes [cloud] reaches, kept for when it can't be reached; then the saved ones. */
    suspend fun cloudHomes(cloud: CloudSession): List<CloudHome> = try {
        cloud.homes().also { list ->
            cloud.user?.let { SavedCloudHomes.save(store, it, list, now()) }
            _cloudSaved.value = null
        }
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        val saved = cloud.user?.let { SavedCloudHomes.load(store, it.email) }
        if (!isCloudOutage(e) || saved == null) throw e
        _cloudSaved.value = saved
        saved.homes
    }

    /**
     * A sign-in Maktaba Cloud couldn't answer: this account's saved list, if there is one. Its
     * homes are opened at their saved addresses and signed in to with the home's own sign-in.
     */
    fun showSavedCloudHomes(email: String): Boolean {
        val saved = SavedCloudHomes.load(store, email) ?: return false
        _cloudSaved.value = saved
        return true
    }

    /** Signs out of Maktaba Cloud: its token and the saved home lists (story 50.13). */
    fun cloudSignOut() {
        cloud?.signOut()
        cloud = null
        _cloudSaved.value = null
        SavedCloudHomes.forgetAll(store)
    }

    /** The cloud's API address: the hosted one, or one the person chose. */
    var cloudApi: String
        get() = store.get(CloudSession.KEY_API) ?: CloudSession.DEFAULT_API
        set(value) = store.put(CloudSession.KEY_API, value.takeIf { it != CloudSession.DEFAULT_API })

    /**
     * Uses a home chosen in Maktaba Cloud: its own address when it answers (on its network),
     * else the relay's, both kept; then signs in there through the cloud.
     */
    suspend fun useCloudHome(home: CloudHome, probe: HomeProbe = this.probe) {
        val attempt = attemptFor(Tried(ConnectStage.Cloud, listOf(home.serverId)))
        again = { useCloudHome(home, probe) }
        val r = find(home.addresses, null, probe, ConnectStage.Cloud, attempt)
        val name = home.name.ifBlank { r.info.name ?: r.url.substringAfter("://") }
        use(
            Home(
                r.url, name, r.info.id,
                addresses = home.addresses + r.info.urls.mapNotNull { Home.normalizeWithPath(it) },
                cloudServer = home.serverId,
                cloudAddresses = home.addresses,
            ),
        )
        _progress.value = ConnectProgress.Found(name, attempt)
        succeeded()
        if (phase.value !is Phase.SignedIn) {
            val step = ConnectProgress.SigningIn(_current.value?.label ?: name, ConnectStage.Cloud, attempt)
            _progress.value = step
            try {
                signInWithCloud()
                clearIf(step)
            } catch (e: CancellationException) {
                clearIf(step)
                throw e
            } catch (e: Exception) {
                _progress.value = ConnectProgress.Failed(reasonFor(e), listOf(shown(r.url)), ConnectStage.Cloud, attempt)
                throw e
            }
        }
    }

    /**
     * Signs in to the home in use through Maktaba Cloud: a one-use assertion for it, which the
     * home turns into its own tokens for this address. The home decides who the person is
     * there and what they may do.
     */
    suspend fun signInWithCloud() {
        val c = client ?: return
        // story 50.13: the cloud can't vouch now; the home's own sign-in is showing
        if (this.cloud == null && _cloudSaved.value != null) throw CloudException(0, "cloud_down", "Maktaba Cloud can't be reached.")
        val cloud = this.cloud ?: throw CloudException(401, "signed_out", "Sign in to Maktaba Cloud.")
        val home = _current.value
        val server = home?.cloudServer ?: throw CloudException(0, "not_in_cloud", "This home was not chosen in Maktaba Cloud.")
        // only to an address the cloud gave for this home (Home.cloudAddresses)
        if (home.url !in home.cloudAddresses) throw CloudException(0, "not_a_cloud_address", "Sign in at this address with your password or a code.")
        val assertion = try {
            cloud.assertion(server)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (isCloudOutage(e)) throw CloudException(0, "cloud_down", "Maktaba Cloud can't be reached.")
            throw e
        }
        if (c !== client) return
        c.signInWithAssertion(assertion)
        signedIn(c, c.whoami())
    }

    /**
     * Signs this TV in with a cloud code's approval (story 58.03, on Android TV and Fire TV):
     * reaches the approving home by the first of the cloud's connections where it answers, among
     * those a certificate proves ([TvApproval.grantAddresses]: the cloud's id for it is not the
     * one it answers with), redeems the grant there (`POST /api/pairing/device/token`) for this
     * device's own tokens at that address, and then uses the home, which opens signed in as a
     * kept sign-in does (in the session's scope: the screen that asked may go away meanwhile).
     * The home decides who the TV is: the approver, restricted (a cloud code's TV never acts as
     * an admin). A home whose level does not fit is used unsigned, its compatibility page
     * showing, and the grant is not spent. [NotAHome] when no connection answers as the home;
     * the home's refusal as [ApiException.Status].
     */
    suspend fun signInWithTvApproval(approval: TvApproval, label: String, probe: HomeProbe = this.probe) {
        val attempt = attemptFor(Tried(ConnectStage.Cloud, listOf(approval.homeName.ifBlank { approval.homeId })))
        again = { signInWithTvApproval(approval, label, probe) }
        // its raw LAN addresses checked against its own names (story 50.15 §3)
        PinnedNames.pinHome(
            approval.homeId,
            approval.connections.mapNotNull { c -> c.tlsName?.takeIf { c.kind == "local_ip" }?.let { c.url to it } },
        )
        // only where a certificate proves the home ([TvApproval.grantAddresses])
        val r = find(approval.grantAddresses, null, probe, ConnectStage.Cloud, attempt)
        val name = r.info.name?.trim()?.takeIf { it.isNotEmpty() } ?: approval.homeName.ifBlank { r.url.substringAfter("://") }
        _progress.value = ConnectProgress.Found(name, attempt)
        succeeded()
        val home = Home(
            r.url, name, r.info.id,
            addresses = approval.addresses + r.info.urls.mapNotNull { Home.normalizeWithPath(it) },
            cloudServer = approval.homeId,
            cloudAddresses = approval.addresses,
        )
        // story 58.01: the home's level decides first, from the answer just read
        val known = _homes.value.firstOrNull { it.url == r.url }
        if (!admit(known?.copy(name = name) ?: home, r.info)) {
            use(home, checked = true, allowed = false)
            return
        }
        val step = ConnectProgress.SigningIn(known?.label ?: name, ConnectStage.Cloud, attempt)
        _progress.value = step
        try {
            val c = clientFor(home.httpUrl, tokensFor(r.url))
            val body = buildJsonObject {
                put("device_code", approval.grant)
                if (label.isNotBlank()) put("device_label", label)
            }
            val (status, text) = c.publicPost("/api/pairing/device/token", body)
            if (status != 200) throw ApiException.Status(status, text.take(200))
            val tokens = try {
                ApiClient.json.decodeFromString(AuthTokens.serializer(), text)
            } catch (e: Exception) {
                throw ApiException.Decoding(e.message ?: e.toString())
            }
            c.keep(tokens)
        } catch (e: CancellationException) {
            clearIf(step)
            throw e
        } catch (e: Exception) {
            _progress.value = ConnectProgress.Failed(reasonFor(e), listOf(shown(r.url)), ConnectStage.Cloud, attempt)
            throw e
        }
        // the TV's tokens are kept for this address: the home opens signed in
        use(home, checked = true)
    }

    /** Names a known home for this app ([nickname] blank: back to the home's own name). */
    fun rename(home: Home, nickname: String) {
        val n = nickname.trim().takeIf { it.isNotEmpty() }
        val renamed = { h: Home -> if (h.url == home.url) h.copy(nickname = n) else h }
        _homes.value = _homes.value.map(renamed)
        _current.value = _current.value?.let(renamed)
        saveHomes()
    }

    fun forget(home: Home) {
        tokensFor(home.url).clear()
        _homes.value = _homes.value.filterNot { it.url == home.url }
        saveHomes()
        if (_current.value?.url == home.url) switchHome()
    }

    fun switchHome() {
        _compatBlock.value = null
        _current.value = null
        client = null
        forgetCapabilities()
        _progress.value = null
        succeeded()
        again = null
        _phase.value = Phase.ChoosingHome
        store.put(KEY_HOME, null)
    }

    /**
     * Signs in with a username and password: "Signing in to …" in [progress], then nothing
     * (signed in) or why it failed (a wrong password, no answer, …), and the failure rethrown.
     */
    suspend fun signIn(username: String, password: String) {
        val c = client ?: return
        val home = _current.value ?: return
        val attempt = attemptFor(Tried(ConnectStage.Password, listOf(home.url)))
        val step = ConnectProgress.SigningIn(home.label, ConnectStage.Password, attempt)
        _progress.value = step
        try {
            c.signIn(username, password)
            signedIn(c, c.whoami())
            succeeded()
            clearIf(step)
        } catch (e: CancellationException) {
            clearIf(step)
            throw e
        } catch (e: Exception) {
            if (c === client && !refusedAsTooOld(e, home)) {
                _progress.value = ConnectProgress.Failed(reasonFor(e, password = true), listOf(shown(home.url)), ConnectStage.Password, attempt)
            }
            throw e
        }
    }

    /**
     * Signs in with a code (story 42.6): shows each code the home gives ([onCode]) until a
     * person signed in elsewhere approves it, then keeps this device's tokens. [progress] says
     * "Signing in", then the code waiting for approval and when it runs out.
     * [DeviceSignIn.Unsupported] when the home has no sign-in by code.
     *
     * A code that runs out is replaced by a new one when [renew]; else (story 48.37) the wait
     * ends: [progress] says the approval expired and [DeviceSignIn.Expired] is thrown (Retry
     * asks for a new code, attempt one more).
     */
    suspend fun signInWithCode(
        label: String,
        onCode: (DeviceCode) -> Unit,
        sleep: suspend (Long) -> Unit = this.sleep,
        renew: Boolean = true,
        onLookedUp: () -> Unit = {},
    ) {
        val c = client ?: return
        val home = _current.value ?: return
        val attempt = attemptFor(Tried(ConnectStage.Code, listOf(home.url)))
        val device = DeviceSignIn({ path, body -> c.publicPost(path, body) }, label, now, sleep)
        _progress.value = ConnectProgress.SigningIn(home.label, ConnectStage.Code, attempt)
        try {
            while (true) {
                val code = device.start()
                if (c !== client) return
                onCode(code)
                _progress.value = ConnectProgress.AwaitingApproval(code.code, device.deadline(code), attempt)
                val tokens = device.poll(code, onLookedUp)
                if (c !== client) return
                if (tokens != null) {
                    c.keep(tokens)
                    signedIn(c, c.whoami())
                    succeeded()
                    _progress.value = null
                    return
                }
                if (!renew) {
                    _progress.value = ConnectProgress.Failed(FailReason.ApprovalExpired, listOf(shown(home.url)), ConnectStage.Code, attempt)
                    throw DeviceSignIn.Expired()
                }
            }
        } catch (e: CancellationException) {
            val p = _progress.value
            if ((p is ConnectProgress.SigningIn && p.stage == ConnectStage.Code) || p is ConnectProgress.AwaitingApproval) _progress.value = null
            throw e
        } catch (e: DeviceSignIn.Expired) {
            throw e
        } catch (e: DeviceSignIn.Unsupported) {
            // the screen offers the password instead: nothing failed
            if (c === client) _progress.value = null
            throw e
        } catch (e: Exception) {
            if (c === client && !refusedAsTooOld(e, home)) {
                _progress.value = ConnectProgress.Failed(reasonFor(e), listOf(shown(home.url)), ConnectStage.Code, attempt)
            }
            throw e
        }
    }

    fun signOut() {
        _current.value?.let { tokensFor(it.url).clear() }
        forgetCapabilities()
        _progress.value = null
        _phase.value = Phase.SigningIn
    }

    /** A screen saw `ApiException.SignedOut`: back to signing in. */
    fun signedOut() {
        forgetCapabilities()
        _progress.value = null
        _phase.value = Phase.SigningIn
    }

    private fun signedIn(c: ApiClient, me: Me) {
        if (c !== client) return
        named(me.homeName)
        rememberAdmin(me.user.isAdmin)
        _phase.value = Phase.SignedIn(me.user, c)
        // what this home has on, at sign-in (the apps then follow it while in front)
        scope.launch { refreshCapabilities() }
    }

    /** Whether the person signed in at the current home runs it (Update the home's words, 58.01). */
    private fun rememberAdmin(admin: Boolean) {
        val home = _current.value ?: return
        if (home.admin == admin) return
        val marked = home.copy(admin = admin)
        _current.value = marked
        _homes.value = _homes.value.map { if (it.url == home.url) marked else it }
        saveHomes()
    }

    /** The current home's name as the home says it (null: it did not say, so the name stays). */
    internal fun named(name: String?) {
        val home = _current.value ?: return
        if (name == null || home.name == name) return
        val renamed = home.copy(name = name)
        _current.value = renamed
        _homes.value = _homes.value.map { if (it.url == home.url) renamed else it }
        saveHomes()
    }

    private fun loadHomes(): List<Home> {
        val saved = store.get(KEY_HOMES)
            ?.let { runCatching { ApiClient.json.decodeFromString(ListSerializer(Home.serializer()), it) }.getOrNull() }
            ?: return emptyList()
        // story 35.17: a home saved at an http:// address moves to https:// on the same host and
        // port, its kept sign-in with it; its CA is asked about on the next contact
        val moved = saved.map { h ->
            val url = Home.secure(h.url)
            if (url != h.url) moveTokens(h.url, url)
            h.copy(url = url, addresses = h.addresses.map { Home.secure(it) }.distinct(),
                cloudAddresses = h.cloudAddresses.map { Home.secure(it) }.distinct())
        }
        if (moved != saved) {
            store.put(KEY_HOMES, ApiClient.json.encodeToString(ListSerializer(Home.serializer()), moved))
            store.get(KEY_HOME)?.let { store.put(KEY_HOME, Home.secure(it)) }
        }
        return moved
    }

    /** Moves the tokens kept for the address [from] to [to] (the same home, now over HTTPS). */
    private fun moveTokens(from: String, to: String) {
        val old = tokensFor(from)
        val access = old.access
        val refresh = old.refresh
        if (access != null && refresh != null) {
            val new = tokensFor(to)
            new.save(AuthTokens(access, refresh))
            old.recoveryPass?.let { new.recoveryPass = it }
        }
        old.clear()
    }

    private fun saveHomes() {
        store.put(KEY_HOMES, ApiClient.json.encodeToString(ListSerializer(Home.serializer()), _homes.value))
    }

    /** What a try is of: its flow and what it is tried at (an attempt counts up while it stays the same). */
    private data class Tried(val stage: ConnectStage, val at: List<String>)

    private companion object {
        const val KEY_HOMES = "homes"
        const val KEY_HOME = "home"

        /** How many times a busy or starting home is waited for on launch before it counts as failed. */
        const val BUSY_TRIES = 5

        /** The wait when a busy home does not say (no Retry-After), and the longest one kept. */
        const val BUSY_WAIT_SEC = 5L
        const val MAX_WAIT_SEC = 120L

        /** How long a home that does not answer is looked for on the network before it counts as failed. */
        const val LOOK_MS = 15_000L

        /** How often a home's capabilities are asked again while the app is in front (story 51.11). */
        const val CAPABILITIES_EVERY_MS = 5 * 60_000L

        /** Why [e] failed, as a person reads it ([password]: a 400-403 is the username and password). */
        fun reasonFor(e: Throwable, password: Boolean = false): FailReason {
            if (e is NotAHome) return e.reason
            if (password && e is ApiException.Status && e.code in 400..403) return FailReason.WrongPassword
            return when (e.errorKind()) {
                ErrorKind.Unreachable -> FailReason.NoAnswer
                ErrorKind.Busy, ErrorKind.TranscodeBusy -> FailReason.Busy
                else -> FailReason.Other
            }
        }
    }
}
