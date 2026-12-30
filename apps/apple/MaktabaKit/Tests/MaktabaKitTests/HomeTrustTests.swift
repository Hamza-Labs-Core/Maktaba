import Foundation
import Testing
@testable import MaktabaKit

// Epic 35 story 35.17 (TC6): a home's own CA, pinned on first contact once its code was
// confirmed; every home address over HTTPS, this device's own excepted; a home added before
// HTTPS moved to https:// with its sign-in.

@Suite struct HomeCodes {
    @Test func theCodeIsTheHomesOwn() {
        // the vector the home's Go code (ca.Code) and the Android apps share
        #expect(HomeTrust.code(Data("maktaba".utf8)) == "22HB-YLOG-GPXP-PURU")
    }

    @Test func aPEMIsReadAsItsCertificate() {
        let der = Data([0x30, 0x03, 0x02, 0x01, 0x01])
        let pem = "-----BEGIN CERTIFICATE-----\n\(der.base64EncodedString())\n-----END CERTIFICATE-----\n"
        #expect(HomeTrust.pemDER(Data(pem.utf8)) == der)
        #expect(HomeTrust.pemDER(Data("<html>not a certificate</html>".utf8)) == nil)
    }

    @Test func refusedTLSIsTold() {
        #expect(HomeTrust.untrusted(URLError(.serverCertificateUntrusted)))
        #expect(HomeTrust.untrusted(URLError(.serverCertificateHasUnknownRoot)))
        #expect(HomeTrust.untrusted(URLError(.secureConnectionFailed)))
        #expect(!HomeTrust.untrusted(URLError(.cannotConnectToHost)))
        #expect(!HomeTrust.untrusted(URLError(.timedOut)))
    }
}

@Suite struct HomePins {
    let a = URL(string: "https://192.0.2.9:8088")!
    let named = URL(string: "https://maktaba.local:8088")!

    @Test func aPinIsPerAddressAndKeptBetweenLaunches() throws {
        let defaults = try #require(UserDefaults(suiteName: "test.pins.\(UUID().uuidString)"))
        let t = HomeTrust()
        t.load(defaults)
        let ca = Data("ca-1".utf8)
        t.pin(a, ca)
        #expect(t.pinned(a) == [ca] && t.pinned(named).isEmpty && t.known(ca))
        #expect(t.pinned(host: "192.0.2.9", port: 8088) == [ca])
        #expect(t.pinned(host: "192.0.2.9", port: 8443).isEmpty)
        let again = HomeTrust()
        again.load(defaults)
        #expect(again.pinned(a) == [ca])
    }

    @Test func aChangedCaReplacesTheOld() {
        let t = HomeTrust()
        t.pin(a, Data("old".utf8))
        t.pin(a, Data("other home on the same address".utf8))
        #expect(t.pinned(a).count == 2)
        t.pin(a, Data("new".utf8), replace: true)
        #expect(t.pinned(a) == [Data("new".utf8)])
    }

    @Test func aRefusalIsNotedUntilTheAddressIsPinned() {
        let t = HomeTrust()
        #expect(!t.wasRefused(a))
        t.refused(host: "192.0.2.9", port: 8088)
        #expect(t.wasRefused(a) && !t.wasRefused(named))
        t.pin(a, Data("ca".utf8))
        #expect(!t.wasRefused(a))
    }
}

@Suite struct SecureAddresses {
    @Test func everyHomeAddressIsHTTPSButThisDevice() {
        #expect(Home.secure(URL(string: "http://192.168.1.5:8088")!).absoluteString == "https://192.168.1.5:8088")
        #expect(Home.secure(URL(string: "http://maktaba.local:8088/maktaba")!).absoluteString == "https://maktaba.local:8088/maktaba")
        #expect(Home.secure(URL(string: "https://home.example.com")!).absoluteString == "https://home.example.com")
        #expect(Home.secure(URL(string: "http://127.0.0.1:8080")!).absoluteString == "http://127.0.0.1:8080")
        #expect(Home.secure(URL(string: "http://localhost:8080")!).absoluteString == "http://localhost:8080")
        #expect(Home.normalize("http://[::1]:8080")?.absoluteString == "http://[::1]:8080")
    }

