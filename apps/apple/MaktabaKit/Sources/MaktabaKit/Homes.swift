import Foundation
import Observation
import os

/// A home this app knows: its address, a name to show (its address until the home says
/// its name, or the one the person gave it), and the home's id when it said one (the same
/// home reached at another address stays one home).
///
/// The list lives in the app's defaults: addresses and names, nothing secret. Each home's
/// tokens are in the Keychain (`TokenStore`), one entry per home.
public struct Home: Codable, Hashable, Identifiable, Sendable {
    public var id: URL { url }
    /// The address in use (its tokens in the Keychain are kept under it).
    public var url: URL
    public var name: String
    /// The home's instance id (mDNS TXT `id`, `/api/discovery/home`), when it said one.
    public var homeID: String?
    /// The home's other addresses (a connect link's, `/api/discovery/home`'s `urls`).
    public var addresses: [URL]?
    /// The person named it: the home's own name no longer replaces it.
    public var renamed: Bool?
    public var lastUsed: Date?
    /// The home's id in Maktaba Cloud, when it was chosen through the cloud (story 42.7).
    public var cloudServerID: String?
    /// Whether the last person signed in here from this app runs the home (nil: no one yet):
    /// Update the home (story 58.01) speaks to an admin or to anyone else before sign-in.
    public var admin: Bool?

    public init(url: URL, name: String, homeID: String? = nil, addresses: [URL]? = nil, cloudServerID: String? = nil) {
        self.url = url
        self.name = name
        self.homeID = homeID
        self.addresses = addresses
        self.cloudServerID = cloudServerID
    }

    /// The address to show: host, the port when it has one, and a base path.
    public var displayAddress: String {
        var s = url.host() ?? url.absoluteString
        if let p = url.port { s += ":\(p)" }
        let path = url.path()
        if !path.isEmpty, path != "/" { s += path }
        return s
    }

    /// The name stands for nothing yet (the address's host, until the home says its name).
    var hasPlaceholderName: Bool {
        renamed != true && (name.isEmpty || name == url.host() || name == url.absoluteString)
    }

    /// The home's address from what a person types: https (story 35.17: the apps never speak
    /// plain HTTP to a home, save this device itself), no path, no trailing slash.
    public static func normalize(_ text: String) -> URL? {
        guard var c = components(text) else { return nil }
        c.path = ""
        return c.url
    }

    /// A home's base address keeping its path (a home served under `/maktaba`), without a
    /// trailing slash, query or fragment.
    public static func normalizeBase(_ text: String) -> URL? {
        guard var c = components(text) else { return nil }
        var path = c.path
        while path.hasSuffix("/") { path.removeLast() }
        c.path = path
        return c.url
    }

    /// The addresses to try for what a person typed, in order: as typed (with its path: a
    /// home under a base path), then the bare host, both over HTTPS.
    public static func candidates(for text: String) -> [URL] {
        let s = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let first = normalizeBase(s), let root = normalize(s) else { return [] }
        let out = [first, root]
        var seen = Set<URL>()
        return out.filter { seen.insert($0).inserted }
    }

    private static func components(_ text: String) -> URLComponents? {
        var s = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !s.isEmpty else { return nil }
        if !s.contains("://") { s = "https://" + s }
        guard var c = URLComponents(string: s), let host = c.host, !host.isEmpty,
              c.scheme == "http" || c.scheme == "https" else { return nil }
        if c.scheme == "http", !isLoopback(host) { c.scheme = "https" }
        c.query = nil
        c.fragment = nil
        c.user = nil
        c.password = nil
        return c
    }

    /// This device itself (its traffic never leaves it): the one place plain HTTP stays.
    public static func isLoopback(_ host: String) -> Bool {
        let h = host.trimmingCharacters(in: CharacterSet(charactersIn: "[]")).lowercased()
        return h == "localhost" || h.hasPrefix("127.") || h == "::1"
    }

    /// `url` over HTTPS (story 35.17), on the same host and port; this device's own address
    /// unchanged.
    public static func secure(_ url: URL) -> URL {
        guard url.scheme?.lowercased() == "http", let host = url.host(), !isLoopback(host),
              var c = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return url }
        c.scheme = "https"
        return c.url ?? url
    }

}

/// The app's state the screens bind to: the homes it knows, the one in use, who is signed
/// in there. One per app (`AppSession(app: "com.hamzalabs.maktaba.player")`).
@MainActor @Observable
public final class AppSession {
    public enum Phase: Equatable {
        case choosingHome
        case signingIn
        case signedIn(User)
    }

    public private(set) var homes: [Home]
    public private(set) var current: Home?
    public private(set) var phase: Phase = .choosingHome
    /// Saved homes' addresses where another home answered (`answer(at:of:)`).
    @ObservationIgnored private var otherHomeAt: Set<URL> = []
    /// The connection whose home said it is the one saved.
    @ObservationIgnored private weak var sameHome: APIClient?
    /// Asking who answers at the home in use, whose CA is not pinned yet: until it is known, the
    /// CA it pins may be another home's.
    @ObservationIgnored private var firstAnswer: Task<Void, Never>?
    public private(set) var client: APIClient?
    /// How the current home lets one sign in (nil: it has not said, or is from before).
    public private(set) var signInMethods: SignInMethods?
    /// Addresses are being tried (a typed address, a scanned code, an opened link).
    public var connecting: Bool { connects > 0 }
    /// The connects under way (one ending as the next begins: a saved home found on the network).
    private var connects = 0
    /// The homes announced on this network now, while the app is in front (`discover`).
    public private(set) var nearby: [HomeBrowser.Found] = []
    /// Browsing for homes (the app in front).
    private var discovering = false
    private let discovery: any HomeDiscovering
    /// A saved home none of whose addresses answered, waited for on the network (`lookingNearby`).
    private var looking: (id: UUID, homeID: String?, saved: URL, tried: [URL])?
    /// How long a saved home is looked for on the network before why it was not found shows.
    static let lookFor: Duration = .seconds(15)
    /// Why the last address, code or link did not lead to a home (cleared by the screens;
    /// clearing it clears the failed `progress` it came with).
    public var connectProblem: ReachFailure? {
        didSet {
            if connectProblem == nil, progressFromConnect, progress?.isWorking == false {
                progress = nil
                progressFromConnect = false
            }
        }
    }
    /// What connecting, restoring or signing in by password is doing now (story 48.37), step
    /// by step; nil: nothing in flight and nothing failed. The start screens draw it.
    public private(set) var progress: ConnectProgress?
    /// The failed `progress` is a connect's (cleared with `connectProblem`).
    private var progressFromConnect = false
    /// Which attempt the current connect, restore or sign-in is (a Retry adds one).
    private var attempt = 1
    /// The last addresses asked (Retry asks them again), and the saved home's address when
    /// they were a saved home's (it moves to the address that answers).
    private var lastConnect: (candidates: [URL], name: String?, homeID: String?, saved: URL?)?
    /// Hears every `progress` published, in order (the tests' transition log).
    var progressObserver: (@MainActor (ConnectProgress?) -> Void)?
    /// The "Approve a sign-in" sheet is up (the account menus open it).
    public var approvingSignIn = false
    /// The saved sign-in is being checked with the home (at launch, on picking a home).
    public private(set) var restoring = false
    /// The saved sign-in could not be checked: the home did not answer, or failed. The
    /// tokens stay; the sign-in screen says why and offers `retryRestore`.
    public private(set) var restoreProblem: HomeFailure?

