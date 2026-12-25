import CryptoKit
import Foundation
import Security

/// The homes' own certificate authorities (Epic 35 story 35.17): every home serves HTTPS with a
/// certificate from its cluster CA, which no system trusts. When a person adds a home, the app
/// reads the CA the home serves (`firstContact`), shows its code (`code`) and pins it for the
/// home's address once the person confirmed the code matches the home's Settings (`pin`). From
/// then on a connection to that address accepts a certificate the system trusts (the cloud's
/// paths) or one that chains to a CA pinned for that very address, valid for the address or
/// name it was reached at, and nothing else (`PinnedTrust`).
///
/// Pins are per address (host and port), as a home is reached at each of its addresses: one
/// address may hold the CAs of two of the person's homes (two houses whose homes sit on the
/// same private address), both of which the person confirmed.
public final class HomeTrust: @unchecked Sendable {
    public static let shared = HomeTrust()

    private let lock = NSLock()
    // address (host|port) to the DER of each CA pinned there
    private var pins: [String: [Data]] = [:]
    private var defaults: UserDefaults?
    private var asker: (@Sendable (FirstContact, Bool) async -> Bool)?

    static let key = "home_ca_pins"

    public init() {}

    /// Where the pins are kept between launches (the session's defaults); reads them back.
    public func load(_ defaults: UserDefaults) {
        let saved = (defaults.data(forKey: Self.key)).flatMap { try? JSONDecoder().decode([String: [Data]].self, from: $0) } ?? [:]
        lock.withLock {
            self.defaults = defaults
            pins = saved
        }
    }

    private func save() {
        let (d, p) = lock.withLock { (defaults, pins) }
        guard let d, let data = try? JSONEncoder().encode(p) else { return }
        d.set(data, forKey: Self.key)
    }

    static func key(_ host: String, _ port: Int) -> String { PinnedNames.key(host, port) }

    static func key(_ url: URL) -> String? {
        guard let host = url.host(), !host.isEmpty else { return nil }
        return key(host, url.port ?? (url.scheme?.lowercased() == "http" ? 80 : 443))
    }

    /// Pins `caDER` for `url`'s address. `replace`: the person confirmed a new CA where another
    /// was pinned (the home's identity changed): it takes the old one's place.
    public func pin(_ url: URL, _ caDER: Data, replace: Bool = false) {
        guard let k = Self.key(url) else { return }
        lock.withLock {
            let kept = replace ? [] : pins[k, default: []]
            pins[k] = kept.contains(caDER) ? kept : kept + [caDER]
            refusedAt.remove(k)
        }
        save()
    }

    /// Puts back what was pinned at `url`'s address: the CA pinned since is another home's.
    func putBack(_ url: URL, _ cas: [Data]) {
        guard let k = Self.key(url) else { return }
        lock.withLock { pins[k] = cas.isEmpty ? nil : cas }
        save()
    }

    /// The CAs pinned for `url`'s address.
    public func pinned(_ url: URL) -> [Data] {
        guard let k = Self.key(url) else { return [] }
        return lock.withLock { pins[k] ?? [] }
    }

    func pinned(host: String, port: Int) -> [Data] {
        let k = Self.key(host, port)
        return lock.withLock { pins[k] ?? [] }
    }

    private var refusedAt: Set<String> = []

    /// Notes that a certificate at `host`:`port` was refused (`PinnedTrust`).
    func refused(host: String, port: Int) {
        let k = Self.key(host, port)
        _ = lock.withLock { refusedAt.insert(k) }
    }

    /// Whether a certificate at `url`'s address was refused since it was last pinned there: a
    /// home whose CA the person has not confirmed (yet, or since it changed).
    public func wasRefused(_ url: URL) -> Bool {
        guard let k = Self.key(url) else { return false }
        return lock.withLock { refusedAt.contains(k) }
    }

    /// Whether `caDER` is pinned at any address (a CA the person already confirmed).
    public func known(_ caDER: Data) -> Bool {
        lock.withLock { pins.values.contains { $0.contains(caDER) } }
    }

    /// Forgets every pin (tests).
    public func clear() {
        lock.withLock { pins.removeAll() }
        save()
    }

    /// Asks the person whether a contact's code matches their home's (`changed`: another CA
    /// was pinned at that address). The app's session sets it; nil (no one to ask): nothing new
    /// is trusted.
    public var ask: (@Sendable (FirstContact, Bool) async -> Bool)? {
        get { lock.withLock { asker } }
        set { lock.withLock { asker = newValue } }
    }

    /// The home's code for a CA (story 35.17 D5): the first 16 characters of the base32 of its
    /// DER's SHA-256, in four groups of four. The home's Settings show the same (its `ca.Code`).
    public static func code(_ caDER: Data) -> String {
        let s = String(base32(Data(SHA256.hash(data: caDER))).prefix(16))
        return stride(from: 0, to: s.count, by: 4).map { i -> String in
            let a = s.index(s.startIndex, offsetBy: i)
            return String(s[a ..< s.index(a, offsetBy: 4)])
        }.joined(separator: "-")
    }

    static func base32(_ data: Data) -> String {
        let alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567")
        var out = ""
        var buffer = 0
        var bits = 0
        for b in data {
            buffer = (buffer << 8) | Int(b)
            bits += 8
            while bits >= 5 {
                out.append(alphabet[(buffer >> (bits - 5)) & 31])
                bits -= 5
            }
            buffer &= (1 << bits) - 1
        }
        if bits > 0 { out.append(alphabet[(buffer << (5 - bits)) & 31]) }
        return out
    }