    @Test func aHomeAddedBeforeHTTPSMovesWithItsSignIn() {
        let secrets = FakeSecrets()
        let service = "test.\(UUID().uuidString)"
        let tokens = { (u: URL) in TokenStore(service: service, home: u, primary: secrets, legacy: nil) }
        let old = URL(string: "http://192.0.2.30:8088")!
        tokens(old).save(AuthTokens(accessToken: "access", refreshToken: "refresh", user: nil))
        let saved = [Home(url: old, name: "Maktaba Home", addresses: [URL(string: "http://192.0.2.31:8088")!, URL(string: "https://kitchen.relay.test")!])]
        let moved = AppSession.secured(saved, tokens: tokens)
        #expect(moved.first?.url.absoluteString == "https://192.0.2.30:8088")
        #expect(moved.first?.addresses?.map(\.absoluteString) == ["https://192.0.2.31:8088", "https://kitchen.relay.test"])
        #expect(moved.first?.name == "Maktaba Home")
        #expect(tokens(URL(string: "https://192.0.2.30:8088")!).access == "access")
        #expect(tokens(old).access == nil, "nothing is kept for the old address")
        // a home already on HTTPS is left as it is
        #expect(AppSession.secured(moved, tokens: tokens) == moved)
    }
}

/// A home whose TLS is refused until its CA (`good`) is pinned in `trust` (what `PinnedTrust`
/// does on a device): the first contact gives the CA, the person's answer decides.
final class TLSStub: URLProtocol, @unchecked Sendable {
    nonisolated(unsafe) static var trust: HomeTrust?
    nonisolated(unsafe) static var plain = false
    /// The connection of an earlier answer is still open: no certificate is checked again.
    nonisolated(unsafe) static var open = false
    nonisolated(unsafe) static var asked: [String] = []
    static let good = Data("the home's CA".utf8)
    static let lock = NSLock()

    static func session() -> URLSession {
        let c = URLSessionConfiguration.ephemeral
        c.protocolClasses = [TLSStub.self]
        return URLSession(configuration: c)
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        let url = request.url!
        let (trust, plain, open) = Self.lock.withLock { (Self.trust, Self.plain, Self.open) }
        if plain || !open && trust?.pinned(url).contains(Self.good) != true {
            client?.urlProtocol(self, didFailWithError: URLError(plain ? .secureConnectionFailed : .serverCertificateUntrusted))
            return
        }
        Self.lock.withLock { Self.asked.append(url.path()) }
        let body = switch url.path() {
        case "/api/auth/login": #"{"access_token":"a.b.c","refresh_token":"r"}"#
        case "/api/auth/me": #"{"id":"u1","username":"tester","is_admin":false,"home_name":"Living room"}"#
        case "/api/pairing/device":
            #"{"code":"AAAA-1111","device_code":"dc1","expires_at":"2099-01-01T00:00:00Z","verify_path":"/pair?code=AAAA-1111","interval":2}"#
        default: #"{"id":"home-1","name":"Maktaba Home","version":"1.0"}"#
        }
        client?.urlProtocol(self, didReceive: HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!,
                            cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }
}

@Suite(.serialized) struct FirstContactWithAHome {
    let home = URL(string: "https://192.0.2.40:8088")!
    let ca = Data("the home's CA".utf8)

    func probe(_ trust: HomeTrust, noTLS: Bool = false) -> HomeProbe {
        TLSStub.lock.withLock {
            TLSStub.trust = trust
            TLSStub.plain = noTLS
            TLSStub.open = false
            TLSStub.asked = []
        }
        let ca = self.ca
        return HomeProbe(session: TLSStub.session(), timeout: 2, trust: trust) { url in
            if noTLS { throw HomeTrust.NoContact.noTLS("plain HTTP") }
            return HomeTrust.FirstContact(url: url, caDER: ca)
        }
    }

    @Test func onlyWhatThePersonConfirmedIsPinned() async {
        let trust = HomeTrust()
        let asked = Box<String?>(nil)
        trust.ask = { contact, changed in
            asked.value = contact.code
            #expect(!changed)
            return false
        }
        #expect(await probe(trust).check(home) == .failure(.untrusted))
        #expect(asked.value == HomeTrust.code(ca))
        #expect(trust.pinned(home).isEmpty)

        trust.ask = { _, _ in true }
        guard case let .success(r) = await probe(trust).check(home) else {
            Issue.record("confirmed: a home")
            return
        }
        #expect(r.id == "home-1")
        #expect(trust.pinned(home) == [ca])
    }

    @Test func aCaConfirmedAtAnotherAddressIsNotAskedAgain() async {
        let trust = HomeTrust()
        trust.pin(URL(string: "https://maktaba.local:8088")!, ca)
        trust.ask = { _, _ in
            Issue.record("asked again")
            return false
        }
        guard case .success = await probe(trust).check(home) else {
            Issue.record("a home")
            return
        }
        #expect(trust.pinned(home) == [ca])
    }

