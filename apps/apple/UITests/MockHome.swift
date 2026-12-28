import Foundation
import Network

/// A home for the UI tests, served by the test runner on 127.0.0.1 (the app on the same
/// simulator reaches it). No real home and no real account is involved.
/// - Connecting and signing in: `/api/discovery/home`, a sign-in code that is approved when
///   the test says so, `/api/auth/me`.
/// - The Remote's screens: made-up queues, updates, processes and running jobs (below).
/// - The Player's screens (Epic 48): every browse and live route answers from
///   `UITests/Fixtures` (`routes.json` maps a method and a path, `{id}` matching one segment,
///   to a file shaped as the Go handler answers). `{{now}}` / `{{now-600}}` in a fixture
///   become RFC 3339 times relative to now, so what is on Live TV straddles the clock.
///   Posters, backdrops and channel logos are a small PNG.
/// - A test holds a route's answers until it says (`hold`, `release`): a latch, not a timer.
/// - The player (story 48.23): a real HLS stream under `/stream/{session}/` made of the 2 s
///   segments in `Fixtures/Stream` (64 × 36 video with AAC sound, en/ar subtitle renditions
///   shaped as the home's since 48.4), repeated for `streamSeconds` so a resume point or the
///   last seconds of a long video can be reached. Progress and closing a session answer 204.
/// - A test changes an answer with `stub` (a status, a body, a delay) and checks what the
///   app asked with `requests` (method, path, query, body) or `seen` ("GET /api/home").
/// - The demo library (story 60.09, `MockHome(demo: "ar")`): the product screenshots' home.
///   Its routes and files are `tests/fixtures/demo-library/routes/<language>/` (generated from
///   `library.json`, bundled as the folder `routes`), an image route's `art` a file of the
///   folder `art`, served as JPEG. They win over everything but a test's stubs, `/api/me` and
///   `/api/auth/me` included; the home's name is the demo's; a route the demo has not
///   (the stream, sessions, the Remote's screens) answers as above. The demo's stream is
///   `Fixtures/Stream/demo-*`: 720p segments of a still of Curiosity: Landing on Mars at 7:00 (public domain, NASA/JPL-Caltech)
///   with a line of English and Arabic subtitles written for the fixture.
final class MockHome: @unchecked Sendable {
    /// One request the app made.
    struct Request: Sendable {
        let method: String
        let path: String
        /// The query string, without "?" ("library=lib-docs&cursor=c2"), or "".
        let query: String
        let body: Data
        /// The request's headers, their names in lower case.
        var headers: [String: String] = [:]

        /// One query parameter's value.
        func value(_ name: String) -> String? {
            URLComponents(string: "/?\(query)")?.queryItems?.first { $0.name == name }?.value
        }
    }

    private struct Answer {
        var status: Int
        var body: Data
        var contentType = "application/json"
        var delay: TimeInterval = 0
        /// More response headers (`Retry-After`).
        var headers: [String: String] = [:]
        /// The rest of a streamed body (`stubStream`), in parts: each sent after the one before
        /// it once the test calls `release`, the connection kept open meanwhile.
        var rest: [Data]?
    }

    private struct Route: Decodable {
        let method: String
        let path: String
        let status: Int
        let file: String?
        /// The demo library's image routes: a file of its `art` folder.
        var art: String?
    }

    /// The demo library's language ("en", "ar"), nil for the usual fixtures.
    let demo: String?
    /// The demo library's routes (`routes/<demo>/routes.json`), empty without `demo`.
    private let demoRoutes: [Route]

    private let listener: NWListener
    private let queue = DispatchQueue(label: "maktaba.uitests.mockhome", attributes: .concurrent)
    private let lock = NSLock()
    private var approved = false
    private var log: [Request] = []
    private var stubs: [String: Answer] = [:]
    /// `METHOD /path`'s answers by its `page` query (`stubPages`).
    private var pages: [String: [String]] = [:]
    /// Latency added to `METHOD /path` after its answer is chosen (`delay`).
    private var delays: [String: TimeInterval] = [:]
    /// `METHOD /path`s whose answers wait for `release` (`hold`).
    private var held: Set<String> = []
    /// The answers waiting for `release`, ready to send.
    private var parked: [(route: String, send: () -> Void)] = []
    private let routes: [Route]
    private let fixtures: Bundle
    private(set) var port: UInt16 = 0
    private var startFailure: Error?
    private var master = "master"
    private var seconds = 3120
    private var goesOn = false
    private var fixedNow: Date?
    /// The demo's last play queue (`demoQueue`).
    private var demoQueueDoc: Data?

    /// What every subtitle file of a stream says, in place of the fixtures'.
    var subtitles: String?
    /// What `/stream/{session}/manifest.m3u8` serves: `master` (the home's shape: the sound
    /// in the video's segments, two subtitle renditions) or `master-two-audio` (English and
    /// Arabic audio renditions besides the subtitles).
    var streamMaster: String {
        get { lock.withLock { master } }
        set { lock.withLock { master = newValue } }
    }

    /// The "now" that fixtures' `{{now…}}` times count from (nil: the real time). The page
    /// snapshots fix it, so a date a page shows (a video added 20 days ago) is the same on
    /// every day the tests run.
    var clock: Date? {
        get { lock.withLock { fixedNow } }
        set { lock.withLock { fixedNow = newValue } }
    }

    /// How long the test stream lasts, in seconds (even).
    var streamSeconds: Int {
        get { lock.withLock { seconds } }
        set { lock.withLock { seconds = newValue } }
    }

    /// The test stream's timestamps go on from segment to segment, as the home's do: every
    /// segment has its own name (`video-<n>.ts`) and nothing starts again. Off, two segments
    /// take turns with a discontinuity every 4 s, and the player's clock can start again with
    /// them after a seek. A test that skips inside the stream wants it on.
    var streamGoesOn: Bool {
        get { lock.withLock { goesOn } }
        set { lock.withLock { goesOn = newValue } }
    }

    static let code = "TEST-2345"

    /// `demo`: the demo library in that language ("en", "ar"); it must be in the bundle.
    init(demo: String? = nil) throws {
        let params = NWParameters.tcp
        params.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        listener = try NWListener(using: params)
        fixtures = Bundle(for: MockHome.self)
        routes = fixtures.url(forResource: "routes", withExtension: "json")
            .flatMap { try? Data(contentsOf: $0) }
            .flatMap { try? JSONDecoder().decode([Route].self, from: $0) } ?? []
        self.demo = demo
        if let demo {
            guard let url = fixtures.url(forResource: "routes", withExtension: "json", subdirectory: "routes/\(demo)") else {
                throw URLError(.fileDoesNotExist, userInfo: [NSLocalizedDescriptionKey:
                    "the demo library's routes/\(demo)/routes.json is not in the test bundle (project.yml's folder references)"])
            }
            demoRoutes = try JSONDecoder().decode([Route].self, from: Data(contentsOf: url))
        } else {
            demoRoutes = []
        }
    }

