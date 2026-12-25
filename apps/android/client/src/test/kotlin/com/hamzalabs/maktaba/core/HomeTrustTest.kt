package com.hamzalabs.maktaba.core

import com.hamzalabs.maktaba.core.api.ApiClient
import com.hamzalabs.maktaba.core.api.AuthTokens
import com.hamzalabs.maktaba.core.api.HomeTrust
import com.hamzalabs.maktaba.core.session.AppSession
import com.hamzalabs.maktaba.core.session.FailReason
import com.hamzalabs.maktaba.core.session.Home
import com.hamzalabs.maktaba.core.session.HomeProbe
import com.hamzalabs.maktaba.core.session.NotAHome
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.builtins.ListSerializer
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Request
import okhttp3.tls.HandshakeCertificates
import okhttp3.tls.HeldCertificate
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

/**
 * Epic 35 story 35.17 (TC4): a home's own CA, pinned on first contact once its code was
 * confirmed. Over real TLS on 127.0.0.1: an unpinned home's certificate is refused, a pinned
 * CA's accepted by address and by name, another CA's refused; the first contact reads the CA the
 * home serves and refuses one its certificate does not come from; a home added before HTTPS moves
 * to https:// with its sign-in and is asked about on its next contact.
 */
class HomeTrustTest {
    private val ca = HeldCertificate.Builder().certificateAuthority(0).commonName("Maktaba home CA").build()
    private val otherCa = HeldCertificate.Builder().certificateAuthority(0).commonName("another home's CA").build()
    private val leaf = HeldCertificate.Builder()
        .addSubjectAlternativeName("127.0.0.1")
        .addSubjectAlternativeName("maktaba.test")
        .signedBy(ca)
        .build()
    private lateinit var server: MockWebServer

    /** The PEM the server says is its CA (`/api/cluster/ca.crt`). */
    private var served: String = ca.certificatePem()