    /// Maktaba Cloud (story 42.7): its token in memory only, gone when the app quits.
    public private(set) var cloud: CloudClient
    /// The cloud account signed in here (nil: not signed in to the cloud).
    public private(set) var cloudUser: CloudUser?
    /// The homes that account reaches, as the cloud last said.
    public private(set) var cloudHomes: [CloudHome] = []
    /// When `cloudHomes` is the saved list because Maktaba Cloud can't be reached (story 50.13):
    /// the time it was saved. nil: the list is the cloud's answer.
    public private(set) var cloudHomesSavedAt: Date?
    /// The saved list is over 30 days old: some addresses may have changed.
    public var cloudHomesOld: Bool { cloudHomesSavedAt.map { Date.now.timeIntervalSince($0) > SavedCloudHomes.oldAfter } ?? false }
    /// Shown from the saved list after a sign-in the cloud couldn't answer: picking a home
    /// goes to its own sign-in (no assertion can be had).
    public private(set) var cloudOffline = false
    /// The "Through Maktaba Cloud" sheet is up (the home picker opens it; it stays up while
    /// the chosen home is reached and signed in to).
    public var choosingThroughCloud = false
    /// What the signed-in home says is on (story 51.11): every feature on until it answers,
    /// asked again on every sign-in, here and at another home.
    public let capabilities: CapabilitiesStore
    /// The signed-in account's parental limit and watching time (Epic 57), asked only by an
    /// app that shows them (`parental: true`: the Player).
    public let parental = ParentalStore()
    /// Called when the signed-in account's limit changed (the store's `epoch` moved), with
    /// the home and the user: the app drops what it kept on the device for the account. Set
    /// once at launch and handed to the store at every sign-in before its first question,
    /// so the first answer's change (a limit that came while the app was closed) is heard
    /// whatever screen shows.
    @ObservationIgnored public var parentalChanged: (@MainActor (_ home: URL, _ user: String) -> Void)?
    /// The device's age signal for this sign-in (story 57.04); sends nothing until the app
    /// gives it a source (`ageSignal.use`).
    public let ageSignal = AgeSignalSender()
    /// The link scope of a sign-in through Maktaba Cloud, as the home said at sign-in
    /// (`GET /api/auth/me`'s `cloud_scope`); nil for a sign-in on the home itself.
    public private(set) var cloudScope: String?
    /// A play-only sign-in through Maktaba Cloud: it watches, and the home refuses its every
    /// change (403 `cloud_scope`), so a screen that changes things says so up front.
    public var playOnly: Bool { signedIn && cloudScope == "play" }
    private let usesParental: Bool

    public var signedIn: Bool {
        if case .signedIn = phase { true } else { false }
    }

    /// The homes, the last used first.
    public var recentHomes: [Home] {
        homes.enumerated().sorted { a, b in
            let (x, y) = (a.element.lastUsed ?? .distantPast, b.element.lastUsed ?? .distantPast)
            return x != y ? x > y : a.offset < b.offset
        }.map(\.element)
    }

    private let app: String
    private let defaults: UserDefaults
    private let probe: HomeProbe

    /// This app's build for the compatibility contract (Epic 58 story 58.01): each time the app
    /// reaches a home it decides, from the home's API level and client floor, whether to carry
    /// on or show Update the home or Update this app (`compatBlock`). nil: no check.
    private let compatApp: CompatApp?
    /// Update the home or Update this app, when this app and the home in use are too far
    /// apart; nil: carry on.
    public private(set) var compatBlock: CompatBlock?

    /// Whether this app can carry on at `home`, from what it said of itself; else
    /// `compatBlock` says why. Always true without `compatApp`.
    private func admit(_ home: Home, _ reached: ReachedHome) -> Bool {
        guard let compatApp else { return true }
        let verdict = Compat.decide(reached.compat, compatApp)
        if verdict == .ok { return true }
        block(verdict, home, version: reached.version)
        return false
    }

    private func block(_ verdict: CompatVerdict, _ home: Home, version: String?) {
        compatBlock = CompatBlock(verdict: verdict, homeURL: home.url, homeName: home.name, homeVersion: version,
                                  admin: home.admin, platform: compatApp?.platform ?? "")
        restoring = false
        publish(nil)
    }

    /// Whether `error` is the home refusing this build (426 `client_too_old`, below its
    /// client floor): then Update this app shows.
    private func refusedAsTooOld(_ error: Error) -> Bool {
        guard case .status(426, _, _)? = error as? APIError, let current else { return false }
        block(.updateApp, current, version: nil)
        return true
    }

    /// Asks the home in use again, after it or the app was updated (the pages' Try again).
    public func recheckCompat() {
        guard let current else { return }
        compatBlock = nil
        use(current)
    }
    /// Ask a home picked from a list how it signs in (off in tests without a network).
    private let asksHomes: Bool
    private var connectTask: Task<Void, Never>?
    /// The cloud's URL session (a stub in tests; else one that keeps nothing).
    private let cloudSession: URLSession?
    /// The homes' URL session (a stub in tests).
    private let homeSession: URLSession

    /// The time restoring waits on after a Retry-After (a fake one in tests).
    private let clock: ConnectClock