    @Test func aChangedCaIsAskedAboutAndReplacesTheOld() async {
        let trust = HomeTrust()
        trust.pin(home, Data("the CA before".utf8))
        let changed = Box(false)
        trust.ask = { _, c in
            changed.value = c
            return true
        }
        guard case .success = await probe(trust).check(home) else {
            Issue.record("confirmed: a home")
            return
        }
        #expect(changed.value)
        #expect(trust.pinned(home) == [ca])
    }

    @Test func aHomeWithoutHTTPSIsSaidSo() async {
        let trust = HomeTrust()
        trust.ask = { _, _ in true }
        #expect(await probe(trust, noTLS: true).check(home) == .failure(.needsHTTPS))
        #expect(trust.pinned(home).isEmpty)
    }

    /// A session at the sign-in screen of a saved home whose CA was never confirmed: one added
    /// before HTTPS, or updated to it while the screen showed.
    @MainActor private func signingIn(_ trust: HomeTrust, noTLS: Bool = false, homeID: String? = nil) throws -> AppSession {
        let defaults = try #require(UserDefaults(suiteName: "test.signin.trust.\(UUID().uuidString)"))
        TokenStore(app: "test.signin.trust", home: home).clear()
        let s = AppSession(app: "test.signin.trust", defaults: defaults, probe: probe(trust, noTLS: noTLS), asksHomes: false,
                           homeSession: TLSStub.session(), discovery: NoDiscovery())
        s.use(Home(url: home, name: "Maktaba Home", homeID: homeID))
        return s
    }

    @MainActor @Test func signingInAsksForTheCodeThenSignsIn() async throws {
        let trust = HomeTrust()
        let asked = Box(0)
        trust.ask = { _, _ in
            asked.value += 1
            return true
        }
        let s = try signingIn(trust)
        defer { TokenStore(app: "test.signin.trust", home: home).clear() }
        try await s.signIn(username: "tester", password: "pw")
        #expect(s.signedIn)
        #expect(asked.value == 1)
        #expect(trust.pinned(home) == [ca])
    }

    @MainActor @Test func signingInSaysWhyTheHomeIsNotTrusted() async throws {
        let trust = HomeTrust()
        trust.ask = { _, _ in false }
        let refused = try signingIn(trust)
        await #expect(throws: ReachFailure.untrusted) { try await refused.signIn(username: "tester", password: "pw") }
        #expect(refused.progress == ConnectProgress(.failed(reason: .untrusted, tried: [home.progressAddress])))
        #expect(trust.pinned(home).isEmpty)

        let old = try signingIn(trust, noTLS: true)
        await #expect(throws: ReachFailure.needsHTTPS) { try await old.signIn(username: "tester", password: "pw") }
        #expect(old.progress == ConnectProgress(.failed(reason: .needsHTTPS, tried: [home.progressAddress])))
    }

    @MainActor @Test func signingInDoesNotGoToAnotherHomeAtTheAddress() async throws {
        let trust = HomeTrust()
        trust.pin(URL(string: "https://other.local:8088")!, ca)
        let s = try signingIn(trust, homeID: "home-2")
        await #expect(throws: ReachFailure.otherHome) { try await s.signIn(username: "tester", password: "pw") }
        #expect(!s.signedIn)
        #expect(TokenStore(app: "test.signin.trust", home: home).access == nil)
        #expect(trust.pinned(home).isEmpty, "the other home is not trusted at this home's address")

        // a second try, and a code, with the connection it answered on still open
        TLSStub.lock.withLock { TLSStub.open = true }
        await #expect(throws: ReachFailure.otherHome) { try await s.signIn(username: "tester", password: "pw") }
        #expect(s.progress?.refusal == .otherHome)
        let code = try #require(s.codeSignIn(label: "TV"))
        await code.run()
        #expect(code.progress?.refusal == .otherHome && code.pairing == nil)
        let asked = TLSStub.lock.withLock { TLSStub.asked }
        #expect(!asked.contains("/api/auth/login") && !asked.contains("/api/pairing/device"), "\(asked)")

        // the home itself is back at its address
        s.use(Home(url: home, name: "Maktaba Home", homeID: "home-1"))
        try await s.signIn(username: "tester", password: "pw")
        #expect(s.signedIn)
        TokenStore(app: "test.signin.trust", home: home).clear()
    }