    @Before
    fun setUp() {
        HomeTrust.load(MapStore())
        HomeTrust.ask = null
        server = MockWebServer()
        server.useHttps(HandshakeCertificates.Builder().heldCertificate(leaf, ca.certificate).build().sslSocketFactory())
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when (request.url.encodedPath) {
                "/api/cluster/ca.crt" -> MockResponse.Builder().body(served).build()
                "/api/discovery/home" -> MockResponse.Builder().body("""{"id":"h1","name":"Maktaba Home","version":"1.0"}""").build()
                "/api/auth/me" -> MockResponse.Builder().body("""{"id":"u1","username":"amina"}""").build()
                else -> MockResponse.Builder().body("ok").build()
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.close()
        HomeTrust.clear()
        HomeTrust.ask = null
    }

    private fun at(host: String = "127.0.0.1") = "https://$host:${server.port}"

    /** The app's client, with the home's name (`maktaba.test`) at this device. */
    private val http = ApiClient.defaultHttp.newBuilder().dns { host ->
        if (host == "maktaba.test") listOf(java.net.InetAddress.getByName("127.0.0.1")) else okhttp3.Dns.SYSTEM.lookup(host)
    }.build()

    private fun get(base: String): Int {
        http.connectionPool.evictAll() // a new handshake each time
        return http.newCall(Request.Builder().url("$base/api/health").build()).execute().use { it.code }
    }

    private fun refused(base: String): Boolean = try {
        get(base); false
    } catch (e: Exception) {
        assertTrue("refused by the trust, not something else: $e", HomeTrust.untrusted(e))
        true
    }

    @Test
    fun theCodeIsTheHomesOwn() {
        // the vector the home's Go code (ca.Code) and the Apple apps share
        assertEquals("22HB-YLOG-GPXP-PURU", HomeTrust.code("maktaba".toByteArray()))
    }

    @Test
    fun aPinnedCaIsAcceptedByAddressAndByName() {
        assertTrue("unpinned: refused", refused(at()))
        HomeTrust.pin(at(), ca.certificate.encoded)
        assertEquals(200, get(at()))
        assertTrue("pinned at another address only: refused by name", refused(at("maktaba.test")))
        HomeTrust.pin(at("maktaba.test"), ca.certificate.encoded)
        assertEquals(200, get(at("maktaba.test")))
    }

    @Test
    fun anotherHomesCaIsRefused() {
        HomeTrust.pin(at(), otherCa.certificate.encoded)
        assertTrue(refused(at()))
    }

    @Test
    fun pinsAreKeptBetweenLaunches() {
        val store = MapStore()
        HomeTrust.load(store)
        HomeTrust.pin(at(), ca.certificate.encoded)
        HomeTrust.load(MapStore())
        assertTrue(HomeTrust.pinned(at()).isEmpty())
        HomeTrust.load(store)
        assertTrue(HomeTrust.pinned(at()).single().contentEquals(ca.certificate.encoded))
        assertTrue(HomeTrust.known(ca.certificate.encoded))
    }

    @Test
    fun theFirstContactReadsTheCaTheHomeServes() {
        val fc = HomeTrust.firstContact(at().toHttpUrl())
        assertTrue(fc.caDer.contentEquals(ca.certificate.encoded))
        assertEquals(HomeTrust.code(ca.certificate.encoded), fc.code)
        assertTrue("nothing is pinned before the person confirms", HomeTrust.pinned(at()).isEmpty())
    }

    @Test
    fun aCaTheHomesCertificateIsNotFromIsRefused() {
        served = otherCa.certificatePem()
        try {
            HomeTrust.firstContact(at().toHttpUrl())
            fail("a CA that did not sign the home's certificate was read")
        } catch (_: HomeTrust.NoContact.Mismatch) {
        }
    }

    @Test
    fun aHomeWithoutHttpsIsSaidSo() {
        val plain = MockWebServer()
        plain.enqueue(MockResponse.Builder().body("ok").build())
        plain.start()
        try {
            HomeTrust.firstContact("https://127.0.0.1:${plain.port}".toHttpUrl())
            fail("plain HTTP read as TLS")
        } catch (_: HomeTrust.NoContact.NoTls) {
        } finally {
            plain.close()
        }
    }

    @Test
    fun theProbePinsOnlyWhatThePersonConfirmed() = runBlocking {
        var asked: String? = null
        HomeTrust.ask = { c, changed ->
            asked = c.code
            assertFalse(changed)
            false
        }
        try {
            HomeProbe().probe(at())
            fail("an unconfirmed home was used")
        } catch (e: NotAHome) {
            assertEquals(FailReason.Untrusted, e.reason)
        }
        assertEquals(HomeTrust.code(ca.certificate.encoded), asked)
        assertTrue(HomeTrust.pinned(at()).isEmpty())

        HomeTrust.ask = { _, _ -> true }
        assertEquals("h1", HomeProbe().probe(at()).id)
        assertTrue(HomeTrust.pinned(at()).single().contentEquals(ca.certificate.encoded))

    }

    @Test
    fun aCaConfirmedAtAnotherAddressIsNotAskedAgain() = runBlocking {
        HomeTrust.pin("https://192.0.2.9:8088", ca.certificate.encoded)
        HomeTrust.ask = { _, _ -> fail("asked again"); false }
        assertEquals("h1", HomeProbe().probe(at()).id)
        assertTrue(HomeTrust.pinned(at()).single().contentEquals(ca.certificate.encoded))
    }

    @Test
    fun aChangedCaIsAskedAboutAndReplacesTheOld() = runBlocking {
        HomeTrust.pin(at(), otherCa.certificate.encoded)
        var wasChanged = false
        HomeTrust.ask = { _, changed -> wasChanged = changed; true }
        HomeProbe().probe(at())
        assertTrue(wasChanged)
        assertTrue(HomeTrust.pinned(at()).single().contentEquals(ca.certificate.encoded))
    }

    @Test
    fun addressesAreHttpsButThisDevice() {
        assertEquals("https://192.168.1.5:8088", Home.normalize("192.168.1.5:8088"))
        assertEquals("https://192.168.1.5:8088", Home.normalize("http://192.168.1.5:8088"))
        assertEquals("https://maktaba.local:8088", Home.secure("http://maktaba.local:8088"))
        assertEquals("http://127.0.0.1:8080", Home.secure("http://127.0.0.1:8080"))
        assertEquals("http://localhost:8080", Home.normalize("http://localhost:8080"))
        assertEquals("https://example.com/maktaba", Home.normalizeWithPath("http://example.com/maktaba"))
    }

    @Test
    fun aHomeAddedBeforeHttpsMovesWithItsSignIn() {
        val store = MapStore()
        val old = "http://192.0.2.30:8088"
        store.put("homes", ApiClient.json.encodeToString(ListSerializer(Home.serializer()), listOf(Home(old, "Maktaba Home", addresses = listOf("http://192.0.2.31:8088")))))
        val tokens = mutableMapOf<String, MemoryTokens>()
        tokens[old] = MemoryTokens("access", "refresh")
        val s = AppSession(store, CoroutineScope(Dispatchers.Unconfined), { tokens.getOrPut(it) { MemoryTokens() } })
        val h = s.homes.value.single()
        assertEquals("https://192.0.2.30:8088", h.url)
        assertEquals(listOf("https://192.0.2.31:8088"), h.addresses)
        assertEquals("access", tokens.getValue("https://192.0.2.30:8088").access)
        assertNull("nothing is kept for the old address", tokens.getValue(old).access)
        assertFalse(store.map.getValue("homes").contains("http://"))
    }

    @Test
    fun aKeptSignInWaitsForTheCodeThenCarriesOn() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        try {
            val tokens = MemoryTokens()
            tokens.save(AuthTokens("access", "refresh"))
            val s = AppSession(MapStore(), scope, { tokens })
            s.use(Home(at(), "Maktaba Home"))
            val q = withTimeout(10_000) { s.trustQuestion.first { it != null } }!!
            assertEquals(HomeTrust.code(ca.certificate.encoded), q.code)
            assertFalse(q.changed)
            s.answerTrust(true)
            withTimeout(10_000) { s.phase.first { it is AppSession.Phase.SignedIn } }
            assertTrue(HomeTrust.pinned(at()).isNotEmpty())
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun aRefusedCodeKeepsTheSignInWaiting() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        try {
            val tokens = MemoryTokens()
            tokens.save(AuthTokens("access", "refresh"))
            val s = AppSession(MapStore(), scope, { tokens })
            s.use(Home(at(), "Maktaba Home"))
            withTimeout(10_000) { s.trustQuestion.first { it != null } }
            s.answerTrust(false)
            val failed = withTimeout(10_000) { s.progress.first { it is com.hamzalabs.maktaba.core.session.ConnectProgress.Failed } }
            assertEquals(FailReason.Untrusted, (failed as com.hamzalabs.maktaba.core.session.ConnectProgress.Failed).reason)
            assertEquals("the sign-in is kept", "access", tokens.access)
            assertTrue(HomeTrust.pinned(at()).isEmpty())
        } finally {
            scope.cancel()
        }
    }
}