    public init(app: String, defaults: UserDefaults = .standard, probe: HomeProbe = HomeProbe(), asksHomes: Bool = true,
                homeSession: URLSession = PinnedTrust.session, cloudSession: URLSession? = nil, clock: ConnectClock = .system,
                discovery: (any HomeDiscovering)? = nil, capabilities: CapabilitiesStore? = nil, parental: Bool = false,
                compat: CompatApp? = nil) {
        self.app = app
        compatApp = compat
        usesParental = parental
        self.capabilities = capabilities ?? CapabilitiesStore()
        self.discovery = discovery ?? BonjourDiscovery.forThisApp()
        self.clock = clock
        self.defaults = defaults
        self.probe = probe
        self.asksHomes = asksHomes
        self.homeSession = homeSession
        self.cloudSession = cloudSession
        SavedCloudHomes.pinAll(in: defaults) // the homes reached by LAN address (story 50.15 §3)
        cloud = CloudClient(base: CloudAddress.current(defaults), session: cloudSession)
        #if DEBUG
        // UI tests: start with no homes
        if CommandLine.arguments.contains("-maktaba-session-reset") {
            defaults.removeObject(forKey: "homes")
            defaults.removeObject(forKey: "home")
            // and no parental limit kept from an earlier test's sign-in (Watch a broadcast
            // reads it with no home signed in); a test sets one with `-parental.limited.device YES`
            for key in defaults.dictionaryRepresentation().keys where key.hasPrefix("parental.limited.") {
                defaults.removeObject(forKey: key)
            }
            UITestSecrets.reset()
        }
        #endif
        // each home's own CA, pinned when the person confirmed its code (story 35.17)
        HomeTrust.shared.load(defaults)
        let saved = Self.decodeHomes(defaults.data(forKey: "homes"), defaults: defaults)
        // story 35.17: a home saved at an http:// address moves to https:// on the same host and
        // port, its kept sign-in with it; its CA is asked about on the next contact
        homes = Self.secured(saved) { TokenStore(app: app, home: $0) }
        if homes != saved {
            save()
            if let last = defaults.url(forKey: "home") { defaults.set(Home.secure(last), forKey: "home") }
        }
        HomeTrust.shared.ask = { [weak self] contact, changed in
            guard let self else { return false }
            return await self.askTrust(contact, changed: changed)
        }
        // asked at each of its addresses, not only the saved one: a home whose name on the
        // network changed answers at another
        if let last = defaults.url(forKey: "home"), let h = homes.first(where: { $0.url == last }) {
            open(h)
        }
    }

    /// Picks a home: its client, and signed in at once when the Keychain still has tokens.
    public func use(_ home: Home) {
        use(home, ask: asksHomes)
    }

    /// `quietCloud`: with no tokens here (or none that still work), sign in through Maktaba
    /// Cloud without asking when the cloud vouches for this address (`cloudServer(for:)`).
    /// `checked`: the home's compatibility was just decided from its answer (`allowed`: carry
    /// on), so it is not asked again.
    private func use(_ home: Home, ask: Bool, quietCloud: Bool = true, checked: Bool = false, allowed: Bool = true) {
        let home = remember(home)
        if !checked { compatBlock = nil }
        current = home
        defaults.set(home.url, forKey: "home")
        // another home's answer is not this one's
        capabilities.reset()
        parentalReset(forget: false)
        let tokens = TokenStore(app: app, home: home.url)
        client = APIClient(home: home.url, tokens: tokens, session: homeSession)
        phase = .signingIn
        signInMethods = nil
        restoreProblem = nil
        firstAnswer = nil
        // checked at once: no sign-in form flashes while it is
        restoring = allowed && tokens.access != nil
        attempt = 1
        publish(restoring ? .reconnecting(name: home.name) : nil)
        let signIn = { [weak self] in
            guard let self else { return }
            if tokens.access != nil {
                Task { await self.restore(thenCloud: quietCloud) }
            } else if quietCloud {
                Task { await self.signInQuietlyThroughCloud() }
            }
        }
        if !allowed {
            // the page shows instead: no sign-in is tried
        } else if compatApp != nil, !checked {
            // story 58.01: the home's level decides before its kept sign-in is used; a home
            // that does not answer is not decided here (the restore says why it failed)
            let client = self.client
            Task {
                let answer = await self.answer(at: home.url, of: home.homeID)
                guard self.client === client else { return }
                if case let .success(r) = answer, !self.admit(home, r) { return }
                signIn()
            }
        } else {
            signIn()
        }
        if ask {
            // how it signs in, and its id when the list did not say
            let asking = Task {
                guard case let .success(r) = await self.answer(at: home.url, of: home.homeID), current?.url == r.url else { return }
                signInMethods = r.signIn
                if current?.homeID == nil, let id = r.id { update(home.url) { $0.homeID = id } }
            }
            if home.homeID != nil, home.url.scheme == "https", probe.trust.pinned(home.url).isEmpty { firstAnswer = asking }
        }
    }

    /// Picks a known home: at its address, or the first of its others where the same home
    /// answers (the entry moves there), each step in `progress`.
    public func open(_ home: Home) {
        connectTask?.cancel()
        // connecting from now, not from when the task first runs: the last home reopened at
        // launch keeps Watch a broadcast closed (`GuestGate`) before a link can come in
        connects += 1
        connectTask = Task {
            defer { connects -= 1 }
            await reconnect(home)
        }
    }

    /// `home`'s addresses (`first` before them: where it was just announced), asked in order.
    @discardableResult
    func reconnect(_ home: Home, first: URL? = nil) async -> ReachFailure? {
        var candidates: [URL] = []
        for u in [first, home.url].compactMap(\.self) + (home.addresses ?? []) where !candidates.contains(u) { candidates.append(u) }
        attempt = 1
        lastConnect = (candidates, home.name, home.homeID, home.url)
        return await reachAndUse(candidates, name: home.name, homeID: home.homeID, saved: home.url)
    }

    /// Browses for homes while the app is in front (`SessionGate` calls it as the app comes
    /// and goes): afresh each time it comes back, stopped in the background.
    public func discover(_ front: Bool) {
        if front {
            discovering = true
            discovery.start { [weak self] in self?.heard($0) }
        } else {
            discovering = false
            discovery.stop()
            nearby = []
        }
    }

    /// The homes announced now. The saved homes are matched to them by id: an address a
    /// saved home is announced at is kept among its others; a saved home that did not answer
    /// (its connect failed, or is waiting on the network; its saved sign-in could not be
    /// checked) is asked where it is announced, and its entry moves there when it answers.
    /// A home that answers where it is is not moved: its tokens are that address's.
    private func heard(_ found: [HomeBrowser.Found]) {
        nearby = found
        learn(found)
        if let l = looking, let home = homes.first(where: { $0.url == l.saved }),
           let at = announced(l.homeID, in: found, besides: l.tried) {
            looking = nil
            ask(home, at: at)
        } else if !connecting, connectProblem != nil, let last = lastConnect, let saved = last.saved,
                  let home = homes.first(where: { $0.url == saved }), let at = announced(last.homeID, in: found, besides: last.candidates) {
            ask(home, at: at)
        } else if restoreProblem != nil, let home = current,
                  let at = announced(home.homeID, in: found, besides: [home.url]) {
            ask(home, at: at)
        }
    }