    /// The demo library's pinned clock (`library.json`'s `clock`): noon UTC, so its dates are
    /// the same day in every zone.
    static var demoClock: Date {
        let url = Bundle(for: MockHome.self).url(forResource: "library", withExtension: "json")
        let json = url.flatMap { try? Data(contentsOf: $0) }
            .flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] }
        return (json?["clock"] as? String).flatMap { ISO8601DateFormatter().date(from: $0) }
            ?? Date(timeIntervalSince1970: 1_781_524_800) // 2026-06-15T12:00:00Z
    }

    /// `date` back to its quarter hour (12:07 → 12:00): a live guide drawn at a real time,
    /// its programmes starting on the grid's lines.
    static func quarterHour(_ date: Date = Date()) -> Date {
        Date(timeIntervalSince1970: (date.timeIntervalSince1970 / 900).rounded(.down) * 900)
    }

    var url: String { "http://127.0.0.1:\(port)" }
    /// Every request so far as "METHOD /path" (no query).
    var seen: [String] { lock.withLock { log.map { "\($0.method) \($0.path)" } } }
    /// Every request so far, in order.
    var requests: [Request] { lock.withLock { log } }

    /// Waits for the listener: 30s, as a loaded CI simulator took over 5s to be ready, and a
    /// listener that fails says why instead of reading as "cannot connect".
    func start() throws {
        let settled = DispatchSemaphore(value: 0)
        listener.stateUpdateHandler = { [weak self] state in
            switch state {
            case .ready: settled.signal()
            case .failed(let error): self?.lock.withLock { self?.startFailure = error }; settled.signal()
            default: break
            }
        }
        listener.newConnectionHandler = { [weak self] c in self?.serve(c) }
        listener.start(queue: queue)
        guard settled.wait(timeout: .now() + 30) == .success else {
            throw URLError(.timedOut, userInfo: [NSLocalizedDescriptionKey: "the mock home was not ready in 30s"])
        }
        if let failure = lock.withLock({ startFailure }) { throw failure }
        guard let p = listener.port?.rawValue else { throw URLError(.cannotConnectToHost) }
        port = p
    }

    /// The person approved the code on another device.
    func approve() { lock.withLock { approved = true } }

    /// From now on, `method path` (exact, no query) answers `status` and `body` (JSON),
    /// after `delay` seconds, with more `headers` (a 503's `Retry-After`). Wins over the fixtures.
    func stub(_ method: String, _ path: String, status: Int = 200, body: String = "", delay: TimeInterval = 0,
              headers: [String: String] = [:]) {
        // a playlist as the home's web port types it (AVPlayer reads it by its type)
        let type = path.hasSuffix(".m3u8") ? "application/vnd.apple.mpegurl" : "application/json"
        lock.withLock { stubs["\(method) \(path)"] = Answer(status: status, body: Data(body.utf8), contentType: type, delay: delay, headers: headers) }
    }

    /// From now on, `method path` answers a Server-Sent Events stream (AI mode, story 49.14):
    /// `first` at once, then each part of `then` at each `release` (a latch: "the sources show
    /// before the sentences" never races a timer). With no `then`, the whole stream at once.
    func stubStream(_ method: String, _ path: String, first: String, then: [String] = []) {
        lock.withLock {
            stubs["\(method) \(path)"] = Answer(status: 200, body: Data(first.utf8), contentType: "text/event-stream",
                                               rest: then.isEmpty ? nil : then.map { Data($0.utf8) })
        }
    }

    /// From now on, `GET /api/capabilities` (story 51.09) answers with the features in `off`
    /// off (`live_tv`, `semantic_search` …), as it answers a viewer, or with the admin block
    /// (`admin`). A feature that is off also answers its routes' 409 `component_off`
    /// (Live TV's `/api/channels/now` and guide), as the home does.
    func capabilities(off: Set<String>, admin: Bool) {
        stub("GET", "/api/capabilities", body: Self.capabilities(off: off, admin: admin), headers: ["ETag": #""c-ui-1""#])
        if off.contains("live_tv") {
            let problem = #"{"type":"https://maktaba.tv/problems/component-off","title":"This feature is off","status":409,"code":"component_off","component":"livetv","feature":"live_tv"}"#
            for path in ["/api/channels/now", "/api/channels/guide"] { stub("GET", path, status: 409, body: problem) }
        }
    }

    /// From now on the home has Epic 57's routes and the signed-in account is as `limit`
    /// says (`GET /api/me/parental`: `{"restricted":true,"max_tier":9,"version":1}`), looks
    /// after `children` (`GET /api/parental/children`'s rows) and has `time` to watch
    /// (`GET /api/me/parental/time`). The fixtures' own home has none of these routes (404),
    /// so every other test's Player is unlimited.
    func parental(_ limit: String, children: String = "[]", time: String? = nil) {
        stub("GET", "/api/me/parental", body: limit)
        stub("GET", "/api/parental/children", body: #"{"children":\#(children)}"#)
        stub("GET", "/api/parental/requests", body: #"{"requests":[]}"#)
        stub("GET", "/api/me/parental-pin", body: #"{"set":false}"#)
        stub("GET", "/api/me/parental/guardians", body: #"{"guardians":[]}"#)
        stub("GET", "/api/me/parental/time", body: time ?? #"{"allowed":true,"limited":false,"remaining_seconds":null,"slot_ends_at":null,"next_allowed_at":null,"now":"\#(Self.time(0))"}"#)
    }

    static let features = ["live_tv", "transcripts", "subtitles", "semantic_search", "chapters", "youtube", "plex",
                           "remote_access", "recommendations"]

    static func capabilities(off: Set<String>, admin: Bool) -> String {
        let features = Self.features.map { #""\#($0)":"\#(off.contains($0) ? "off" : "on")""# }.joined(separator: ",")
        var body = #"{"etag":"c-ui-1","features":{\#(features)}"#
        if admin {
            let parts = Self.features.filter(off.contains).map { #""\#($0)":{"components":["\#($0).part"],"reason":"switched_off"}"# }
            body += #","admin":{"manage_components":true,"off":{\#(parts.joined(separator: ","))}}"#
        }
        return body + "}"
    }

    /// From now on, `method path` answers `bodies[n]` (JSON) to `page=n` (no `page`: 0), and
    /// `{"items":[]}` past the last: a list the app reads page by page. Wins over the fixtures.
    func stubPages(_ method: String, _ path: String, _ bodies: [String]) {
        lock.withLock { pages["\(method) \(path)"] = bodies }
    }

    /// From now on, `method path` (any query) answers as it would anyway, but after `delay`
    /// seconds. Only the timing is kept here: the answer is still chosen per request, so a
    /// query (`cursor=c2`) or a stub still decides what comes back.
    func delay(_ method: String, _ path: String, by delay: TimeInterval) {
        lock.withLock { delays["\(method) \(path)"] = delay }
    }

    /// The latency `delay` added to `method path`, nil when none is kept.
    func delay(of method: String, _ path: String) -> TimeInterval? {
        lock.withLock { delays["\(method) \(path)"] }
    }

    /// From now on, `method path` (any query) is answered only when the test calls `release`:
    /// a latch, so "before the home answers" never races a timer on a slow runner.
    func hold(_ method: String, _ path: String) {
        lock.withLock { _ = held.insert("\(method) \(path)") }
    }

    /// Sends every held answer and stops holding.
    func release() {
        let waiting = lock.withLock {
            held = []
            defer { parked = [] }
            return parked
        }
        waiting.forEach { $0.send() }
    }

    /// Sends `method path`'s held answers and stops holding it; the others stay held.
    func release(_ method: String, _ path: String) {
        let route = "\(method) \(path)"
        let waiting = lock.withLock {
            held.remove(route)
            defer { parked.removeAll { $0.route == route } }
            return parked.filter { $0.route == route }
        }
        waiting.forEach { $0.send() }
    }

    /// Forgets every stub and delay, and lets held answers go.
    func reset() {
        lock.withLock { stubs = [:]; pages = [:]; delays = [:] }
        release()
    }

    /// A fixture's JSON as it is served (times filled in), for a test to compare with.
    func fixture(named name: String) -> String? {
        fixtures.url(forResource: name, withExtension: "json")
            .flatMap { try? Data(contentsOf: $0) }
            .map { Self.fillTimes(String(decoding: $0, as: UTF8.self), now: clock ?? Date()) }
    }

    func stop() {
        release()
        listener.cancel()
    }

    private func serve(_ c: NWConnection) {
        c.start(queue: queue)
        receive(c, Data())
    }

    private func receive(_ c: NWConnection, _ sofar: Data) {
        c.receive(minimumIncompleteLength: 1, maximumLength: 65536) { [weak self] data, _, done, error in
            guard let self else { return }
            var buf = sofar
            if let data { buf.append(data) }
            if let end = buf.range(of: Data("\r\n\r\n".utf8)) {
                let head = String(decoding: buf[..<end.lowerBound], as: UTF8.self)
                let lines = head.components(separatedBy: "\r\n")
                let length = lines.first { $0.lowercased().hasPrefix("content-length:") }
                    .flatMap { Int($0.dropFirst("content-length:".count).trimmingCharacters(in: .whitespaces)) } ?? 0
                if buf.count - end.upperBound >= length || done {
                    let parts = (lines.first ?? "").split(separator: " ")
                    let method = parts.first.map(String.init) ?? ""
                    let target = parts.count > 1 ? parts[1].split(separator: "?", maxSplits: 1).map(String.init) : ["/"]
                    var headers: [String: String] = [:]
                    for line in lines.dropFirst() {
                        guard let colon = line.firstIndex(of: ":") else { continue }
                        headers[line[..<colon].lowercased()] = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
                    }
                    let request = Request(method: method, path: target[0], query: target.count > 1 ? target[1] : "",
                                          body: Data(buf[end.upperBound...].prefix(length)), headers: headers)
                    let a = answer(request)
                    let length = a.body.count + (a.rest ?? []).reduce(0) { $0 + $1.count }
                    var response = Data("HTTP/1.1 \(a.status) \(a.status < 400 ? "OK" : "Error")\r\nContent-Type: \(a.contentType)\r\n\(a.headers.map { "\($0): \($1)\r\n" }.joined())Content-Length: \(length)\r\nConnection: close\r\n\r\n".utf8)
                    response.append(a.body)
                    if let rest = a.rest {
                        // a stream: the head and the first part now, each next part on a `release`
                        c.send(content: response, completion: .contentProcessed { _ in })
                        streamOn(c, rest[...])
                        return
                    }
                    let send = { c.send(content: response, completion: .contentProcessed { _ in c.cancel() }) }
                    let parked = lock.withLock {
                        let route = "\(request.method) \(request.path)"
                        guard held.contains(route) else { return false }
                        self.parked.append((route, send))
                        return true
                    }
                    if parked { return }
                    if a.delay > 0 {
                        queue.asyncAfter(deadline: .now() + a.delay, execute: send)
                    } else {
                        send()
                    }
                    return
                }
            }
            if done || error != nil {
                c.cancel()
                return
            }
            receive(c, buf)
        }
    }

    /// Parks the next part of a stream until `release`; the last one closes the connection.
    private func streamOn(_ c: NWConnection, _ parts: ArraySlice<Data>) {
        guard let part = parts.first else { return }
        let more = { [weak self] in
            let last = parts.count == 1
            c.send(content: part, completion: .contentProcessed { _ in if last { c.cancel() } })
            self?.streamOn(c, parts.dropFirst())
        }
        lock.withLock { parked.append(("", more)) }
    }

    private func answer(_ r: Request) -> Answer {
        let (ok, latency) = lock.withLock {
            log.append(r)
            return (approved, delays["\(r.method) \(r.path)"])
        }
        var a = resolve(r, approved: ok)
        if let latency { a.delay = max(a.delay, latency) }
        return a
    }

    /// What a request gets, before any `delay`: a stub, the connect and Remote routes, an
    /// image, the fixture for this path and query, or 404.
    private func resolve(_ r: Request, approved ok: Bool) -> Answer {
        if var stubbed = lock.withLock({ stubs["\(r.method) \(r.path)"] }) {
            // `{{now}}`, `{{now-600}}` in a stubbed body are times relative to the answer, as in a
            // fixture: a code stubbed to last 25 s had 3 left once a slow launch asked for it
            if stubbed.body.range(of: Data("{{now".utf8)) != nil {
                stubbed.body = Data(Self.fillTimes(String(decoding: stubbed.body, as: UTF8.self)).utf8)
            }
            return stubbed
        }
        if let bodies = lock.withLock({ pages["\(r.method) \(r.path)"] }) {
            let n = r.value("page").flatMap(Int.init) ?? 0
            return Answer(status: 200, body: Data((bodies.indices.contains(n) ? bodies[n] : #"{"items":[]}"#).utf8))
        }
        if let demoed = demoAnswer(r) { return demoed }
        if let fixed = remote(r.method, r.path, approved: ok) {
            return Answer(status: fixed.0, body: Data(fixed.1.utf8))
        }
        if let streamed = stream(r.method, r.path) { return streamed }
        if let edge = guestEdge(r) { return edge }
        if r.method == "GET", Self.isImage(r.path) {
            return Answer(status: 200, body: Self.png, contentType: "image/png")
        }
        // any HLS segment under /stream/: two seconds of the brand's ink (Fixtures/live-segment.ts),
        // so a stubbed playlist really plays; the demo's still for the demo
        if r.method == "GET", r.path.hasPrefix("/stream/"), r.path.hasSuffix(".ts"),
           let seg = resource(demo == nil ? "live-segment" : "demo-picture-0", "ts") {
            return Answer(status: 200, body: seg, contentType: "video/mp2t")
        }
        if let a = fixture(r.method, r.path, query: r.query) { return a }
        return Answer(status: 404, body: Data(#"{"title":"not found","status":404}"#.utf8))
    }

    /// The Player's browse and live routes, from `Fixtures/routes.json`.
    private func fixture(_ method: String, _ path: String, query: String) -> Answer? {
        // the videos' second (last) page (the demo's list has one page)
        if demo == nil, method == "GET", path == "/api/videos", query.contains("cursor=c2") {
            return file("videos-page2").map { Answer(status: 200, body: $0) }
        }
        guard let route = routes.first(where: { $0.method == method && Self.matches($0.path, path) }) else { return nil }
        // under the demo, only what plays and what a TV or a queue keeps: nothing the fixtures
        // say about their own videos (a transcript, a search) shows on a demo screen
        if demo != nil, !Self.demoFallbacks.contains("\(route.method) \(route.path)") {
            return Answer(status: 404, body: Data(#"{"title":"not in the demo library","status":404}"#.utf8))
        }
        guard let name = route.file else { return Answer(status: route.status, body: Data()) }
        return file((name as NSString).deletingPathExtension).map { Answer(status: route.status, body: $0) }
    }

    /// The demo library's answer to `r`, nil when the demo has no such route (or no demo).
    /// Exact paths win over `{id}` patterns (`/api/videos/facets` before `/api/videos/{id}`).
    private func demoAnswer(_ r: Request) -> Answer? {
        guard let demo else { return nil }
        if r.method == "GET", r.path == "/api/discovery/home" {
            return Answer(status: 200, body: Data(#"{"id":"demo-home","name":"\#(demoHomeName)","version":"0.0.0","urls":[],"sign_in":{"password":true,"code":true}}"#.utf8))
        }
        if let queue = demoQueue(r, demo) { return queue }
        let same = demoRoutes.filter { $0.method == r.method }
        guard let route = same.first(where: { $0.path == r.path }) ?? same.first(where: { Self.matches($0.path, r.path) }) else {
            return nil
        }
        if let art = route.art {
            let file = fixtures.url(forResource: (art as NSString).deletingPathExtension,
                                    withExtension: (art as NSString).pathExtension, subdirectory: "art")
            return file.flatMap { try? Data(contentsOf: $0) }.map { Answer(status: route.status, body: $0, contentType: "image/jpeg") }
                ?? Answer(status: 404, body: Data(#"{"title":"no such art","status":404}"#.utf8))
        }
        guard let name = route.file else { return Answer(status: route.status, body: Data()) }
        return demoFile(name, demo).map { Answer(status: route.status, body: Data($0.utf8)) }
    }

    /// A file of the demo library's `routes/<language>/`, its times filled in from the clock.
    private func demoFile(_ name: String, _ language: String) -> String? {
        fixtures.url(forResource: (name as NSString).deletingPathExtension, withExtension: "json",
                     subdirectory: "routes/\(language)")
            .flatMap { try? Data(contentsOf: $0) }
            .map { Self.fillTimes(String(decoding: $0, as: UTF8.self), now: clock ?? Date()) }
    }

    /// The demo's play queue (Epic 56: the TV plays a video through one): made from the demo
    /// video's own JSON on `POST /api/me/play-queues` (a video source: that video; a series:
    /// its episodes), and the same queue for its id, its current item and a reshuffle.
    private func demoQueue(_ r: Request, _ language: String) -> Answer? {
        let path = "/api/me/play-queues"
        guard r.path == path || r.path.hasPrefix(path + "/"), r.path != path + "/current" else { return nil }
        if r.method == "POST", r.path == path {
            let body = (try? JSONSerialization.jsonObject(with: r.body) as? [String: Any]) ?? [:]
            let source = body["source"] as? [String: Any] ?? [:]
            let kind = source["kind"] as? String ?? "video", id = source["id"] as? String ?? ""
            var ids = [id]
            if kind != "video" {
                let eps = demoFile("get-series-\(id)-episodes", language)
                    .flatMap { try? JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any] }
                let seasons = eps?["seasons"] as? [[String: Any]] ?? []
                ids = seasons.flatMap { ($0["episodes"] as? [[String: Any]] ?? []).compactMap { $0["video_id"] as? String } }
            }
            let items: [[String: Any]] = ids.enumerated().compactMap { pos, vid in
                guard let v = demoFile("get-videos-\(vid)", language)
                    .flatMap({ try? JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any] }) else { return nil }
                var item: [String: Any] = ["pos": pos, "origin": "source", "id": vid]
                for k in ["title", "filename", "library_id", "duration_sec"] { item[k] = v[k] }
                // where this person stopped, as the home's queue says it
                let mine = demoFile("get-me-videos-\(vid)", language)
                    .flatMap { try? JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any] }
                for k in ["position_sec", "completed"] { item[k] = mine?[k] }
                return item
            }
            let doc: [String: Any] = ["id": "q-demo", "source": ["kind": kind, "id": id], "shuffle": false, "current_pos": 0,
                                      "version": 1, "source_done": true, "total_estimate": items.count,
                                      "used_at": ISO8601DateFormatter().string(from: clock ?? Date()), "device_id": "demo",
                                      "items": items]
            let data = (try? JSONSerialization.data(withJSONObject: doc)) ?? Data()
            lock.withLock { demoQueueDoc = data }
            return Answer(status: 201, body: data)
        }
        guard let doc = lock.withLock({ demoQueueDoc }) else { return nil }
        return Answer(status: 200, body: doc)
    }

    /// A demo video's JSON (`GET /api/videos/<id>`), nil without a demo or such a video.
    func demoVideo(_ id: String) -> [String: Any]? { demoDocument("get-videos-\(id)") }

    /// The demo's route file `name` (`get-me-videos-v-curiosity`: where Curiosity resumes), as JSON.
    func demoDocument(_ name: String) -> [String: Any]? {
        guard let demo else { return nil }
        return demoFile(name, demo).flatMap { try? JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any] }
    }

    /// The id of the demo's first video in `GET /api/videos` (the first running job's subject).
    var demoFirstVideoID: String? {
        guard let demo, let list = demoFile("get-videos", demo),
              let json = try? JSONSerialization.jsonObject(with: Data(list.utf8)) as? [String: Any] else { return nil }
        return (json["items"] as? [[String: Any]])?.first?["id"] as? String
    }

    /// The demo home's name (`/api/auth/me`'s `home_name`: "Living room", «الجهاز الرئيسي»).
    private var demoHomeName: String {
        guard let demo, let me = demoFile("get-auth-me", demo),
              let json = try? JSONSerialization.jsonObject(with: Data(me.utf8)) as? [String: Any],
              let name = json["home_name"] as? String else { return "Maktaba" }
        return name
    }

    /// The fixture routes the demo library still answers from `Fixtures/` (it has none of its
    /// own): the stream session, the signed-in devices, the TV remote, the play queue's current.
    static let demoFallbacks: Set<String> = [
        "POST /api/stream/sessions", "GET /api/me/sessions", "GET /api/tv/info", "POST /api/tv/remote/tune",
        "POST /api/tv/remote/sessions/{id}/heartbeat", "DELETE /api/tv/remote/sessions/{id}",
        "GET /api/me/play-queues/current", "DELETE /api/search/recent",
        "DELETE /api/recommendations/items/{video_id}", "DELETE /api/recommendations/rows/{reason_kind}",
    ]

    // MARK: the broadcast edge (story 50.27)

    /// The publisher the mock edge publishes, its invite, short code and pairing.
    static let guestPublisher = "ui-pub"
    static let guestInvite = "mkbn1.ui-invite.sig"
    static let guestCode = "MK-UI42"
    static let guestPairCode = "Q7XZ"
    private var guestPairDelivered = false
    private var guestPairTaken = false

    /// The phone sent a pass to the TV's pairing (its next poll gets it).
    func guestPair() { lock.withLock { guestPairDelivered = true } }

    /// The edge's guest API and live playback, as `docs/broadcast-edge.md` describes them:
    /// `/api/v1/redeem` (`guestInvite`, or `guestPublisher` with `guestCode`; `MK-USED` is an
    /// invite used up), `/api/v1/lineup` (two channels; the second's home is offline), `play`
    /// and `beat`, a TV's pairing (`guestPair` delivers), and the channel's HLS under
    /// `/vt-1/<channel>/` (the brand's ink, 2 s segments). Lineup, guide and play want a pass
    /// as a Bearer, as the edge does.
    private func guestEdge(_ r: Request) -> Answer? {
        func json(_ status: Int, _ body: String) -> Answer { Answer(status: status, body: Data(body.utf8)) }
        let body = (try? JSONSerialization.jsonObject(with: r.body) as? [String: Any]) ?? [:]
        let pass = #"{"pass":"mkbg1.ui-pass.sig","publisher":"ui-pub","channels":["ch1","ch2"],"expires_at":"2030-01-01T00:00:00Z","reused":false}"#
        let bearer = r.headers["authorization"]?.hasPrefix("Bearer mkbg1.") == true
        switch (r.method, r.path) {
        case ("POST", "/api/v1/redeem"):
            if body["invite"] as? String == Self.guestInvite { return json(200, pass) }
            if body["publisher"] as? String == Self.guestPublisher {
                if body["code"] as? String == Self.guestCode { return json(200, pass) }
                if body["code"] as? String == "MK-USED" { return json(410, #"{"error":"invite_used"}"#) }
            }
            return json(404, #"{"error":"code_unknown"}"#)
        case ("GET", "/api/v1/lineup"):
            guard bearer else { return json(403, #"{"error":"invite_required"}"#) }
            guard r.value("publisher") == Self.guestPublisher else { return json(400, #"{"error":"bad_request"}"#) }
            return json(200, Self.fillTimes(#"{"publisher":{"id":"ui-pub","name":"Al-Noor"},"channels":[{"id":"ch1","name":"Quran","number":1,"state":"live","now":{"start":"{{now-600}}","end":"{{now+1200}}","title":"Morning recitation","attribution":{"title":"Recitation","by":"Example Reciter","licence":"CC BY 4.0","url":"https://example.org/r"}},"next":{"start":"{{now+1200}}","end":"{{now+3000}}","title":"Tafsir"}},{"id":"ch2","name":"Lectures","number":2,"state":"offline_slate","now":{"start":"{{now-600}}","end":"{{now+1200}}","title":"Seerah"},"next":null}]}"#))
        case ("POST", "/api/v1/play"):
            guard bearer else { return json(403, #"{"error":"invite_required"}"#) }
            let ch = body["channel"] as? String ?? ""
            guard ["ch1", "ch2"].contains(ch) else { return json(404, #"{"error":"channel_unknown"}"#) }
            let state = ch == "ch2" ? "offline_slate" : "live"
            return json(200, #"{"session_id":"s-ui","beat_key":"k-ui","master_url":"\#(url)/vt-1/\#(ch)/master.m3u8","refresh_after":300,"state":"full","channel_state":"\#(state)","neighbours":[]}"#)
        case ("POST", "/api/v1/pair"):
            return json(201, #"{"nonce":"n-ui","poll_key":"pk-ui","code":"\#(Self.guestPairCode)","url":"\#(url)/pair?tv=n-ui","expires_at":"2030-01-01T00:00:00Z","poll":"/api/v1/pair/n-ui"}"#)
        case ("GET", "/api/v1/pair/n-ui"):
            guard r.headers["x-maktaba-pair-key"] == "pk-ui" else { return json(410, #"{"error":"pair_gone"}"#) }
            let ready = lock.withLock { () -> Bool in
                guard guestPairDelivered, !guestPairTaken else { return false }
                guestPairTaken = true
                return true
            }
            if ready {
                return json(200, #"{"publisher":"ui-pub","credential":"mkbg1.ui-tv.sig","kind":"pass","channels":["ch1","ch2"],"expires_at":"2030-01-01T00:00:00Z"}"#)
            }
            // the edge holds a poll up to 25 s; a second here
            var a = Answer(status: 204, body: Data())
            a.delay = 1
            return a
        default:
            break
        }
        if r.method == "POST", Self.matches("/api/v1/play/{session}/beat", r.path) {
            return json(200, #"{"ok":true,"state":"full","refresh_after":300,"channel_state":"live"}"#)
        }
        let playlist = "application/vnd.apple.mpegurl"
        if r.method == "GET", Self.matches("/vt-1/{channel}/master.m3u8", r.path) {
            let text = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-STREAM-INF:BANDWIDTH=80000,RESOLUTION=64x36\nlow/index.m3u8\n"
            return Answer(status: 200, body: Data(text.utf8), contentType: playlist)
        }
        if r.method == "GET", Self.matches("/vt-1/{channel}/low/index.m3u8", r.path) {
            return Answer(status: 200, body: Data(Self.segments("seg", seconds: 600).utf8), contentType: playlist)
        }
        if r.method == "GET", Self.matches("/vt-1/{channel}/low/{file}", r.path), r.path.hasSuffix(".ts"),
           let seg = resource("live-segment", "ts") {
            return Answer(status: 200, body: seg, contentType: "video/mp2t")
        }
        return nil
    }

    /// The test stream, its progress reports and its closing.
    private func stream(_ method: String, _ path: String) -> Answer? {
        if method == "POST", Self.matches("/api/stream/sessions/{id}/progress", path) { return Answer(status: 204, body: Data()) }
        if method == "DELETE", Self.matches("/api/stream/sessions/{id}", path) { return Answer(status: 204, body: Data()) }
        guard method == "GET" || method == "HEAD", Self.matches("/stream/{session}/{file}", path) else { return nil }
        let name = String(path.split(separator: "/").last ?? "")
        let (master, seconds, goesOn) = lock.withLock { (self.master, self.seconds, self.goesOn) }
        let playlist = "application/vnd.apple.mpegurl"
        let base = (name as NSString).deletingPathExtension
        if goesOn, let a = goingOn(base, name, seconds: seconds) { return a }
        switch name {
        // the demo's cases first (a case with no guard above them would take their names)
        case "subs-en.vtt" where subtitles != nil, "subs-ar.vtt" where subtitles != nil:
            return Answer(status: 200, body: Data((subtitles ?? "").utf8), contentType: "text/vtt")
        case "manifest.m3u8" where demo != nil:
            return resource("demo-master", "m3u8").map { Answer(status: 200, body: $0, contentType: playlist) }
        case "video-0.ts" where demo != nil, "video-1.ts" where demo != nil:
            return resource("demo-picture-\(base.suffix(1))", "ts").map { Answer(status: 200, body: $0, contentType: "video/mp2t") }
        case "subs-en.vtt" where demo != nil, "subs-ar.vtt" where demo != nil:
            return resource("demo-\(base)", "vtt").map { Answer(status: 200, body: $0, contentType: "text/vtt") }
        case "subs-en.m3u8" where demo != nil, "subs-ar.m3u8" where demo != nil:
            return Answer(status: 200, body: Data(Self.subtitleSegments(base, seconds: seconds).utf8), contentType: playlist)
        case "manifest.m3u8":
            return resource(master, "m3u8").map { Answer(status: 200, body: $0, contentType: playlist) }
        case "video.m3u8", "picture.m3u8", "audio-en.m3u8", "audio-ar.m3u8":
            return Answer(status: 200, body: Data(Self.segments(base, seconds: seconds).utf8), contentType: playlist)
        case "subs-en.m3u8", "subs-ar.m3u8":
            let text = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:\(seconds)\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:\(seconds).000,\n\(base).vtt\n#EXT-X-ENDLIST\n"
            return Answer(status: 200, body: Data(text.utf8), contentType: playlist)
        default:
            let ext = (name as NSString).pathExtension
            let type = ext == "ts" ? "video/mp2t" : ext == "vtt" ? "text/vtt" : "application/octet-stream"
            return resource(base, ext).map { Answer(status: 200, body: $0, contentType: type) }
        }
    }

    /// The stream whose timestamps go on (`streamGoesOn`): the picture's playlist, its
    /// segments and the subtitles' playlist; nil for the rest, served as ever.
    private func goingOn(_ base: String, _ name: String, seconds: Int) -> Answer? {
        let playlist = "application/vnd.apple.mpegurl"
        if name == "video.m3u8" || name.hasPrefix("subs-") && name.hasSuffix(".m3u8") {
            let subs = name != "video.m3u8"
            let count = subs ? 1 : max(1, seconds / 2), each = subs ? seconds : 2
            var out = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:\(each)\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n"
            for i in 0 ..< count { out += "#EXTINF:\(each).000,\n" + (subs ? "\(base).vtt\n" : "video-\(i).ts\n") }
            return Answer(status: 200, body: Data((out + "#EXT-X-ENDLIST\n").utf8), contentType: playlist)
        }
        guard name.hasPrefix("video-"), name.hasSuffix(".ts"), let n = Int(base.dropFirst("video-".count)),
              let segment = resource("\(demo == nil ? "video" : "demo-picture")-\(n % 2)", "ts") else { return nil }
        // a pair of segments is 4 s
        return Answer(status: 200, body: Self.later(segment, by: n / 2 * 4), contentType: "video/mp2t")
    }

    /// An MPEG-TS segment with every time in it (PCR, PTS, DTS) `seconds` later.
    static func later(_ ts: Data, by seconds: Int) -> Data {
        var b = [UInt8](ts)
        let shift = UInt64(seconds) * 90_000, wrap: UInt64 = 1 << 33
        func stamp(at i: Int) {
            let t = UInt64(b[i] >> 1 & 7) << 30 | UInt64(b[i + 1]) << 22 | UInt64(b[i + 2] >> 1) << 15
                | UInt64(b[i + 3]) << 7 | UInt64(b[i + 4] >> 1)
            let v = (t + shift) % wrap
            b[i] = b[i] & 0xF1 | UInt8(v >> 30 & 7) << 1
            b[i + 1] = UInt8(v >> 22 & 0xFF)
            b[i + 2] = UInt8(v >> 15 & 0x7F) << 1 | 1
            b[i + 3] = UInt8(v >> 7 & 0xFF)
            b[i + 4] = UInt8(v & 0x7F) << 1 | 1
        }
        for p in stride(from: 0, through: b.count - 188, by: 188) where b[p] == 0x47 {
            var payload = p + 4
            if b[p + 3] & 0x20 != 0 {
                let length = Int(b[p + 4])
                if length >= 7, b[p + 5] & 0x10 != 0 {
                    let i = p + 6
                    let t = UInt64(b[i]) << 25 | UInt64(b[i + 1]) << 17 | UInt64(b[i + 2]) << 9 | UInt64(b[i + 3]) << 1 | UInt64(b[i + 4] >> 7)
                    let v = (t + shift) % wrap
                    b[i] = UInt8(v >> 25 & 0xFF)
                    b[i + 1] = UInt8(v >> 17 & 0xFF)
                    b[i + 2] = UInt8(v >> 9 & 0xFF)
                    b[i + 3] = UInt8(v >> 1 & 0xFF)
                    b[i + 4] = b[i + 4] & 0x7F | UInt8(v & 1) << 7
                }
                payload += 1 + length
            }
            // a PES packet starts here, with its times
            guard b[p + 1] & 0x40 != 0, b[p + 3] & 0x10 != 0, payload + 19 <= p + 188,
                  b[payload] == 0, b[payload + 1] == 0, b[payload + 2] == 1, b[payload + 3] >= 0xC0 else { continue }
            if b[payload + 7] & 0x80 != 0 { stamp(at: payload + 9) }
            if b[payload + 7] & 0x40 != 0 { stamp(at: payload + 14) }
        }
        return Data(b)
    }

    /// The demo's subtitle playlist of `seconds`: `<name>.vtt` (its cue lasting the film) for
    /// each of the picture's segments, after the same discontinuities (a subtitle segment
    /// counts its times in its own discontinuity's: one segment for the whole stream lines up
    /// with the first 4 s only, and the player drops the line past them).
    static func subtitleSegments(_ name: String, seconds: Int) -> String {
        var out = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n"
        for i in 0 ..< max(1, seconds / 2) {
            if i > 0, i % 2 == 0 { out += "#EXT-X-DISCONTINUITY\n" }
            out += "#EXTINF:2.000,\n\(name).vtt\n"
        }
        return out + "#EXT-X-ENDLIST\n"
    }

    /// A media playlist of `seconds`: `<prefix>-0.ts` and `<prefix>-1.ts` in turn, each pair
    /// after a discontinuity (their timestamps start again).
    static func segments(_ prefix: String, seconds: Int) -> String {
        var out = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n"
        for i in 0 ..< max(1, seconds / 2) {
            if i > 0, i % 2 == 0 { out += "#EXT-X-DISCONTINUITY\n" }
            out += "#EXTINF:2.000,\n\(prefix)-\(i % 2).ts\n"
        }
        return out + "#EXT-X-ENDLIST\n"
    }

    private func resource(_ name: String, _ ext: String) -> Data? {
        fixtures.url(forResource: name, withExtension: ext).flatMap { try? Data(contentsOf: $0) }
    }

    /// A fixture as served. Under the demo the fixtures answer only what the demo has not (a
    /// stream session and the like, never shown): their times are the real clock's, so a
    /// session's `expires_at` is not already past for the app under the demo's pinned noon.
    private func file(_ name: String) -> Data? {
        guard demo != nil else { return fixture(named: name).map { Data($0.utf8) } }
        return fixtures.url(forResource: name, withExtension: "json")
            .flatMap { try? Data(contentsOf: $0) }
            .map { Data(Self.fillTimes(String(decoding: $0, as: UTF8.self), now: Date()).utf8) }
    }

    /// `/api/videos/{id}/chapters` matches `/api/videos/v1/chapters`.
    private static func matches(_ pattern: String, _ path: String) -> Bool {
        let p = pattern.split(separator: "/", omittingEmptySubsequences: false)
        let s = path.split(separator: "/", omittingEmptySubsequences: false)
        guard p.count == s.count else { return false }
        return zip(p, s).allSatisfy { a, b in (a.hasPrefix("{") && a.hasSuffix("}") && !b.isEmpty) || a == b }
    }

    private static func isImage(_ path: String) -> Bool {
        path.hasPrefix("/api/") && (path.hasSuffix("/poster") || path.hasSuffix("/backdrop") || path.hasSuffix("/logo") || path.hasSuffix("/art"))
    }

    /// `{{now}}`, `{{now-600}}`, `{{now+1800}}`: RFC 3339 times, seconds from now.
    static func fillTimes(_ json: String, now: Date = Date()) -> String {
        let f = ISO8601DateFormatter()
        var out = ""
        var rest = Substring(json)
        while let open = rest.range(of: "{{now") {
            out += rest[..<open.lowerBound]
            guard let close = rest[open.upperBound...].range(of: "}}") else { break }
            let offset = TimeInterval(rest[open.upperBound ..< close.lowerBound].replacingOccurrences(of: "+", with: "")) ?? 0
            out += f.string(from: now.addingTimeInterval(offset))
            rest = rest[close.upperBound...]
        }
        return out + rest
    }

    /// A 32 × 48 poster-shaped PNG in the theme's brass-brown.
    static let png = Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAACAAAAAwCAIAAAD/zu84AAAAMElEQVR42u3NMQ0AAAgDsElBAjf+haGCg6RJ/2a6TkUgEAgEAoFAIBAIBAKBQPApWAeEPC5/X6goAAAAAElFTkSuQmCC")!

    /// The access token the mock hands out: shaped as a JWT good for a day (unsigned), since
    /// the player reads its `exp` before it hands a stream to AVPlayer (`playbackHeaders`).
    static var accessToken: String {
        func b64(_ s: String) -> String {
            Data(s.utf8).base64EncodedString().replacingOccurrences(of: "+", with: "-")
                .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
        }
        let exp = Int(Date().timeIntervalSince1970) + 86400
        return "\(b64(#"{"alg":"none","typ":"JWT"}"#)).\(b64(#"{"sub":"u1","exp":\#(exp)}"#)).uitest"
    }

    /// Connecting, signing in and the Remote's screens.
    private func remote(_ method: String, _ path: String, approved ok: Bool) -> (Int, String)? {
        switch (method, path) {
        case ("GET", "/api/discovery/home"):
            return (200, #"{"id":"ui-home","name":"UI Test Home","version":"0.0.0","urls":[],"sign_in":{"password":true,"code":true}}"#)
        case ("POST", "/api/pairing/device"):
            let exp = ISO8601DateFormatter().string(from: Date().addingTimeInterval(600))
            return (201, #"{"code":"\#(Self.code)","device_code":"dc","expires_at":"\#(exp)","verify_path":"/pair?code=\#(Self.code)","interval":1}"#)
        case ("POST", "/api/pairing/device/token"):
            return ok ? (200, #"{"access_token":"\#(Self.accessToken)","refresh_token":"ui-refresh"}"#) : (202, #"{"status":"pending"}"#)
        case ("GET", "/api/pairing/pending"):
            // no device waiting for an approval: no banner over the screens under test
            return (200, #"{"count":0,"requests":[]}"#)
        case ("POST", "/api/auth/refresh"):
            return (200, #"{"access_token":"\#(Self.accessToken)","refresh_token":"ui-refresh"}"#)
        case ("GET", "/api/auth/me"):
            return (200, #"{"id":"u1","username":"tester","is_admin":true,"home_name":"UI Test Home"}"#)
        case ("GET", "/api/capabilities"):
            // every feature on, as a viewer's answer (a test turns some off: `capabilities`)
            return (200, Self.capabilities(off: [], admin: false))
        case ("GET", "/api/issues"):
            return (200, #"{"groups":[]}"#)
        case ("GET", "/api/queues"):
            // two stages for the Remote's queue (story 42.8: the list beside a stage's page)
            return (200, #"{"paused_all":false,"issues_count":0,"stages":[{"stage":"probe","label":"Length","lane":"a","lane_order":1,"hidden":false,"enabled":true,"paused":false},{"stage":"transcribe","label":"Transcribe","lane":"a","lane_order":2,"hidden":false,"enabled":true,"paused":false}],"queues":[{"stage":"probe","counts":{"pending":3,"ready":1,"running":1,"failed_open":0,"done_24h":12},"rate_per_min":0,"no_worker":false}]}"#)
        case ("GET", "/api/queues/probe/failures"), ("GET", "/api/queues/transcribe/failures"):
            return (200, #"{"groups":[]}"#)
        case ("GET", "/api/cluster"):
            return (200, #"{"home":{"name":"UI Test Home","accept_joins":false,"roles_supported":true},"nodes":[]}"#)
        // the Remote's running work (updates, processes, running jobs): made-up fixtures
        case ("GET", "/api/cluster/updates"):
            return (200, Self.updates)
        case ("GET", "/api/cluster/updates/runs/r10"):
            return (200, Self.updateRun)
        case ("GET", "/api/system/processes"):
            return (200, Self.processes)
        case ("GET", "/api/queues/running"):
            return (200, demoRunning ?? Self.running)
        default:
            return nil
        }
    }

    // MARK: fixtures for the Remote's running work

    private static func time(_ offset: TimeInterval) -> String {
        ISO8601DateFormatter().string(from: Date().addingTimeInterval(offset))
    }

    static var updates: String {
        #"""
        {"current_version":"0.3.40","watermark":"0.3.40",
         "policy":{"auto_install":true,"channel":"stable","window":"03:00-05:00"},
         "plan":{"target":{"version":"0.3.43","verify_state":"verified"},"newest":{"version":"0.3.44","verify_state":"verified"},
                 "held":false,"stepping_stone":true,"auto_install":true,"due":false,"waiting":"tv_busy"},
         "run":{"id":"r10","version":"0.3.43","from_version":"0.3.40","trigger":"manual","state":"rolling_out","step":"watch",
                "started_at":"\#(time(-1500))"},
         "catalog":[{"version":"0.3.45","verify_state":"failed","blocked_reason":"verify"},
                    {"version":"0.3.42","verify_state":"verified","blocked_reason":"rolled_back"},
                    {"version":"0.3.43","verify_state":"verified"},{"version":"0.3.44","verify_state":"verified"}],
         "last_check_ok":"\#(time(-3600))","check_stale":false,
         "machines":[
           {"id":"home","name":"Mac mini","role":"home","version":"0.3.43","state":"updating","platform":"darwin/arm64",
            "last_update":{"at":"\#(time(-86400 * 2))","ended_at":"\#(time(-86400 * 2))","source":"run","to":"0.3.40","outcome":"installed"}},
           {"id":"n1","name":"Basement PC","role":"node","version":"0.3.40","state":"app_staged","target":"0.3.43","platform":"windows/amd64"},
           {"id":"n2","name":"Attic","role":"node","version":"0.3.40","state":"needs_person","target":"0.3.43","platform":"linux/amd64",
            "home_db":{"ok":false,"code":"no_hba","detail":"pg_hba.conf has no entry for host 192.0.2.20"}}],
         "tv_held":{"run_id":"r9","version":"0.3.40","outcome":"held","number":12,"held_on":"0.3.39","state":"held",
                    "failed":["slot.health"],"checks":[{"check":"slot.health","result":"fail","code":"slot.release_mismatch",
                              "value":"the staging slot runs another release (release_mismatch)"}]}}
        """#
    }

    static var updateRun: String {
        #"""
        {"id":"r10","version":"0.3.43","from_version":"0.3.40","trigger":"manual","state":"rolling_out","step":"watch",
         "started_at":"\#(time(-1500))","install_kind":"appbundle","detail":{},
         "steps":[
           {"seq":1,"host":"home","step":"stage","state":"done","started_at":"\#(time(-1500))","detail":{"detail":"downloaded 118 MB"}},
           {"seq":2,"host":"home","step":"backup","state":"done","started_at":"\#(time(-1300))"},
           {"seq":3,"host":"home","step":"switch","state":"done","started_at":"\#(time(-1100))"},
           {"seq":4,"host":"home","step":"watch","state":"running","started_at":"\#(time(-900))"}],
         "targets":[
           {"node_id":"home","name":"Mac mini","ord":0,"platform":"darwin/arm64","state":"watching","from_version":"0.3.40","to_version":"0.3.43","attempts":1},
           {"node_id":"n1","name":"Basement PC","ord":1,"platform":"windows/amd64","state":"app_staged","from_version":"0.3.40","to_version":"0.3.43","attempts":1},
           {"node_id":"n2","name":"Attic","ord":2,"platform":"linux/amd64","state":"needs_person","from_version":"0.3.40","to_version":"0.3.43","attempts":2,
            "error":{"code":"old_launcher","detail":"Run the installer once on this machine: curl -fsSL https://get.maktaba.tv | sh"}}]}
        """#
    }

    static var processes: String {
        #"""
        {"available":true,"host":"mac-mini","processes":[
           {"role":"api","state":"running","pid":101,"restarts":0,"crash_loop":false,"uptime_sec":93784},
           {"role":"streaming","state":"running","pid":102,"restarts":1,"crash_loop":false,"uptime_sec":3725},
           {"role":"pipeline","state":"starting","pid":103,"restarts":0,"crash_loop":false,"uptime_sec":12,
            "detail":"Installing the transcription tools: torch (44%)","detail_code":"venv_building",
            "detail_params":{"step":"torch","done":4,"total":9,"percent":44,"message":"torch"}},
           {"role":"tv-slot","instance":"blue","state":"running","pid":104,"restarts":0,"crash_loop":false,"uptime_sec":93700},
           {"role":"tv-slot","instance":"green","state":"stopped","restarts":0,"crash_loop":false},
           {"role":"tv-slot","instance":"amber","wanted":true,"state":"backoff","restarts":4,"crash_loop":true,
            "next_restart_at":"\#(time(240))","detail":"port 9104 is held by pid 77 (maktaba-streaming)","detail_code":"port_taken",
            "last_exit":{"at":"\#(time(-60))","code":-1,"reason":"start_failed","error":"listen tcp :9104: bind: address already in use","uptime_sec":0}},
           {"role":"postgres","state":"running","pid":99,"restarts":0,"crash_loop":false,"uptime_sec":93800}],
         "events":[
           {"seq":51,"at":"\#(time(-3725))","role":"streaming","kind":"exited","code":-1,"signal":"SIGKILL","reason":"crash"},
           {"seq":52,"at":"\#(time(-3724))","role":"streaming","kind":"restarting"},
           {"seq":53,"at":"\#(time(-600))","role":"tv-slot","instance":"amber","kind":"exited","code":-1,"reason":"start_failed"},
           {"seq":54,"at":"\#(time(-60))","role":"tv-slot","instance":"amber","kind":"failed"}]}
        """#
    }

    /// The running jobs on the demo library's first three videos (their titles in its
    /// language), nil without a demo.
    private var demoRunning: String? {
        guard let demo, let list = demoFile("get-videos", demo),
              let json = try? JSONSerialization.jsonObject(with: Data(list.utf8)) as? [String: Any],
              let items = json["items"] as? [[String: Any]], items.count >= 3 else { return nil }
        var out = Self.running
        for (old, item) in zip(["Seerah, lecture 12", "Tafsir, Surat al-Kahf part 2", "Fiqh of fasting"], items) {
            let title = (item["title"] as? String) ?? ""
            let quoted = String(decoding: (try? JSONSerialization.data(withJSONObject: [title])) ?? Data("[\"\"]".utf8), as: UTF8.self)
            out = out.replacingOccurrences(of: #""\#(old)""#, with: String(quoted.dropFirst().dropLast()))
        }
        return out
    }

    static var running: String {
        #"""
        {"host":"","jobs":[
          {"id":7,"stage":"index","state":"running","subject_kind":"video","subject_id":"v1","subject_label":"Seerah, lecture 12",
           "attempts":1,"max_attempts":3,"started_at":"\#(time(-3905))",
           "progress":{"step":"embed","steps":[],"done_units":3,"total_units":4}},
          {"id":8,"stage":"transcribe","state":"running","subject_kind":"video","subject_id":"v2","subject_label":"Tafsir, Surat al-Kahf part 2",
           "attempts":2,"max_attempts":3,"started_at":"\#(time(-725))",
           "progress":{"step":"transcribe","steps":["decode","transcribe","store"],"done_units":30,"total_units":120}},
          {"id":9,"stage":"probe","state":"claimed","subject_kind":"video","subject_id":"v3","subject_label":"Fiqh of fasting",
           "attempts":0,"max_attempts":3,"started_at":null,"progress":null}]}
        """#
    }
}