    /// Whether `trust` (a server's chain) is valid for `host` and chains to one of `cas`.
    static func evaluate(_ trust: SecTrust, host: String, anchors cas: [Data]) -> Bool {
        let certs = cas.compactMap { SecCertificateCreateWithData(nil, $0 as CFData) }
        guard !certs.isEmpty else { return false }
        SecTrustSetPolicies(trust, SecPolicyCreateSSL(true, host as CFString))
        SecTrustSetAnchorCertificates(trust, certs as CFArray)
        SecTrustSetAnchorCertificatesOnly(trust, true)
        var error: CFError?
        return SecTrustEvaluateWithError(trust, &error)
    }

    /// Whether `error` is TLS failing: a certificate no trust here accepts, or a home that
    /// answered TLS with plain HTTP (a home from before story 35.17).
    public static func untrusted(_ error: Error) -> Bool {
        guard let e = error as? URLError else {
            let ns = error as NSError
            if ns.domain == NSURLErrorDomain { return untrusted(URLError(URLError.Code(rawValue: ns.code))) }
            return false
        }
        switch e.code {
        case .serverCertificateUntrusted, .serverCertificateHasUnknownRoot, .serverCertificateHasBadDate,
             .serverCertificateNotYetValid, .secureConnectionFailed, .clientCertificateRejected,
             .appTransportSecurityRequiresSecureConnection:
            return true
        default:
            return false
        }
    }

    /// What the home at an address presented: its CA (from `ca.crt`), checked against its
    /// certificate.
    public struct FirstContact: Sendable, Equatable {
        public let url: URL
        public let caDER: Data
        public var code: String { HomeTrust.code(caDER) }
    }

    /// Why `firstContact` could not read a home's CA.
    public enum NoContact: Error, Equatable {
        /// It does not speak TLS there (a home from before story 35.17).
        case noTLS(String)
        /// Its certificate and the CA it served do not agree, or it serves no CA.
        case mismatch(String)
    }

    /// Reads the CA the home at `base` serves (`GET /api/cluster/ca.crt` over TLS), keeping the
    /// certificate it presented, and checks that the one chains to the other and is valid for
    /// the address. Nothing it read is trusted until the person confirms the code.
    public static func firstContact(_ base: URL, timeout: TimeInterval = 8) async throws -> FirstContact {
        let capture = Capture()
        let session = URLSession(configuration: .ephemeral, delegate: capture, delegateQueue: nil)
        defer { session.finishTasksAndInvalidate() }
        var r = URLRequest(url: base.appending(path: "/api/cluster/ca.crt"))
        r.timeoutInterval = timeout
        r.setValue(ClientHeader.value, forHTTPHeaderField: ClientHeader.name)
        let data: Data
        let code: Int
        do {
            let (d, response) = try await session.data(for: r)
            data = d
            code = (response as? HTTPURLResponse)?.statusCode ?? 0
        } catch {
            throw noContact(error)
        }
        // starting or busy: it says nothing about its certificate yet
        guard code < 500 else { throw ReachFailure.unreachable("ca.crt answered \(code)") }
        guard code == 200 else { throw NoContact.mismatch("ca.crt answered \(code)") }
        guard let der = pemDER(data), let ca = SecCertificateCreateWithData(nil, der as CFData) else {
            throw NoContact.mismatch("ca.crt is not a certificate")
        }
        guard let chain = capture.chain, !chain.isEmpty else { throw NoContact.mismatch("no certificate presented") }
        var trust: SecTrust?
        guard SecTrustCreateWithCertificates(chain as CFArray, SecPolicyCreateBasicX509(), &trust) == errSecSuccess, let trust,
              evaluate(trust, host: base.host() ?? "", anchors: [SecCertificateCopyData(ca) as Data]) else {
            throw NoContact.mismatch("the home's certificate is not from the CA it serves, or not for \(base.host() ?? "")")
        }
        return FirstContact(url: base, caDER: der)
    }

    /// Why no answer came: TLS failed (it does not speak it), or nothing answered (off,
    /// restarting, another network).
    static func noContact(_ error: Error) -> Error {
        untrusted(error) ? NoContact.noTLS(error.localizedDescription) : ReachFailure.unreachable(error.localizedDescription)
    }

    static func pemDER(_ data: Data) -> Data? {
        guard let text = String(data: data, encoding: .utf8),
              let start = text.range(of: "-----BEGIN CERTIFICATE-----"),
              let end = text.range(of: "-----END CERTIFICATE-----", range: start.upperBound ..< text.endIndex) else { return nil }
        let b64 = text[start.upperBound ..< end.lowerBound].filter { !$0.isWhitespace }
        return Data(base64Encoded: String(b64))
    }

    /// Accepts any server certificate, keeping it: checked afterwards against the CA it serves.
    private final class Capture: NSObject, URLSessionDelegate, @unchecked Sendable {
        private let lock = NSLock()
        private var kept: [SecCertificate]?
        var chain: [SecCertificate]? { lock.withLock { kept } }

        func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge) async
            -> (URLSession.AuthChallengeDisposition, URLCredential?) {
            guard challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust,
                  let trust = challenge.protectionSpace.serverTrust else { return (.performDefaultHandling, nil) }
            let certs = (SecTrustCopyCertificateChain(trust) as? [SecCertificate]) ?? []
            lock.withLock { kept = certs }
            return (.useCredential, URLCredential(trust: trust))
        }
    }
}