    private func ask(_ home: Home, at url: URL) {
        connectTask?.cancel()
        connectTask = Task { await reconnect(home, first: url) }
    }

    /// Where the home with `homeID` is announced, other than `besides`.
    private func announced(_ homeID: String?, in found: [HomeBrowser.Found], besides: [URL]) -> URL? {
        Self.announced(homeID, in: found, besides: besides)
    }

    /// Where a saved home is announced, other than `besides`: the one with its `homeID`. A home
    /// saved without one (added at an address that never answered, so it never said who it
    /// is) is the only home on this network, when there is exactly one; with two or more, which
    /// one it is cannot be told, and none is picked. Only an address changes: tokens are kept
    /// per address, so the home found there is signed in to afresh.
    nonisolated static func announced(_ homeID: String?, in found: [HomeBrowser.Found], besides: [URL]) -> URL? {
        guard let homeID else { return found.count == 1 && !besides.contains(found[0].url) ? found[0].url : nil }
        return found.first { $0.homeID?.lowercased() == homeID.lowercased() && !besides.contains($0.url) }?.url
    }

    /// Saved homes announced at an address they do not list: kept among their others (asked
    /// at the next launch when their own does not answer).
    private func learn(_ found: [HomeBrowser.Found]) {
        var changed = false
        for f in found {
            guard let id = f.homeID?.lowercased() else { continue }
            for i in homes.indices where homes[i].homeID?.lowercased() == id && homes[i].url != f.url
                && !(homes[i].addresses ?? []).contains(f.url) {
                homes[i].addresses = (homes[i].addresses ?? []) + [f.url]
                if current?.url == homes[i].url { current = homes[i] }
                changed = true
            }
        }
        if changed { save() }
    }

    /// Tries `candidates` in order and uses the first that is a Maktaba home (the one
    /// `homeID` names, when given). nil: connected; else why not (also in `connectProblem`).
    @discardableResult
    public func connect(to candidates: [URL], name: String? = nil, homeID: String? = nil) async -> ReachFailure? {
        attempt = 1
        lastConnect = (candidates, name, homeID, nil)
        Log.session.info("connect: \(candidates.count, privacy: .public) address(es) to try")
        return await reachAndUse(candidates, name: name, homeID: homeID, saved: nil)
    }

    /// Asks the last addresses again (the progress's Retry after a failed connect): the same
    /// steps, the attempt one more.
    @discardableResult
    public func retryConnect() async -> ReachFailure? {
        guard let last = lastConnect else { return nil }
        attempt += 1
        return await reachAndUse(last.candidates, name: last.name, homeID: last.homeID, saved: last.saved)
    }

    /// Publishes looking, each address tried, and found (or why not), then uses the home
    /// (`saved`'s entry, moved to the address that answered).
    private func reachAndUse(_ candidates: [URL], name: String?, homeID: String?, saved: URL?) async -> ReachFailure? {
        connects += 1
        connectProblem = nil
        looking = nil
        defer { connects -= 1 }
        // a saved home that does not answer is looked for on the network, while the app browses
        let lookable = saved.flatMap { u in homes.first { $0.url == u } }
        switch await reach(candidates, expectedID: homeID, sayFailure: !(discovering && lookable != nil)) {
        case let .success(r):
            publish(.found(name: r.name ?? name ?? r.url.host() ?? r.url.progressAddress))
            var others: [URL] = []
            for u in r.addresses + candidates where u != r.url && !others.contains(u) { others.append(u) }
            let fallback = r.url.host() ?? r.url.absoluteString
            if let saved, saved != r.url { move(saved, to: r.url) }
            var found = Home(url: r.url, name: r.name ?? name ?? fallback, homeID: r.id ?? homeID,
                             addresses: others.isEmpty ? nil : others)
            found.admin = homes.first { $0.url == r.url }?.admin
            // the home just answered: its level decides here, with no second request
            let allowed = admit(found, r)
            use(found, ask: false, checked: true, allowed: allowed)
            sameHome = client
            signInMethods = r.signIn
            return nil
        case let .failure(f):
            if let home = lookable, discovering, !Task.isCancelled {
                if let at = announced(homeID, in: nearby, besides: candidates) { return await reconnect(home, first: at) }
                return await lookNearby(home, homeID: homeID, tried: candidates, failure: f)
            }
            if !Task.isCancelled { connectProblem = f }
            return f
        }
    }

    /// None of a saved home's addresses answered: "Looking for your home on this network…"
    /// until it is announced (`heard` asks it there) or `lookFor` passes (then why, and Retry).
    private func lookNearby(_ home: Home, homeID: String?, tried: [URL], failure: ReachFailure) async -> ReachFailure? {
        let id = UUID()
        looking = (id, homeID, home.url, tried)
        publish(.lookingNearby)
        try? await clock.sleep(Self.lookFor)
        // found and asked where it is announced, or something else began
        guard looking?.id == id else { return nil }
        looking = nil
        guard !Task.isCancelled else { return failure }
        sayFailure(failure, tried)
        connectProblem = failure
        return failure
    }

    /// `probe.reach`, publishing each step (story 48.37): looking, then each address with
    /// its place, then (on failure) why, with every address tried.
    private func reach(_ candidates: [URL], expectedID: String?, sayFailure say: Bool = true) async -> Result<ReachedHome, ReachFailure> {
        publish(.finding)
        let result = await probe.reach(candidates, expectedID: expectedID) { [weak self] url, i, n in
            await self?.publish(.trying(address: url.progressAddress, index: i, count: n))
        }
        if case let .failure(f) = result, !Task.isCancelled, say { sayFailure(f, candidates) }
        return result
    }

    private func sayFailure(_ f: ReachFailure, _ tried: [URL]) {
        publish(.failed(reason: ConnectProgress.failure(f), tried: tried.map(\.progressAddress)))
        progressFromConnect = true
    }

    /// The progress now (nil: nothing to show), heard by `progressObserver`.
    private func publish(_ step: ConnectProgress.Step?) {
        let next = step.map { ConnectProgress($0, attempt: attempt) }
        // the same step again (restoring right after picking the home) is no transition
        guard next != progress else { return }
        progressFromConnect = false
        progress = next
        progressObserver?(progress)
    }

