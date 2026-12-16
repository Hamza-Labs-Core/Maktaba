package com.hamzalabs.maktaba.core.api

import com.hamzalabs.maktaba.core.session.KeyValueStore
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.internal.tls.OkHostnameVerifier
import java.io.ByteArrayInputStream
import java.net.Socket
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.CertPathValidator
import java.security.cert.CertificateException
import java.security.cert.CertificateFactory
import java.security.cert.PKIXParameters
import java.security.cert.TrustAnchor
import java.security.cert.X509Certificate
import java.util.Base64
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLEngine
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.TrustManager
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509ExtendedTrustManager
import javax.net.ssl.X509TrustManager

/**
 * The homes' own certificate authorities (Epic 35 story 35.17): every home serves HTTPS with a
 * certificate from its cluster CA, which no system trusts. When a person adds a home, the app
 * reads the CA the home serves ([firstContact]), shows its code ([code]) and pins it for the
 * home's address once the person confirmed the code matches the home's Settings ([pin]). From
 * then on a connection to that address accepts a certificate that chains to a public root (the
 * cloud's paths) or to a CA pinned for that very address, and nothing else ([trustManager]).
 *
 * Pins are per address (host and port), as a home is reached at each of its addresses: one
 * address may hold the CAs of two of the person's homes (two houses whose homes sit on the same
 * private address), both of which the person confirmed. The hostname check stays OkHttp's
 * (OkHostnameVerifier), so a pinned CA's certificate is accepted only for the address or
 * name it was issued for.
 */
object HomeTrust {
    /** address (host|port) to the DER of each CA pinned there */
    private val pins = ConcurrentHashMap<String, List<ByteArray>>()
    @Volatile private var store: KeyValueStore? = null

    private const val KEY = "home_ca_pins"

    /** Where the pins are kept between launches (the session's store); reads them back. */
    fun load(store: KeyValueStore) {
        this.store = store
        val saved = store.get(KEY)?.let {
            runCatching { ApiClient.json.decodeFromString(MapSerializer(String.serializer(), ListSerializer(String.serializer())), it) }.getOrNull()
        } ?: emptyMap()
        pins.clear()
        for ((k, v) in saved) pins[k] = v.mapNotNull { runCatching { Base64.getDecoder().decode(it) }.getOrNull() }
    }

    private fun save() {
        val s = store ?: return
        s.put(KEY, ApiClient.json.encodeToString(
            MapSerializer(String.serializer(), ListSerializer(String.serializer())),
            pins.mapValues { (_, v) -> v.map { Base64.getEncoder().encodeToString(it) } },
        ))
    }

    private fun key(host: String, port: Int) = host.removeSurrounding("[", "]").lowercase() + "|" + port

    private fun keyOf(url: String): String? = url.toHttpUrlOrNull()?.let { key(it.host, it.port) }

    /**
     * Pins [caDer] for [url]'s address. [replace]: the person confirmed a new CA where another
     * was pinned (the home's identity changed): it takes the old one's place.
     */
    fun pin(url: String, caDer: ByteArray, replace: Boolean = false) {
        val k = keyOf(url) ?: return
        pins.compute(k) { _, cur ->
            val kept = if (replace) emptyList() else cur.orEmpty()
            if (kept.any { it.contentEquals(caDer) }) kept else kept + caDer
        }
        save()
    }

    /** Pins [caDer] for [urls] too (the other addresses a pinned home gave of itself). */
    fun pinAlso(urls: List<String>, caDer: ByteArray) {
        for (u in urls) if (u.toHttpUrlOrNull()?.isHttps == true) pin(u, caDer)
    }

    /** The CAs pinned for [url]'s address. */
    fun pinned(url: String): List<ByteArray> = keyOf(url)?.let { pins[it] }.orEmpty()

    /** Forgets every pin (tests). */
    fun clear() {
        pins.clear()
        save()
    }