    /// The list's other places that ask who answers do not leave the other home trusted.
    @MainActor @Test func aSavedSignInIsNotSentToAnotherHomeAtTheAddress() async throws {
        let trust = HomeTrust()
        trust.pin(URL(string: "https://other.local:8088")!, ca)
        let s = try signingIn(trust, homeID: "home-2")
        let tokens = TokenStore(app: "test.signin.trust", home: home)
        tokens.save(AuthTokens(accessToken: "a", refreshToken: "r", user: nil))
        defer { tokens.clear() }
        for _ in 1...2 {
            await s.retryRestore()
            #expect(!s.signedIn && s.restoreProblem != nil && s.progress?.refusal == .otherHome, "it says why")
            TLSStub.lock.withLock { TLSStub.open = true }
        }
        #expect(tokens.refresh == "r", "the sign-in stays for the home itself")
        #expect(trust.pinned(home).isEmpty)
        #expect(!TLSStub.lock.withLock { TLSStub.asked }.contains("/api/auth/me"))
    }

    /// Two homes the person has, the other one's CA trusted at this one's address already (an
    /// earlier release left it there): its id says it is the other.
    @MainActor @Test func aSavedHomeTrustedAtAnothersAddressIsStillAnotherHome() async throws {
        let trust = HomeTrust()
        let elsewhere = URL(string: "https://192.0.2.41:8088")!
        trust.pin(elsewhere, ca)
        trust.pin(home, ca)
        let s = try signingIn(trust)
        s.use(Home(url: elsewhere, name: "Summer house", homeID: "home-1"))
        s.use(Home(url: home, name: "Maktaba Home", homeID: "home-2"))
        for _ in 1...2 {
            await #expect(throws: ReachFailure.otherHome) { try await s.signIn(username: "tester", password: "pw") }
        }
        #expect(!TLSStub.lock.withLock { TLSStub.asked }.contains("/api/auth/login"))
        #expect(trust.pinned(home).isEmpty && trust.pinned(elsewhere) == [ca])
    }

    @Test func lookingForAHomeTrustsNoOtherAtItsAddress() async {
        let trust = HomeTrust()
        trust.pin(URL(string: "https://other.local:8088")!, ca)
        #expect(await probe(trust).reach([home], expectedID: "home-2") == .failure(.otherHome))
        #expect(trust.pinned(home).isEmpty)
        #expect(await (try? probe(trust).reach([home], expectedID: "home-1").get())?.id == "home-1")
        #expect(trust.pinned(home) == [ca])
    }

    @MainActor @Test func aRestoreSaysWhyTheHomeIsNotTrusted() async throws {
        let trust = HomeTrust()
        trust.ask = { _, _ in false }
        let s = try signingIn(trust)
        let tokens = TokenStore(app: "test.signin.trust", home: home)
        tokens.save(AuthTokens(accessToken: "a", refreshToken: "r", user: nil))
        defer { tokens.clear() }
        await s.retryRestore()
        #expect(s.restoreProblem != nil && s.progress?.refusal == .untrusted)
        #expect(tokens.refresh == "r")
    }

    /// The same home set up again (its CA pinned already, another id) still signs in.
    @MainActor @Test func aHomeSetUpAgainWithItsCASignsIn() async throws {
        let trust = HomeTrust()
        trust.pin(home, ca)
        let s = try signingIn(trust, homeID: "home-2")
        defer { TokenStore(app: "test.signin.trust", home: home).clear() }
        try await s.signIn(username: "tester", password: "pw")
        #expect(s.signedIn)
    }

    @Test func aHomeThatIsOffIsNotSaidToLackHTTPS() {
        #expect(HomeTrust.noContact(URLError(.cannotConnectToHost)) is ReachFailure)
        #expect(HomeTrust.noContact(URLError(.timedOut)) is ReachFailure)
        #expect(HomeTrust.noContact(URLError(.secureConnectionFailed)) is HomeTrust.NoContact)
    }

    @MainActor @Test func aCodeShowsOnceTheHomeIsConfirmed() async throws {
        let trust = HomeTrust()
        trust.ask = { _, _ in true }
        // as the sign-in screen makes it; the waits end the flow: the code is showing by then
        let clock = ConnectClock(now: { Date() }, sleep: { _ in throw CancellationError() })
        let s = try signingIn(trust)
        let f = try #require(s.codeSignIn(label: "TV", clock: clock))
        await f.run()
        #expect(s.current?.url == home)
        #expect(trust.pinned(home) == [ca])
        #expect(f.pairing != nil, "asked again at once, with no failure in between")
    }