    /// A connect link opened from outside the app, waiting for the person to say yes
    /// (`confirmLink`) or no (`dismissLink`). Nothing is fetched or switched before that.
    public private(set) var pendingLink: ConnectLink?

    /// A home's connect link (`maktaba://connect?…`) opened from outside the app (another
    /// app, a web page, the camera): kept for the person to confirm first, since anyone can
    /// make one. false: not a connect link.
    @discardableResult
    public func open(_ url: URL) -> Bool {
        guard let link = ConnectLink(url) else { return false }
        pendingLink = link
        return true
    }

    /// The person said yes to the link opened from outside.
    public func confirmLink() {
        guard let link = pendingLink else { return }
        pendingLink = nil
        open(link)
    }

    public func dismissLink() {
        pendingLink = nil
    }

    /// A connect link the person gave in the app (scanned or pasted in the home picker):
    /// adds or picks the home. Only the public `/api/discovery/home` is asked at each address;
    /// no token goes anywhere, and a new address is signed in to afresh.
    public func open(_ link: ConnectLink) {
        // already there
        if let id = link.homeID, current?.homeID == id, phase != .choosingHome { return }
        connectTask?.cancel()
        connectTask = Task { await connect(to: link.urls, name: link.name, homeID: link.homeID) }
    }

    /// Gives a home the person's own name (empty: back to the home's).
    public func rename(_ home: Home, to name: String) {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        update(home.url) { h in
            if name.isEmpty {
                h.name = h.url.host() ?? h.url.absoluteString
                h.renamed = nil
            } else {
                h.name = name
                h.renamed = true
            }
        }
    }

    public func forget(_ home: Home) {
        // its old addresses may still hold the tokens they issued (`move`)
        for u in [home.url] + (home.addresses ?? []) { TokenStore(app: app, home: u).clear() }
        homes.removeAll { $0.url == home.url }
        save()
        if current?.url == home.url { switchHome() }
    }

    public func switchHome() {
        compatBlock = nil
        connectTask?.cancel()
        looking = nil
        publish(nil)
        current = nil
        client = nil
        signInMethods = nil
        restoreProblem = nil
        restoring = false
        phase = .choosingHome
        capabilities.reset()
        parentalReset(forget: false)
        defaults.removeObject(forKey: "home")
    }

    public func signIn(username: String, password: String) async throws {
        guard let client else { return }
        // a second try after a failed one is the next attempt
        if progress?.isWorking == false { attempt += 1 }
        restoreProblem = nil
        publish(.signingIn(home: current?.name ?? client.home.progressAddress))
        do {
            do {
                try await stillTheHome(client)
                _ = try await client.signIn(username: username, password: password)
            } catch {
                // the home's code confirmed now: signed in after all
                guard try await homeConfirmed(client, after: error) else { throw error }
                _ = try await client.signIn(username: username, password: password)
            }
            let me = try await client.whoami()
            guard self.client === client else { throw CancellationError() }
            signedIn(me)
        } catch {
            guard self.client === client else { throw error }
            if Log.isCancellation(error) {
                publish(nil)
            } else if refusedAsTooOld(error) {
                // Update this app shows
            } else if case .status(401, _, _)? = error as? APIError {
                publish(.failed(reason: .wrongPassword, tried: []))
            } else if let f = error as? ReachFailure {
                publish(.failed(reason: ConnectProgress.failure(f), tried: [client.home.progressAddress]))
            } else {
                publish(.failed(reason: ConnectProgress.failure(HomeFailure(error)), tried: [client.home.progressAddress]))
            }
            throw error
        }
    }

    /// Which home answers at `url`, saved as the home `id`. Asking pins its CA there when the
    /// person confirmed it (now, or at another address): when it is another home's, what was
    /// pinned before is put back and the address is remembered (`stillTheHome`). A home whose CA
    /// was pinned already and says another id is itself, set up again, unless the id is another
    /// saved home's: that one's CA has no place here either.
    private func answer(at url: URL, of id: String?) async -> Result<ReachedHome, ReachFailure> {
        let before = probe.trust.pinned(url)
        let answer = await probe.check(url)
        guard case let .success(r) = answer else { return answer }
        if let id, let its = r.id, its.lowercased() != id.lowercased() {
            let known = homes.filter { $0.url != url && $0.homeID?.lowercased() == its.lowercased() }
            guard otherHomeAt.contains(url) || probe.trust.pinned(url) != before || !known.isEmpty else { return answer }
            let theirs = known.flatMap { probe.trust.pinned($0.url) }
            probe.trust.putBack(url, before.filter { !theirs.contains($0) })
            otherHomeAt.insert(url)
            return .failure(.otherHome)
        }
        otherHomeAt.remove(url)
        if id != nil, r.id != nil, client?.home == url { sameHome = client }
        return answer
    }

    /// Asked before a password, a pairing or a saved sign-in goes to `client`'s address: where
    /// another home answered, which one does now (the pin put back is not enough: the
    /// connection that home answered on can still be open, and is not checked again); where a CA
    /// is trusted, once whose it is.
    func stillTheHome(_ client: APIClient) async throws {
        await firstAnswer?.value
        guard self.client === client else { throw CancellationError() }
        let suspect = otherHomeAt.contains(client.home)
        guard suspect || current?.homeID != nil && sameHome !== client && !probe.trust.pinned(client.home).isEmpty else { return }
        let answer = await self.answer(at: client.home, of: current?.homeID)
        guard self.client === client else { throw CancellationError() }
        guard case let .failure(f) = answer else { return }
        switch f {
        case .otherHome, .needsHTTPS, .untrusted: throw f
        // off, or busy as it starts: the sign-in itself says so
        case .unreachable, .notAHome: if suspect { throw f }
        }
    }

    /// Whether `client`'s home is worth asking again after `error`: a home whose CA is not
    /// pinned yet (one added before HTTPS, or updated to it while the sign-in screen showed), or
    /// whose CA changed, is asked about by the probe, and the person confirmed its code. false:
    /// the error was about something else. Throws why the home is not trusted (`needsHTTPS`,
    /// `untrusted`), or that another home answers at its address (`otherHome`).
    func homeConfirmed(_ client: APIClient, after error: Error) async throws -> Bool {
        guard case APIError.transport = error, client.home.scheme == "https",
              probe.trust.wasRefused(client.home) || probe.trust.pinned(client.home).isEmpty,
              !(client.home.host().map(Home.isLoopback) ?? true) else { return false }
        let answer = await self.answer(at: client.home, of: current?.homeID)
        guard self.client === client else { throw CancellationError() }
        switch answer {
        case let .success(r):
            if let id = r.id, let mine = current?.homeID, id.lowercased() != mine.lowercased() { throw ReachFailure.otherHome }
            return true
        case let .failure(f) where f == .needsHTTPS || f == .untrusted || f == .otherHome: throw f
        case .failure: return false
        }
    }