    /**
     * The home's code for a CA (story 35.17 D5): the first 16 characters of the base32 of its
     * DER's SHA-256, in four groups of four. The home's Settings show the same (its `ca.Code`).
     */
    fun code(caDer: ByteArray): String {
        val s = base32(MessageDigest.getInstance("SHA-256").digest(caDer)).take(16)
        return s.chunked(4).joinToString("-")
    }

    private fun base32(b: ByteArray): String {
        val alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
        val out = StringBuilder()
        var buffer = 0
        var bits = 0
        for (x in b) {
            buffer = (buffer shl 8) or (x.toInt() and 0xff)
            bits += 8
            while (bits >= 5) {
                out.append(alphabet[(buffer shr (bits - 5)) and 31])
                bits -= 5
            }
        }
        if (bits > 0) out.append(alphabet[(buffer shl (5 - bits)) and 31])
        return out.toString()
    }

    private val system: X509TrustManager by lazy {
        val f = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm())
        f.init(null as KeyStore?)
        f.trustManagers.filterIsInstance<X509TrustManager>().first()
    }

    /** Whether [chain] chains to [caDer] (validity included; the hostname is checked elsewhere). */
    internal fun chainsTo(chain: Array<X509Certificate>, caDer: ByteArray): Boolean = runCatching {
        val ca = certificate(caDer)
        val path = CertificateFactory.getInstance("X.509").generateCertPath(chain.filter { !it.encoded.contentEquals(caDer) })
        val params = PKIXParameters(setOf(TrustAnchor(ca, null))).apply { isRevocationEnabled = false }
        CertPathValidator.getInstance("PKIX").validate(path, params)
        true
    }.getOrDefault(false)

    internal fun certificate(der: ByteArray): X509Certificate =
        CertificateFactory.getInstance("X.509").generateCertificate(ByteArrayInputStream(der)) as X509Certificate

    /**
     * The trust every client that can reach a home uses ([ApiClient.defaultHttp]): the system's
     * roots, else a CA pinned for the address the connection went to.
     */
    val trustManager: X509ExtendedTrustManager = object : X509ExtendedTrustManager() {
        override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String, socket: Socket?) {
            val s = socket as? SSLSocket
            check(chain, authType, s?.handshakeSession?.peerHost ?: s?.inetAddress?.hostAddress, s?.port ?: -1)
        }

        override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String, engine: SSLEngine?) =
            check(chain, authType, engine?.peerHost, engine?.peerPort ?: -1)

        override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) =
            check(chain, authType, null, -1)

        private fun check(chain: Array<X509Certificate>, authType: String, host: String?, port: Int) {
            try {
                system.checkServerTrusted(chain, authType)
                return
            } catch (e: CertificateException) {
                val cas = if (host != null && port > 0) pins[key(host, port)].orEmpty() else emptyList()
                if (cas.any { chainsTo(chain, it) }) return
                throw e
            }
        }

        override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String, socket: Socket?) =
            throw CertificateException("no client certificates")

        override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String, engine: SSLEngine?) =
            throw CertificateException("no client certificates")

        override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) =
            throw CertificateException("no client certificates")

        override fun getAcceptedIssuers(): Array<X509Certificate> = system.acceptedIssuers
    }

    val socketFactory: SSLSocketFactory by lazy {
        SSLContext.getInstance("TLS").apply { init(null, arrayOf<TrustManager>(trustManager), null) }.socketFactory
    }

    /**
     * Whether [e] (or what caused it) is TLS failing: a certificate no trust here accepts, or a
     * home that answered TLS with plain HTTP (a home from before story 35.17). OkHttp tries
     * each of an address's routes (IPv4 and IPv6 of a name): the TLS failure of one may sit
     * among the suppressed failures of the last, so those are looked at too.
     */
    fun untrusted(e: Throwable?, depth: Int = 0): Boolean {
        var t = e
        while (t != null && depth < 4) {
            if (t is javax.net.ssl.SSLException || t is CertificateException || t is java.security.cert.CertPathValidatorException) return true
            if (t.suppressed.any { untrusted(it, depth + 1) }) return true
            t = t.cause.takeIf { it !== t }
        }
        return false
    }

    /**
     * Asks the person whether [contact]'s code matches their home's ([changed]: another CA was
     * pinned at that address: the home's identity changed). The app's session sets it; null
     * (no one to ask): nothing new is trusted.
     */
    @Volatile var ask: (suspend (contact: FirstContact, changed: Boolean) -> Boolean)? = null

    /** Whether [caDer] is pinned at any address (a CA the person already confirmed). */
    fun known(caDer: ByteArray): Boolean = pins.values.any { l -> l.any { it.contentEquals(caDer) } }

    /** What the home at an address presented: its CA (from `ca.crt`), checked against its certificate. */
    class FirstContact(val url: String, val caDer: ByteArray) {
        val code: String get() = code(caDer)
    }

    /** Why [firstContact] could not read a home's CA. */
    sealed class NoContact(message: String) : Exception(message) {
        /** It does not speak TLS there (a home from before story 35.17). */
        class NoTls(why: String) : NoContact(why)

        /** Its certificate and the CA it served do not agree, or it serves no CA. */
        class Mismatch(why: String) : NoContact(why)
    }

    /**
     * Reads the CA the home at [base] serves (`GET /api/cluster/ca.crt` over TLS), keeping the
     * certificate it presented, and checks that the one chains to the other and is valid for
     * the address. Nothing it read is trusted until the person confirms the code.
     */
    fun firstContact(base: HttpUrl): FirstContact {
        var presented: Array<X509Certificate>? = null
        val capture = object : X509TrustManager {
            override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) =
                throw CertificateException("no client certificates")

            override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {
                presented = chain // checked below, against the CA it serves
            }

            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
        }
        val ctx = SSLContext.getInstance("TLS").apply { init(null, arrayOf<TrustManager>(capture), null) }
        val http = OkHttpClient.Builder()
            .sslSocketFactory(ctx.socketFactory, capture)
            .hostnameVerifier { _, _ -> true } // checked below, by OkHttp's own verifier
            .connectTimeout(4, TimeUnit.SECONDS)
            .readTimeout(8, TimeUnit.SECONDS)
            .callTimeout(10, TimeUnit.SECONDS)
            .build()
        val prefix = base.encodedPath.trimEnd('/')
        val url = base.newBuilder().scheme("https").encodedPath("$prefix/api/cluster/ca.crt").query(null).build()
        val pem = try {
            http.newCall(Request.Builder().url(url).header(ClientHeader.NAME, ClientHeader.value).build()).execute().use { r ->
                if (r.code != 200) throw NoContact.Mismatch("ca.crt answered ${r.code}")
                r.body.string()
            }
        } catch (e: NoContact) {
            throw e
        } catch (e: Exception) {
            throw NoContact.NoTls(e.message ?: e.javaClass.simpleName)
        }
        val der = runCatching {
            val b64 = pem.substringAfter("-----BEGIN CERTIFICATE-----").substringBefore("-----END CERTIFICATE-----")
                .filter { !it.isWhitespace() }
            Base64.getDecoder().decode(b64).also { certificate(it) }
        }.getOrNull() ?: throw NoContact.Mismatch("ca.crt is not a certificate")
        val chain = presented ?: throw NoContact.Mismatch("no certificate presented")
        if (!certificate(der).let { it.basicConstraints >= 0 }) throw NoContact.Mismatch("ca.crt is not a CA")
        if (!chainsTo(chain, der)) throw NoContact.Mismatch("the home's certificate is not from the CA it serves")
        if (!OkHostnameVerifier.verify(base.host, chain[0])) throw NoContact.Mismatch("the home's certificate is not for ${base.host}")
        return FirstContact(base.toString(), der)
    }
}