    @MainActor @Test func aHomeWithoutHTTPSYetIsAskedAgain() async {
        let client = APIClient(home: home, tokens: TokenStore(app: "test.signin.trust", home: home), session: TLSStub.session())
        _ = probe(HomeTrust(), noTLS: true)
        let asked = Box(0)
        let clock = ConnectClock(now: { Date() }, sleep: { _ in if asked.value > 2 { throw CancellationError() } })
        let f = CodeSignIn(client: client, label: "TV", clock: clock, confirmed: { _ in
            asked.value += 1
            throw ReachFailure.needsHTTPS
        }) {}
        await f.run()
        #expect(asked.value == 3)
        #expect(f.progress?.step == .failed(reason: .needsHTTPS, tried: [home.progressAddress]))
    }

    @MainActor @Test func aCodeIsNotAskedForAgainAfterANo() async {
        let client = APIClient(home: home, tokens: TokenStore(app: "test.signin.trust", home: home), session: TLSStub.session())
        _ = probe(HomeTrust())
        let asked = Box(0)
        let f = CodeSignIn(client: client, label: "TV", confirmed: { _ in
            asked.value += 1
            throw ReachFailure.untrusted
        }) {}
        await f.run()
        #expect(asked.value == 1, "the person said no: not asked again by itself")
        #expect(f.progress == ConnectProgress(.failed(reason: .untrusted, tried: [home.progressAddress])))
    }
}

@MainActor @Suite struct TheCodeQuestion {
    @Test func theQuestionWaitsForTheAnswer() async throws {
        let defaults = try #require(UserDefaults(suiteName: "test.trust.\(UUID().uuidString)"))
        let s = AppSession(app: "test.trust", defaults: defaults, asksHomes: false, discovery: NoDiscovery())
        let contact = HomeTrust.FirstContact(url: URL(string: "https://192.0.2.50:8088")!, caDER: Data("ca".utf8))
        let answer = Task { await s.askTrust(contact, changed: false) }
        while s.trustQuestion == nil { await Task.yield() }
        #expect(s.trustQuestion == AppSession.TrustQuestion(address: "https://192.0.2.50:8088", code: HomeTrust.code(Data("ca".utf8)), changed: false))
        s.answerTrust(true)
        #expect(await answer.value)
        #expect(s.trustQuestion == nil)
    }

    @Test func theSameQuestionIsAskedOnce() async throws {
        let defaults = try #require(UserDefaults(suiteName: "test.trust.\(UUID().uuidString)"))
        let s = AppSession(app: "test.trust", defaults: defaults, asksHomes: false, discovery: NoDiscovery())
        let contact = HomeTrust.FirstContact(url: URL(string: "https://192.0.2.50:8088")!, caDER: Data("ca".utf8))
        let one = Task { await s.askTrust(contact, changed: false) }
        let two = Task { await s.askTrust(contact, changed: false) }
        while s.trustWaiters < 2 { await Task.yield() }
        s.answerTrust(true)
        #expect(s.trustQuestion == nil, "one answer for both")
        s.answerTrust(true) // a second question, if there was one: never left waiting
        #expect(await one.value)
        #expect(await two.value)
    }

    @Test func theAlertSaysTheCodeAndWhereTheHomeShowsIt() {
        let q = AppSession.TrustQuestion(address: "192.0.2.50:8088", code: "22HB-YLOG-GPXP-PURU", changed: true)
        for lang in [ConnectStrings.Language.en, .ar] {
            let words = ConnectStrings(lang)
            let m = HomeTrustAlert.message(q, words)
            #expect(m.contains("22HB-YLOG-GPXP-PURU") && m.contains("192.0.2.50:8088"))
            #expect(m.contains(words.text(.trustBodyChanged)) && m.contains(words.text(.trustWhere)))
        }
        #expect(ConnectStrings(.ar).text(.trustTitle) != ConnectStrings(.en).text(.trustTitle))
        // the web app's page, where its menu has it (story 11.15)
        #expect(ConnectStrings(.en).text(.trustWhere).contains("Account menu → Connect an app → This home's code"))
        #expect(ConnectStrings(.ar).text(.trustWhere).contains("قائمة الحساب ← ربط تطبيق ← رمز هذا الجهاز الرئيسي"))
    }
}

final class Box<T>: @unchecked Sendable {
    private let lock = NSLock()
    private var v: T
    init(_ v: T) { self.v = v }
    var value: T {
        get { lock.withLock { v } }
        set { lock.withLock { v = newValue } }
    }
}