    /// The sign-in by code on the home in use (nil: none is), which asks about the home's code
    /// as the one by password does. `label`: this device's name.
    public func codeSignIn(label: String, attempt: Int = 1, clock: ConnectClock = .system) -> CodeSignIn? {
        guard let client else { return nil }
        return CodeSignIn(client: client, label: label, homeName: current?.name ?? "", attempt: attempt, clock: clock,
                          check: { [weak self] in try await self?.stillTheHome(client) },
                          confirmed: { [weak self] in try await self?.homeConfirmed(client, after: $0) ?? false }) { [weak self] in
            guard let self, self.client === client else { throw CancellationError() }
            try await signedInByCode()
        }
    }

    /// This device was signed in some other way (its code, approved on another device):
    /// who is it now.
    public func signedInByCode() async throws {
        guard let client else { return }
        let me = try await client.whoami()
        // the person moved on to another home meanwhile
        guard self.client === client else { throw CancellationError() }
        signedIn(me)
    }

    public func signOut() {
        if let current { TokenStore(app: app, home: current.url).clear() }
        approvingSignIn = false
        restoreProblem = nil
        publish(nil)
        phase = .signingIn
        capabilities.reset()
        parentalReset(forget: true)
    }

    /// A screen saw `APIError.signedOut`: back to signing in (through the cloud at once when
    /// it vouches for this address and the person is signed in to it).
    public func signedOut() {
        approvingSignIn = false
        restoreProblem = nil
        publish(nil)
        phase = .signingIn
        capabilities.reset()
        parentalReset(forget: true)
        Task { await signInQuietlyThroughCloud() }
    }

    /// Checks the saved sign-in again (the sign-in screen's Try again after `restoreProblem`).
    public func retryRestore() async {
        attempt += 1
        await restore()
    }

    /// Signed in with the saved tokens, when the home still takes them. A home that does
    /// not answer leaves the tokens and says so (`restoreProblem`): the person is not
    /// signed out because the home was off for a moment. `thenCloud`: tokens the home no
    /// longer takes are followed by a sign-in through the cloud, when it vouches for the address.
    ///
    /// A home that is busy or still starting (a 503 or 429 with Retry-After) is asked again
    /// by itself when it said, the attempt one more; the wait is published (`homeBusy`) so
    /// the screen counts down to it.
    private func restore(thenCloud: Bool = false) async {
        guard let client else { return }
        restoring = true
        restoreProblem = nil
        defer { if self.client === client { restoring = false } }
        let name = current?.name ?? client.home.progressAddress
        var trustAsked = false
        while true {
            publish(.reconnecting(name: name))
            do {
                try await stillTheHome(client)
                let me = try await client.whoami()
                guard self.client === client else { return }
                signedIn(me)
                return
            } catch let why as ReachFailure {
                return restoreStopped(why, client)
            } catch {
                guard self.client === client else { return }
                Log.failure("restore sign-in", error, logger: Log.session)
                // signed out: the client cleared the tokens, the sign-in screen it is (or the cloud's)
                if case APIError.signedOut = error {
                    publish(nil)
                    if thenCloud { await signInQuietlyThroughCloud() }
                    return
                }
                guard !Log.isCancellation(error) else { return publish(nil) }
                if refusedAsTooOld(error) { return }
                // story 35.17: a home whose CA is not pinned yet (one added before HTTPS, or
                // whose CA changed) is asked about once, by the probe, then tried again
                if !trustAsked {
                    do {
                        if try await homeConfirmed(client, after: error) {
                            trustAsked = true
                            continue
                        }
                    } catch {
                        if let why = error as? ReachFailure { restoreStopped(why, client) }
                        return
                    }
                    guard self.client === client else { return }
                }
                let f = HomeFailure(error)
                if case let .busy(after?) = f.kind {
                    publish(.homeBusy(retryAt: clock.now().addingTimeInterval(TimeInterval(after))))
                    do { try await clock.sleep(.seconds(after)) } catch { return }
                    guard self.client === client, phase == .signingIn else { return }
                    attempt += 1
                    continue
                }
                if f.kind == .signedOut { return publish(nil) }
                restoreProblem = f
                publish(.failed(reason: ConnectProgress.failure(f), tried: [client.home.progressAddress]))
                return
            }
        }
    }

    /// The saved sign-in stays, not sent to the home that answered: the sign-in screen says why.
    private func restoreStopped(_ why: ReachFailure, _ client: APIClient) {
        guard self.client === client else { return }
        restoreProblem = HomeFailure(kind: .unreachable)
        publish(.failed(reason: ConnectProgress.failure(why), tried: [client.home.progressAddress]))
    }

    // MARK: Maktaba Cloud (story 42.7)

    /// The cloud's API address in use.
    public var cloudAddress: URL { cloud.base }

    /// Sets the cloud's API address (empty: the standard one) and signs out of the cloud
    /// (its token belongs to the address that issued it). false: not an address.
    @discardableResult
    public func setCloudAddress(_ text: String) -> Bool {
        guard CloudAddress.set(text, in: defaults) else { return false }
        let base = CloudAddress.current(defaults)
        guard base != cloud.base else { return true }
        cloudSignOut()
        cloud = CloudClient(base: base, session: cloudSession)
        return true
    }

    /// Signs in to Maktaba Cloud and lists the homes the account reaches.
    public func cloudSignIn(email: String, password: String) async throws {
        let client = cloud
        let user: CloudUser
        do {
            user = try await client.signIn(email: email.trimmingCharacters(in: .whitespacesAndNewlines), password: password)
        } catch let e as CloudError where e.isOutage {
            // story 50.13: the cloud can't be reached; this account's saved list, if there is one
            guard client === cloud, let saved = SavedCloudHomes.load(email: email, from: defaults) else { throw e }
            cloudUser = CloudUser(id: saved.user.id, email: saved.user.email)
            cloudHomes = saved.homes
            cloudHomesSavedAt = saved.savedAt
            cloudOffline = true
            return
        }
        guard client === cloud else { return }
        cloudUser = user
        cloudHomes = []
        cloudHomesSavedAt = nil
        cloudOffline = false
        try await loadCloudHomes()
    }

    /// Asks the cloud for its homes again, and keeps the answer (story 50.13). Not signed in
    /// any more: signed out here too. The cloud unreachable: the saved list, marked with its
    /// time.
    public func loadCloudHomes() async throws {
        do {
            let list = try await cloud.homes()
            cloudHomes = list
            cloudHomesSavedAt = nil
            cloudOffline = false
            if let user = cloudUser { SavedCloudHomes.save(list, for: user, in: defaults) }
        } catch CloudError.signedOut {
            cloudSignOut()
            throw CloudError.signedOut
        } catch let e as CloudError where e.isOutage {
            guard let user = cloudUser, let saved = SavedCloudHomes.load(email: user.email, from: defaults) else { throw e }
            cloudHomes = saved.homes
            cloudHomesSavedAt = saved.savedAt
        }
    }

    /// Forgets the cloud's token (every home's own sign-in stays). `forgetSaved`: the person
    /// signed out, so the saved home list goes too (story 50.13); a sign-in that ended keeps it.
    public func cloudSignOut(forgetSaved: Bool = false) {
        let client = cloud
        Task { await client.signOut() }
        cloudUser = nil
        cloudHomes = []
        cloudHomesSavedAt = nil
        cloudOffline = false
        if forgetSaved { SavedCloudHomes.forgetAll(in: defaults) }
    }

    /// Picks a home from the cloud's list and signs in to it with a new assertion: at the
    /// first of the addresses the cloud gives that answers (its direct address, then the
    /// relay). Tokens already kept for that address are used when they still work. Only a
    /// home that linked this account is offered (`canSignIn`); owning one is no account in it.
    public func signIn(through home: CloudHome) async throws {
        guard home.canSignIn else { throw CloudError.notLinked }
        connectTask?.cancel()
        connects += 1
        connectProblem = nil
        defer { connects -= 1 }
        attempt = 1
        let r: ReachedHome
        switch await reach(home.addresses, expectedID: nil) {
        case let .success(x): r = x
        case let .failure(f): throw f
        }
        publish(.found(name: r.name ?? home.name))
        var others: [URL] = []
        for u in r.addresses + home.addresses where u != r.url && !others.contains(u) { others.append(u) }
        use(Home(url: r.url, name: r.name ?? home.name, homeID: r.id, addresses: others.isEmpty ? nil : others,
                 cloudServerID: home.serverID), ask: false, quietCloud: false)
        sameHome = client
        signInMethods = r.signIn
        guard let client else { return }
        if !restoring { publish(.signingIn(home: current?.name ?? home.name)) }
        if TokenStore(app: app, home: r.url).access != nil, let me = try? await client.whoami() {
            signedIn(me)
            return
        }
        // the cloud can't vouch now (story 50.13): the home's own sign-in is showing
        if cloudOffline { throw CloudError.cloudDown }
        try await signInWithAssertion(serverID: home.serverID, client: client)
    }

    /// The cloud's id for the home at `url`, when the cloud itself gives that address for a
    /// home linked to this account. Only such an address is handed an assertion: an address the
    /// home announced (mDNS, `/api/discovery/home`) could be anything claiming to be it.
    func cloudServer(for url: URL) -> String? {
        cloudHomes.first { $0.canSignIn && $0.addresses.contains(url) }?.serverID
    }

    /// Signed in to the cloud, at an address it vouches for, and not signed in here: a new
    /// assertion for this address, without asking. Any failure leaves the sign-in screen, which
    /// says why when who answers there is not this home, or is not trusted.
    private func signInQuietlyThroughCloud() async {
        guard cloudUser != nil, phase == .signingIn, let client, let home = current, home.url == client.home else { return }
        if cloudServer(for: home.url) == nil { try? await loadCloudHomes() }
        guard let serverID = cloudServer(for: home.url), phase == .signingIn, self.client?.home == client.home else { return }
        do {
            try await signInWithAssertion(serverID: serverID, client: client)
        } catch let why as ReachFailure {
            // unless the person is signing in by themselves already
            guard self.client === client, phase == .signingIn, progress == nil else { return }
            publish(.failed(reason: ConnectProgress.failure(why), tried: [client.home.progressAddress]))
        } catch {
            Log.failure("quiet cloud sign-in", error, logger: Log.session)
        }
    }

    /// A new assertion for `serverID`, traded at `client`'s address only for that home's
    /// tokens (kept under that address, as a password sign-in's).
    private func signInWithAssertion(serverID: String, client: APIClient) async throws {
        let a: CloudAssertion
        do {
            a = try await cloud.signInAssertion(serverID: serverID)
        } catch CloudError.signedOut {
            cloudSignOut()
            throw CloudError.signedOut
        } catch let e as CloudError where e.isOutage {
            // story 50.13: no assertion while the cloud is down; the home signs in on its own
            throw CloudError.cloudDown
        }
        // the person moved on to another home meanwhile
        guard self.client?.home == client.home else { return }
        try await stillTheHome(client)
        _ = try await client.signIn(assertion: a.assertion)
        let me = try await client.whoami()
        if self.client?.home == client.home { signedIn(me) }
    }

    private func signedIn(_ me: Me) {
        restoreProblem = nil
        publish(nil)
        named(me.homeName)
        if let url = current?.url, current?.admin != me.user.isAdmin { update(url) { $0.admin = me.user.isAdmin } }
        cloudScope = me.cloudScope
        phase = .signedIn(me.user)
        // what this home has on, asked at once and every 5 minutes (story 51.11)
        if let client {
            capabilities.use(client)
            capabilities.start()
            if usesParental {
                parental.use(client, isAdmin: me.user.isAdmin, key: ParentalStore.key(home: client.home, user: me.user.id))
                let home = client.home, user = me.user.id
                parental.onChange = { [weak self] in self?.parentalChanged?(home, user) }
                parental.start()
                // what the device says about its user's age, then the limit it made
                ageSignal.onApplied = { [weak self] in await self?.parental.refresh() }
                ageSignal.signedIn(client: client, user: me.user.id)
                Task { await ageSignal.sync() }
            }
        }
    }

    /// The parental state goes with the sign-in. `forget`: the sign-in itself ended, so the
    /// next one asks the device's age range afresh.
    private func parentalReset(forget: Bool) {
        parental.reset()
        ageSignal.signedOut(forget: forget)
    }

    /// The app came to the front: the limit and the device's rating limits are read again.
    public func parentalForeground() async {
        guard usesParental, signedIn else { return }
        await parental.refresh()
        await ageSignal.sync()
    }

    /// The current home's name, as the home says it (nil: it did not say, so the name
    /// stays; a name the person gave stays too), kept with the homes this app knows.
    func named(_ name: String?) {
        guard let name, let home = current, home.name != name, home.renamed != true else { return }
        update(home.url) { $0.name = name }
    }

    /// Adds `home` to the list, or merges it into the entry for the same address. Never by
    /// its id alone: an id is what the address says of itself (mDNS, `/api/discovery/home`, a
    /// link), so anyone on the network can claim one. Tokens stay with the exact address they
    /// were issued at; the same id at another address is another entry, signed in afresh.
    /// What the person named stays; a placeholder name gives way to a real one.
    private func remember(_ home: Home) -> Home {
        var entry: Home
        if let i = homes.firstIndex(where: { $0.url == home.url }) {
            entry = homes.remove(at: i)
        } else {
            entry = home
            entry.renamed = nil
        }
        if entry.hasPlaceholderName, !home.name.isEmpty, home.name != home.url.host() { entry.name = home.name }
        if let id = home.homeID { entry.homeID = id }
        if let id = home.cloudServerID { entry.cloudServerID = id }
        if let more = home.addresses { entry.addresses = merged(entry.addresses ?? [], more, without: entry.url) }
        entry.lastUsed = .now
        homes.append(entry)
        save()
        return entry
    }

    /// A saved home answered at another of its addresses (or where it was announced): the
    /// entry moves there, its name and the person's kept, the old address among its others.
    /// Tokens stay with the address that issued them: the new one is signed in to afresh
    /// (its own tokens when it has some), as `remember` never moves them either.
    private func move(_ old: URL, to new: URL) {
        guard let i = homes.firstIndex(where: { $0.url == old }), !homes.contains(where: { $0.url == new }) else { return }
        // the old host was its name until the home said one: the new host is, now
        if homes[i].hasPlaceholderName { homes[i].name = new.host() ?? new.absoluteString }
        homes[i].addresses = merged([old] + (homes[i].addresses ?? []), [], without: new)
        homes[i].url = new
        if current?.url == old { current = homes[i] }
        save()
    }

    private func merged(_ a: [URL], _ b: [URL], without: URL) -> [URL]? {
        var out: [URL] = []
        for u in a + b where u != without && !out.contains(u) { out.append(u) }
        return out.isEmpty ? nil : out
    }

    private func update(_ url: URL, _ change: (inout Home) -> Void) {
        guard let i = homes.firstIndex(where: { $0.url == url }) else { return }
        change(&homes[i])
        if current?.url == url { current = homes[i] }
        save()
    }

    /// `homes` with every address over HTTPS (story 35.17); a moved home's tokens move from
    /// its old address's store (`tokens`) to its new one's.
    nonisolated static func secured(_ homes: [Home], tokens: (URL) -> TokenStore) -> [Home] {
        homes.map { h in
            var m = h
            m.url = Home.secure(h.url)
            m.addresses = h.addresses.map { a in
                var seen = Set<URL>()
                return a.map(Home.secure).filter { seen.insert($0).inserted }
            }
            if m.url != h.url {
                let old = tokens(h.url)
                if let access = old.access, let refresh = old.refresh {
                    let new = tokens(m.url)
                    new.save(AuthTokens(accessToken: access, refreshToken: refresh, user: nil))
                    if let pass = old.recoveryPass { new.saveRecoveryPass(pass) }
                }
                old.clear()
            }
            return m
        }
    }

    // MARK: A home's code (story 35.17)

    /// A home's certificate the person is asked about: its `code` (compared with the home's
    /// Settings → This home), the `address` it was reached at, and whether another CA was trusted
    /// there before (`changed`: the home's identity changed).
    public struct TrustQuestion: Equatable, Sendable {
        public let address: String
        public let code: String
        public let changed: Bool
    }

    /// The question the screens show while a home waits for the person to confirm its code.
    public private(set) var trustQuestion: TrustQuestion?
    /// Who waits for its answer: every request that met the same certificate at that address.
    private var trustAnswers: [CheckedContinuation<Bool, Never>] = []
    private var trustQueue: [(TrustQuestion, [CheckedContinuation<Bool, Never>])] = []

    /// How many requests wait for an answer (the tests').
    var trustWaiters: Int { trustAnswers.count + trustQueue.reduce(0) { $0 + $1.1.count } }

    /// The person's answer to `trustQuestion`: it matches, or Cancel.
    public func answerTrust(_ matches: Bool) {
        let answers = trustAnswers
        trustAnswers = []
        trustQuestion = nil
        for a in answers { a.resume(returning: matches) }
        if !trustQueue.isEmpty { (trustQuestion, trustAnswers) = trustQueue.removeFirst() }
    }

    /// Asks the person (`trustQuestion`), one question at a time, and waits for the answer. The
    /// same question already asked is not asked twice: its answer is everyone's.
    func askTrust(_ contact: HomeTrust.FirstContact, changed: Bool) async -> Bool {
        let q = TrustQuestion(address: contact.url.progressAddress, code: contact.code, changed: changed)
        return await withCheckedContinuation { c in
            if trustQuestion == nil {
                trustQuestion = q
                trustAnswers = [c]
            } else if trustQuestion == q {
                trustAnswers.append(c)
            } else if let i = trustQueue.firstIndex(where: { $0.0 == q }) {
                trustQueue[i].1.append(c)
            } else {
                trustQueue.append((q, [c]))
            }
        }
    }

    private func save() {
        do {
            defaults.set(try JSONEncoder().encode(homes), forKey: "homes")
        } catch {
            // never write nothing over the list
            Log.session.error("saving the homes failed: \(String(describing: error), privacy: .private)")
        }
    }

    /// The saved homes. A list this release cannot read (one from a newer release, a
    /// damaged one) is kept aside under `homes.unreadable` and logged, not lost silently.
    nonisolated static func decodeHomes(_ data: Data?, defaults: UserDefaults = .standard) -> [Home] {
        guard let data else { return [] }
        do {
            return try JSONDecoder().decode([Home].self, from: data)
        } catch {
            Log.session.fault("the saved homes could not be read (\(data.count, privacy: .public) bytes): \(String(describing: error), privacy: .private)")
            defaults.set(data, forKey: "homes.unreadable")
            return []
        }
    }
}
