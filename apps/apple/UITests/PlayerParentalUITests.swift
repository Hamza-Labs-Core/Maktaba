import XCTest

/// Epic 57 on iPhone and iPad, against `MockHome` (no real home): the restricted Player
/// (57.05), the device's signal (57.04), Ask a parent and the parent PIN (57.06), Family and
/// Activity for a guardian (57.07, 57.08), time (57.15) and live TV's slate (57.10). The mock
/// answers as the Go handlers do (`api/internal/handlers/parental`).
///
/// The mock's account is `tester` (`u1`). `MockHome.parental` makes it a restricted child, a
/// guardian, or leaves it alone; the fixtures' home itself has none of Epic 57's routes.
final class PlayerParentalUITests: PlayerUITestCase {
    private static let child = #"{"restricted":true,"max_tier":9,"unrated":"hide","version":4}"#
    private static let notFound = #"{"type":"https://maktaba.tv/problems/not-found","title":"not found","status":404}"#
    private static let khalid = #"{"guardians":[{"id":"g1","username":"Khalid"}]}"#

    /// A failure points at the calling line, not at this helper.
    private func waitUntil(_ what: String, timeout: TimeInterval = 15, file: StaticString = #filePath, line: UInt = #line,
                           _ condition: () -> Bool) {
        XCTAssertTrue(met(timeout, condition), what, file: file, line: line)
    }

    /// The control of `type` that `id` names, whichever way the OS exposes it: the control
    /// itself carrying the identifier (iOS 27), or a wrapper carrying it with the control
    /// inside (CI's iOS 26.5 gave a form row's identifier to an element of type Other).
    /// Looked for until one of the two is there; the identifier's own element otherwise, so
    /// a failed wait names it.
    private func control(_ id: String, _ type: XCUIElement.ElementType, within timeout: TimeInterval = 10) -> XCUIElement {
        let direct = app.descendants(matching: type)[id].firstMatch
        let inside = app.descendants(matching: .any)[id].firstMatch.descendants(matching: type).firstMatch
        var found: XCUIElement?
        _ = met(timeout) {
            if direct.exists { found = direct } else if inside.exists { found = inside }
            return found != nil
        }
        return found ?? direct
    }

    /// Presses a switch whose value moves only once the home has answered, until `sent`:
    /// its control first, then, where that tap did not land on the control (CI's iPad in
    /// Arabic), the control's own edge of the row (the leading side is the left one there).
    private func press(_ row: XCUIElement, until sent: () -> Bool) {
        let inner = row.switches.firstMatch
        (inner.exists ? inner : row).tap()
        if met(3, sent) { return }
        let rightToLeft = language == "ar"
        row.coordinate(withNormalizedOffset: CGVector(dx: rightToLeft ? 0.08 : 0.92, dy: 0.5)).tap()
    }

    /// Whether `condition` came true within `timeout`. It is asked once more only while it
    /// is false: each ask of an element is a query of the whole screen.
    private func met(_ timeout: TimeInterval, _ condition: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(timeout)
        var yes = condition()
        while !yes, Date() < end {
            RunLoop.current.run(until: Date().addingTimeInterval(0.2))
            yes = condition()
        }
        return yes
    }

    /// How many digits the pad holds, from its dots' label ("3 of 6 digits entered", in
    /// Arabic with Arabic-Indic digits); nil once the pad is gone. Read from one snapshot: an
    /// `exists` then a `label` are two queries, and the right PIN's last key closes the sheet
    /// between them (CI runs 45199851694 and 45238693973, iPhone: "No matches found for
    /// pin.dots" on the label, after the sixth digit opened the video).
    private func digitsEntered() -> Int? {
        guard let dots = try? element("pin.dots").snapshot() else { return nil }
        let western = dots.label.unicodeScalars.map { u -> Character in
            switch u.value {
            case 0x0660 ... 0x0669: Character(UnicodeScalar(u.value - 0x0660 + 0x30)!)
            case 0x06F0 ... 0x06F9: Character(UnicodeScalar(u.value - 0x06F0 + 0x30)!)
            default: Character(u)
            }
        }
        return Int(String(western.drop { !$0.isASCII || !$0.isNumber }.prefix { $0.isASCII && $0.isNumber }))
    }

    /// Types `digits` on the PIN pad, each key checked by the pad's count. On a loaded CI
    /// simulator the system can cancel a key's touch before the app sees it end (#639; #1309's
    /// run 43614149749, iPad: "touch held 0.18 s at (417, 560), cancelled" on the 2 of the
    /// right PIN), and the pad then holds five digits and sends nothing. A tap that lands moves
    /// the count (the sixth sends, and the pad clears or goes); one that leaves it where it
    /// was is made once more, and a second loss fails here, naming the key.
    private func typePIN(_ digits: [Int], file: StaticString = #filePath, line: UInt = #line) {
        for d in digits {
            for attempt in 1 ... 2 {
                let before = digitsEntered()
                element("pin.key.\(d)").tap()
                if met(5, { digitsEntered() != before }) || digitsEntered() != before { break }
                XCTAssertLessThan(attempt, 2, "two taps on the PIN key \(d) left the pad at \(before.map(String.init) ?? "-") digits",
                                  file: file, line: line)
            }
        }
    }

    /// `waitForExistence` that looks at once (XCTest's own first look comes a second in).
    private func shows(_ e: XCUIElement, within timeout: TimeInterval = 10) -> Bool {
        met(timeout) { e.exists }
    }

    private func body(_ method: String, _ path: String) -> [String: Any]? {
        guard let r = home.requests.last(where: { $0.method == method && $0.path == path }) else { return nil }
        return (try? JSONSerialization.jsonObject(with: r.body)) as? [String: Any]
    }

    private func count(_ method: String, _ path: String) -> Int {
        home.seen.filter { $0 == "\(method) \(path)" }.count
    }

    /// A restricted child with `v2` hidden (the home answers a hidden video as a missing one).
    private func childWithHiddenVideo(pinHolders: String = #"{"guardians":[]}"#) {
        home.parental(Self.child)
        home.stub("GET", "/api/me/parental/guardians", body: pinHolders)
        home.stub("GET", "/api/videos/v2", status: 404, body: Self.notFound)
        home.stub("GET", "/api/me/videos/v2", status: 404, body: Self.notFound)
    }

    // MARK: 57.05

    /// T03: a link to a blocked video is the blocked page, with the reason and no title or
    /// poster of what was asked for; Ask a parent sends the id the child already had.
    func testALinkToABlockedVideoIsTheBlockedPageAndAsksAParent() {
        childWithHiddenVideo()
        home.stub("POST", "/api/me/parental/requests", status: 201,
                  body: #"{"request":{"id":"r1","child_id":"u1","subject_kind":"video","subject_id":"v2","status":"pending","created_at":"2026-11-11T10:00:00Z","expires_at":"2026-11-18T10:00:00Z"}}"#)
        launchSignedIn(sections: ["home"], open: "video/v2")
        XCTAssertTrue(element("blocked.title").waitForExistence(timeout: 20), "the blocked page")
        XCTAssertEqual(element("blocked.title").label, "This isn't available")
        XCTAssertEqual(element("blocked.reason").label, "Your account is limited to 9+.")
        XCTAssertEqual(element("blocked.lock").label, "Not available", "VoiceOver reads the lock")
        XCTAssertFalse(element("video.notAvailable").exists, "not the plain 'not available'")
        XCTAssertFalse(app.staticTexts["السيرة النبوية، الدرس ١١"].exists, "no title of what was asked for")
        XCTAssertFalse(element("blocked.pin").exists, "no one has a PIN: no Enter parent PIN")
        for id in ["blocked.ask", "blocked.back"] {
            XCTAssertGreaterThanOrEqual(element(id).frame.height, 44, "\(id) is at least 44 pt tall")
        }
        shot("parental-blocked")

        element("blocked.ask").tap()
        XCTAssertTrue(element("blocked.askLine").waitForExistence(timeout: 10), "the request's line")
        XCTAssertEqual(element("blocked.askLine").label, "Request sent. You'll see it here when a parent answers.")
        let sent = body("POST", "/api/me/parental/requests")
        XCTAssertEqual(sent?["subject_kind"] as? String, "video")
        XCTAssertEqual(sent?["subject_id"] as? String, "v2")
        XCTAssertFalse(element("blocked.ask").isEnabled, "asked once: the button waits")

        element("blocked.back").tap()
        XCTAssertTrue(element("screen.home").waitForExistence(timeout: 10), "Back goes to the screen before")
    }

    /// T04: the same page in Arabic, mirrored, with the tier's plus on its side.
    func testTheBlockedPageInArabic() {
        childWithHiddenVideo()
        launchSignedIn("ar", sections: ["home"], open: "video/v2")
        XCTAssertTrue(element("blocked.title").waitForExistence(timeout: 20), "the blocked page")
        XCTAssertEqual(element("blocked.title").label, "هذا غير متاح")
        XCTAssertTrue(element("blocked.reason").label.hasPrefix("حسابك مقيَّد بـ"), element("blocked.reason").label)
        XCTAssertTrue(element("blocked.reason").label.contains("+9"), "the tier reads +9: \(element("blocked.reason").label)")
        XCTAssertEqual(element("blocked.ask").label, "اطلب من أحد الوالدين")
        XCTAssertEqual(element("blocked.back").label, "رجوع")
        shot("parental-blocked")
    }

    /// T03: a restricted child's Profile says a parent manages the account and its limit,
    /// and has no Family (nor anything to manage the home).
    func testARestrictedChildsProfileSaysWhoManagesItAndHasNoFamily() {
        home.parental(Self.child)
        launchSignedIn(sections: ["profile"], section: "profile")
        XCTAssertTrue(element("profile.parental.managed").waitForExistence(timeout: 20), "the managed line")
        XCTAssertEqual(element("profile.parental.managed").label, "A parent manages this account.")
        XCTAssertTrue(element("profile.parental.limit").label.contains("9+"), element("profile.parental.limit").label)
        XCTAssertFalse(element("profile.family").exists, "a child has no Family")
        shot("parental-profile-child")
    }

    /// The acceptance's third case: a guardian loosens the limit; when the Player comes back
    /// to the front the limit's version has changed and the blocked page becomes the video.
    func testABlockedPageBecomesTheVideoWhenAParentAllowsIt() throws {
        childWithHiddenVideo()
        launchSignedIn(sections: ["home"], open: "video/v2")
        XCTAssertTrue(element("blocked.title").waitForExistence(timeout: 20), "the blocked page")
        // the parent allows it on their own phone: the home now gives the video, and the limit moved
        let video = try XCTUnwrap(home.fixture(named: "video-v2"))
        let mine = try XCTUnwrap(home.fixture(named: "me-video-v2"))
        home.stub("GET", "/api/videos/v2", body: video)
        home.stub("GET", "/api/me/videos/v2", body: mine)
        home.stub("GET", "/api/me/parental", body: #"{"restricted":true,"max_tier":13,"unrated":"hide","version":5}"#)
        XCUIDevice.shared.press(.home)
        app.activate()
        XCTAssertTrue(app.buttons["video.favorite"].waitForExistence(timeout: 20), "the video's page, without a restart")
        XCTAssertFalse(element("blocked.title").exists)
    }

    /// The child's own requests (`GET /api/me/parental/requests`): while a request waits the
    /// page offers Check again; a parent's no is said with Ask again; a parent's yes, seen
    /// while the page watched, opens the video without a restart.
    func testAParentsNoIsSaidWithAskAgainAndAParentsYesOpensTheVideo() throws {
        childWithHiddenVideo()
        let request = { (id: String, status: String) in
            #"{"id":"\#(id)","subject_kind":"video","subject_id":"v2","status":"\#(status)","created_at":"{{now-60}}","expires_at":"{{now+604800}}"}"#
        }
        let made = { (id: String) in
            #"{"request":{"id":"\#(id)","child_id":"u1","subject_kind":"video","subject_id":"v2","status":"pending","created_at":"{{now}}","expires_at":"{{now+604800}}"}}"#
        }
        home.stub("GET", "/api/me/parental/requests", body: #"{"requests":[]}"#)
        home.stub("POST", "/api/me/parental/requests", status: 201, body: made("r1"))
        launchSignedIn(sections: ["home"], open: "video/v2")
        XCTAssertTrue(element("blocked.title").waitForExistence(timeout: 20), "the blocked page")
        waitUntil("the child's own requests were read") { self.count("GET", "/api/me/parental/requests") >= 1 }
        XCTAssertEqual(element("blocked.ask").label, "Ask a parent")
        XCTAssertFalse(element("blocked.check").exists, "nothing waits: nothing to check")

        element("blocked.ask").tap()
        XCTAssertTrue(element("blocked.check").waitForExistence(timeout: 10), "a request waits: Check again")
        XCTAssertEqual(element("blocked.check").label, "Check again")
        XCTAssertGreaterThanOrEqual(element("blocked.check").frame.height, 44, "at least 44 pt tall")
        XCTAssertEqual(element("blocked.ask").label, "Waiting for a parent")
        XCTAssertFalse(element("blocked.ask").isEnabled, "asked once: the button waits")

        // the parent says no on their own phone
        home.stub("GET", "/api/me/parental/requests", body: #"{"requests":[\#(request("r1", "denied"))]}"#)
        element("blocked.check").tap()
        waitUntil("the no is said") { self.element("blocked.askLine").label == "A parent said no." }
        XCTAssertEqual(element("blocked.ask").label, "Ask again")
        XCTAssertTrue(element("blocked.ask").isEnabled)
        XCTAssertFalse(element("blocked.check").exists, "nothing waits any more")
        XCTAssertTrue(element("blocked.title").exists, "still the blocked page")
        shot("parental-blocked-denied")

        // asked again; this time the parent says yes: the home gives the video and the limit moved
        home.stub("POST", "/api/me/parental/requests", status: 201, body: made("r2"))
        element("blocked.ask").tap()
        XCTAssertTrue(element("blocked.check").waitForExistence(timeout: 10), "the second request waits")
        XCTAssertEqual(count("POST", "/api/me/parental/requests"), 2)
        home.stub("GET", "/api/videos/v2", body: try XCTUnwrap(home.fixture(named: "video-v2")))
        home.stub("GET", "/api/me/videos/v2", body: try XCTUnwrap(home.fixture(named: "me-video-v2")))
        home.stub("GET", "/api/me/parental", body: #"{"restricted":true,"max_tier":9,"unrated":"hide","version":5}"#)
        home.stub("GET", "/api/me/parental/requests",
                  body: #"{"requests":[\#(request("r2", "approved")),\#(request("r1", "denied"))]}"#)
        element("blocked.check").tap()
        XCTAssertTrue(app.buttons["video.favorite"].waitForExistence(timeout: 20), "the video's page, without a restart")
        XCTAssertFalse(element("blocked.title").exists)
    }

    /// A child watches a video opened from Libraries; the limit's version moves for something
    /// unrelated (a parent added a rule). The Libraries section is not built again around
    /// the video: it stays open: no stream is closed, the player is not dismissed. Held in the
    /// background meanwhile (57.09), that section's player paused too and did not start
    /// again by itself.
    func testAVideoPlayingFromLibrariesStaysOpenWhenTheLimitChanges() {
        home.parental(Self.child)
        launchSignedIn(sections: ["libraries"], open: "video/v1")
        XCTAssertTrue(element("screen.videoDetail").waitForExistence(timeout: 20), "the video's page in Libraries")
        app.buttons["Play"].firstMatch.tap()
        XCTAssertTrue(element("player.surface").waitForExistence(timeout: 30), "the player")
        waitUntil("the stream opened", timeout: 30) { self.count("POST", "/api/stream/sessions") >= 1 }
        waitUntil("it plays", timeout: 30) { (self.element("player.surface").value as? String ?? "").contains("playing=true") }
        let asked = count("GET", "/api/me/parental")
        home.stub("GET", "/api/me/parental", body: #"{"restricted":true,"max_tier":9,"unrated":"hide","version":5}"#)
        XCUIDevice.shared.press(.home)
        RunLoop.current.run(until: Date().addingTimeInterval(2))
        app.activate()
        waitUntil("the limit was read again", timeout: 20) { self.count("GET", "/api/me/parental") > asked }
        // long enough for the section to be built again, were it still keyed on the limit
        RunLoop.current.run(until: Date().addingTimeInterval(4))
        XCTAssertTrue(element("player.surface").exists, "the video is still open")
        XCTAssertEqual(count("DELETE", "/api/stream/sessions/ss-1"), 0, "its stream was not closed")
        XCTAssertEqual(count("POST", "/api/stream/sessions"), 1, "nor opened again")
        let state = element("player.surface").value as? String ?? ""
        XCTAssertTrue(state.contains("playing=false"), "paused in the background under a limit, and not started again: \(state)")
    }

    /// T05: a parent hides the video while it plays. The home answers the stream's next
    /// progress post as a missing session's (404): the video stops on the blocked page, with
    /// no title of what it was, and no stream is asked for again.
    func testAVideoHiddenWhileItPlaysStopsOnTheBlockedPage() {
        home.parental(Self.child)
        launchSignedIn(sections: ["home"], open: "watch/v1@30")
        XCTAssertTrue(element("screen.watch").waitForExistence(timeout: 20), "the player")
        waitUntil("the stream opened", timeout: 30) { self.count("POST", "/api/stream/sessions") >= 1 }
        waitUntil("it plays", timeout: 30) { (self.element("player.surface").value as? String ?? "").contains("playing=true") }
        home.stub("POST", "/api/stream/sessions/ss-1/progress", status: 404, body: Self.notFound)
        XCTAssertTrue(element("blocked.title").waitForExistence(timeout: 40), "the blocked page, mid-video")
        XCTAssertEqual(element("blocked.title").label, "This isn't available")
        XCTAssertEqual(element("blocked.reason").label, "This video is no longer available on this account.")
        XCTAssertFalse(element("player.surface").exists, "the picture is gone")
        XCTAssertFalse(element("player.error").exists, "not an error")
        XCTAssertTrue(element("blocked.ask").exists, "Ask a parent")
        shot("parental-blocked-mid-video")
        let opened = count("POST", "/api/stream/sessions")
        RunLoop.current.run(until: Date().addingTimeInterval(12))
        XCTAssertEqual(count("POST", "/api/stream/sessions"), opened, "not tried again")
        XCTAssertTrue(element("blocked.title").exists)
        element("blocked.back").tap()
        XCTAssertTrue(element("screen.home").waitForExistence(timeout: 10), "Back leaves the player")
    }

    // MARK: 57.06

    /// T09 (and T08's other half): Enter parent PIN, a wrong PIN, then the right one opens
    /// the video. The pad's keys keep their order in Arabic.
    func testAParentsPINOpensTheVideo() throws {
        childWithHiddenVideo(pinHolders: Self.khalid)
        home.stub("POST", "/api/me/parental/unlock", status: 403,
                  body: #"{"type":"https://maktaba.tv/problems/parental-pin-wrong","status":403,"code":"pin_wrong"}"#)
        launchSignedIn("ar", sections: ["home"], open: "video/v2")
        XCTAssertTrue(element("blocked.pin").waitForExistence(timeout: 20), "Enter parent PIN")
        element("blocked.pin").tap()
        XCTAssertTrue(element("pin.pad").waitForExistence(timeout: 10), "one person has a PIN: straight to the pad")
        // 1 2 3 left to right, in Arabic too
        XCTAssertLessThan(element("pin.key.1").frame.minX, element("pin.key.2").frame.minX)
        XCTAssertLessThan(element("pin.key.2").frame.minX, element("pin.key.3").frame.minX)
        typePIN([1, 2, 3, 4, 5, 6])
        XCTAssertTrue(element("pin.line").waitForExistence(timeout: 10), "the wrong PIN's line")
        XCTAssertEqual(element("pin.line").label, "هذا الرمز غير صحيح.")
        let sent = body("POST", "/api/me/parental/unlock")
        XCTAssertEqual(sent?["pin"] as? String, "123456")
        XCTAssertEqual(sent?["guardian_id"] as? String, "g1")
        XCTAssertEqual(sent?["subject_id"] as? String, "v2")
        shot("parental-pin-wrong")

        // the right PIN: the home allows the video until 04:00 and says so
        home.stub("POST", "/api/me/parental/unlock",
                  body: #"{"rule":{"id":"ru1","user_id":"u1","effect":"allow","subject_kind":"video","subject_id":"v2","expires_at":"2026-11-12T04:00:00Z","created_at":"2026-11-11T10:00:00Z"}}"#)
        home.stub("GET", "/api/videos/v2", body: try XCTUnwrap(home.fixture(named: "video-v2")))
        home.stub("GET", "/api/me/videos/v2", body: try XCTUnwrap(home.fixture(named: "me-video-v2")))
        home.stub("GET", "/api/me/parental", body: #"{"restricted":true,"max_tier":9,"unrated":"hide","version":5}"#)
        typePIN([6, 5, 4, 3, 2, 1])
        waitUntil("the video's page after the PIN", timeout: 20) { !self.element("blocked.title").exists && self.app.buttons["video.favorite"].exists }
    }

    /// T09: too many wrong PINs and the home closes PIN entry (429 `pin_locked`): the pad
    /// says so in Arabic with the time left, its keys take nothing, and when the lock ends
    /// they open again by themselves, the sheet never closed. The keys keep their order
    /// left to right, and grow with the text size without leaving their rows.
    func testALockedPINPadSaysSoAndOpensAgainWhenTheLockEnds() throws {
        childWithHiddenVideo(pinHolders: Self.khalid)
        // a 30 s lock: it must outlast the test's steps while the pad is closed. With 12 s, a
        // slow iPad on CI (#1249's run 43573942988) tapped "a closed pad" 16.3 s after the
        // lock began: the pad was open again, the tap typed a 1, the right PIN's keys then
        // made six digits one key early, and the sheet closed under the last tap
        home.stub("POST", "/api/me/parental/unlock", status: 429,
                  body: #"{"type":"https://maktaba.tv/problems/parental-pin-locked","status":429,"code":"pin_locked","retry_after":30}"#,
                  headers: ["Retry-After": "30"])
        launchSignedIn("ar", sections: ["home"], open: "video/v2")
        XCTAssertTrue(element("blocked.pin").waitForExistence(timeout: 20), "Enter parent PIN")
        element("blocked.pin").tap()
        XCTAssertTrue(element("pin.pad").waitForExistence(timeout: 10), "the pad")

        // Dynamic Type: the keys grow with the text, three to a row inside the window
        let small = element("pin.key.1").frame
        setTextSize(.ax3)
        let large = element("pin.key.1").frame
        XCTAssertGreaterThan(large.height, small.height, "a key is taller at AX3: \(small) then \(large)")
        let window = app.windows.firstMatch.frame
        XCTAssertLessThan(element("pin.key.1").frame.minX, element("pin.key.2").frame.minX, "1 2 3 left to right")
        XCTAssertLessThan(element("pin.key.2").frame.minX, element("pin.key.3").frame.minX)
        XCTAssertGreaterThanOrEqual(element("pin.key.1").frame.minX, window.minX, "the row stays inside the window")
        XCTAssertLessThanOrEqual(element("pin.key.3").frame.maxX, window.maxX, "the row stays inside the window")
        XCTAssertLessThanOrEqual(element("pin.key.2").frame.maxX, element("pin.key.3").frame.minX, "keys do not overlap")
        XCTAssertEqual(element("pin.key.1").frame.minY, element("pin.key.3").frame.minY, accuracy: 1, "one row")
        XCTAssertLessThanOrEqual(element("pin.key.1").frame.maxY, element("pin.key.4").frame.minY, "a row does not run into the next")
        shot("parental-pin-ax3")
        setTextSize(.standard)

        typePIN([1, 2, 3, 4, 5, 6])
        XCTAssertTrue(element("pin.line").waitForExistence(timeout: 10), "the lock's line")
        XCTAssertTrue(element("pin.line").label.hasPrefix("محاولات كثيرة. أعد المحاولة بعد"), element("pin.line").label)
        XCTAssertEqual(count("POST", "/api/me/parental/unlock"), 1)
        waitUntil("the keys are closed") { !self.element("pin.key.1").isEnabled }
        XCTAssertLessThan(element("pin.key.1").frame.minX, element("pin.key.2").frame.minX, "still 1 2 3 left to right")
        shot("parental-pin-locked")
        element("pin.key.1").tap()
        XCTAssertFalse(element("pin.key.1").isEnabled, "still closed after that tap: the lock outlasted the test's steps")
        XCTAssertEqual(count("POST", "/api/me/parental/unlock"), 1, "a closed pad sends nothing")

        // the lock ends: the keys open again with the sheet still up, and the right PIN opens the video
        home.stub("POST", "/api/me/parental/unlock",
                  body: #"{"rule":{"id":"ru1","user_id":"u1","effect":"allow","subject_kind":"video","subject_id":"v2","expires_at":"2026-11-12T04:00:00Z","created_at":"2026-11-11T10:00:00Z"}}"#)
        home.stub("GET", "/api/videos/v2", body: try XCTUnwrap(home.fixture(named: "video-v2")))
        home.stub("GET", "/api/me/videos/v2", body: try XCTUnwrap(home.fixture(named: "me-video-v2")))
        home.stub("GET", "/api/me/parental", body: #"{"restricted":true,"max_tier":9,"unrated":"hide","version":5}"#)
        waitUntil("the keys open again when the lock ends", timeout: 50) { self.element("pin.key.1").isEnabled }
        XCTAssertTrue(element("pin.pad").exists, "the sheet was not closed")
        XCTAssertFalse(element("pin.line").exists && element("pin.line").label.hasPrefix("محاولات كثيرة"), "the lock's line is gone")
        typePIN([6, 5, 4, 3, 2, 1])
        waitUntil("the video's page after the PIN", timeout: 20) { !self.element("blocked.title").exists && self.app.buttons["video.favorite"].exists }
        XCTAssertEqual(count("POST", "/api/me/parental/unlock"), 2)
    }

    // MARK: 57.04

    /// T08: with the double sharing a guardian-declared 9–12, signing in posts the range,
    /// then refreshes the token; Profile shows the device's limit.
    func testTheDevicesAgeRangeIsSentAtSignInAndShownInProfile() {
        home.parental(#"{"restricted":false,"max_tier":9,"device_limit":9}"#)
        home.stub("POST", "/api/me/age-signal", body: #"{"tier_limit":9,"pending_looser":false,"refresh":true}"#)
        launchSignedIn(sections: ["profile"], section: "profile", extra: ["-maktaba-age-signal", "9-12:guardian_declared:1000:400"])
        waitUntil("the signal posted") { self.count("POST", "/api/me/age-signal") >= 1 }
        let sent = body("POST", "/api/me/age-signal")
        let range = sent?["age_range"] as? [String: Any]
        XCTAssertEqual(range?["lower"] as? Int, 9)
        XCTAssertEqual(range?["upper"] as? Int, 12)
        XCTAssertEqual(range?["declaration"] as? String, "guardian_declared")
        XCTAssertEqual(sent?["tv_ceiling"] as? Int, 400)
        waitUntil("the token refreshed after it") { self.count("POST", "/api/auth/refresh") >= 1 }
        XCTAssertTrue(element("profile.parental.device").waitForExistence(timeout: 15), "the device's limit")
        XCTAssertEqual(element("profile.parental.device").label, "This device is limited to 9+.")
        XCTAssertTrue(element("profile.parental.ageRange").label.contains("9–12"), element("profile.parental.ageRange").label)
        XCTAssertFalse(element("profile.parental.managed").exists, "the account itself is not restricted")
        XCTAssertEqual(count("POST", "/api/me/age-signal"), 1, "sent once: nothing changed since")
        shot("parental-profile-device")
    }

    /// The build has neither the Declared Age Range capability nor Family Controls: reading
    /// Apple's own signals must leave the app running, with no system sheet over it, and
    /// send the home only what could be read. Five taps on About show what that was (the
    /// line of the real-device check).
    func testTheDevicesOwnSignalsAreReadWithoutAnyCapability() {
        home.parental(#"{"restricted":false}"#)
        home.stub("POST", "/api/me/age-signal", body: #"{"tier_limit":null,"pending_looser":false,"refresh":true}"#)
        launchSignedIn(sections: ["profile"], section: "profile", extra: ["-maktaba-age-signal", "device"])
        XCTAssertTrue(element("screen.profile").waitForExistence(timeout: 20), "Profile")
        RunLoop.current.run(until: Date().addingTimeInterval(3))
        XCTAssertEqual(app.state, .runningForeground, "the app runs on after reading the device")
        let about = element("profile.about")
        scrollUntil(about)
        XCTAssertTrue(about.isHittable, "nothing of the system's is over the app")
        about.tap(withNumberOfTaps: 5, numberOfTouches: 1)
        let line = element("profile.about.ageSignal")
        XCTAssertTrue(line.waitForExistence(timeout: 5) || about.label.contains("movie"), "the diagnostics line")
        let text = line.exists ? line.label : about.label
        XCTAssertTrue(text.contains("movie") && text.contains("tv") && text.contains("region"), text)
        // no age range without the capability: none was read (the line says what was), and
        // nothing about an age was sent, in any post
        XCTAssertTrue(text.contains("age --- - · movie "), "no age range is read without the capability: \(text)")
        let posts = home.requests.filter { $0.method == "POST" && $0.path == "/api/me/age-signal" }
            .map { ((try? JSONSerialization.jsonObject(with: $0.body)) as? [String: Any]) ?? [:] }
        for sent in posts { XCTAssertNil(sent["age_range"], "no capability, no age range: \(sent)") }
        // the home was told exactly when the device said something: a Screen Time limit read
        // is posted (as a ceiling, never as an age), and with none read nothing is
        let readALimit = !(text.contains("movie - ·") && text.contains("tv - ·"))
        XCTAssertEqual(!posts.isEmpty, readALimit, "posted \(posts) for: \(text)")
        for sent in posts {
            XCTAssertTrue(sent["movie_ceiling"] != nil || sent["tv_ceiling"] != nil, "a post says a limit: \(sent)")
        }
        XCTAssertFalse(element("profile.parental.ageRange").exists, "no Age range row where Apple offers none")
        let a = XCTAttachment(string: text)
        a.name = "age-signal-diagnostics"
        a.lifetime = .keepAlways
        add(a)
    }

    // MARK: 57.07, 57.08

    private static let children = #"[{"id":"c2","username":"Bilal","user_id":"c2","max_tier":13,"unrated":"hide","allow_only":false,"version":3,"updated_at":"2026-11-10T10:00:00Z"}]"#
    private static let account = #"{"policy":{"user_id":"c2","max_tier":13,"unrated":"hide","allow_only":false,"version":3,"updated_at":"2026-11-10T10:00:00Z"},"access":"guardian","guardians":[{"id":"u1","username":"tester","created_at":"2026-11-01T10:00:00Z"}],"signals":[{"refresh_family_id":"f1aa22bb-0000-0000-0000-000000000001","lower":9,"upper":12,"declaration":"guardian_declared","region":"US","tier_limit":9,"pending_looser":{"lower":18,"tier_limit":null,"observed_at":"2026-11-11T09:00:00Z"},"observed_at":"2026-11-10T09:00:00Z"}]}"#

    private func guardian() {
        home.parental(#"{"restricted":false}"#, children: Self.children)
        home.stub("GET", "/api/parental/requests",
                  body: #"{"requests":[{"id":"r1","child_id":"c2","subject_kind":"video","subject_id":"v2","status":"pending","created_at":"{{now-600}}","expires_at":"{{now+86400}}","child":{"id":"c2","username":"Bilal"},"subject":{"kind":"video","id":"v2","title":"The long night","poster_url":"/api/videos/v2/poster","tier":16}}]}"#)
        home.stub("GET", "/api/users/c2/parental", body: Self.account)
        home.stub("GET", "/api/users/c2/parental/rules", body: #"{"rules":[]}"#)
        home.stub("GET", "/api/parental/users/c2/time-rules", body: #"{"rules":[],"time_zone":"Asia/Riyadh"}"#)
        home.stub("GET", "/api/parental/users/c2/time-usage",
                  body: #"{"from":"2026-11-05","to":"2026-11-11","time_zone":"Asia/Riyadh","today":"2026-11-11","usage":[{"day":"2026-11-11","library_id":"lib-lectures","seconds":1500}],"grants":[]}"#)
        home.stub("GET", "/api/users/c2/parental/activity",
                  body: #"{"events":[{"id":"e2","kind":"watched","at":"{{now-3600}}","subject":{"kind":"video","id":"v1","title":"Seerah 1","tier":0}},{"id":"e1","kind":"blocked","at":"{{now-7200}}","subject":{"kind":"video","id":"v9","title":"Night","tier":16}}]}"#)
    }

    /// T03 and T05: a guardian's Family lists their child and the request waiting; Approve
    /// (Today) is sent; Devices > Approve calls the clear route for that sign-in.
    func testAGuardiansFamilyAnswersARequestAndApprovesADevice() {
        guardian()
        home.stub("POST", "/api/parental/requests/r1/approve", body: #"{"request":{"id":"r1","status":"approved"}}"#)
        home.stub("POST", "/api/users/c2/parental/signals/f1aa22bb-0000-0000-0000-000000000001/clear",
                  body: #"{"tier_limit":null,"removed":false}"#)
        launchSignedIn(sections: ["profile"], section: "profile")
        XCTAssertTrue(element("profile.family").waitForExistence(timeout: 20), "Family, for a guardian")
        XCTAssertFalse(element("profile.parental.managed").exists)
        element("profile.family").tap()
        XCTAssertTrue(element("screen.family").waitForExistence(timeout: 10), "the Family screen")
        XCTAssertTrue(element("family.child.c2").waitForExistence(timeout: 10), "the child")
        XCTAssertTrue(element("family.child.c2").label.contains("Bilal") && element("family.child.c2").label.contains("13+"),
                      element("family.child.c2").label)
        XCTAssertTrue(element("family.request.r1").waitForExistence(timeout: 10), "the request")
        XCTAssertTrue(app.staticTexts["Bilal asks for The long night"].exists, "who asks for what")
        shot("parental-family")

        element("family.request.approve.r1").tap()
        XCTAssertTrue(element("family.request.approve.today").waitForExistence(timeout: 5), "Today, This week, Always")
        element("family.request.approve.today").tap()
        waitUntil("the approval sent") { self.count("POST", "/api/parental/requests/r1/approve") == 1 }
        let approved = body("POST", "/api/parental/requests/r1/approve")
        XCTAssertEqual(approved?["until"] as? String, "day_end", "Today ends when the home's day does: the home works it out")
        XCTAssertNil(approved?["expires_at"], "no time from this device's clock")
        waitUntil("the request leaves the list") { !self.element("family.request.r1").exists }

        element("family.child.c2").tap()
        XCTAssertTrue(element("child.devices").waitForExistence(timeout: 10), "the child's page")
        XCTAssertTrue(element("child.limit").exists && element("child.activity").exists)
        XCTAssertFalse(element("child.lift").exists, "Lift restriction is an admin's")
        element("child.devices").tap()
        let approve = element("devices.approve.f1aa22bb-0000-0000-0000-000000000001")
        XCTAssertTrue(approve.waitForExistence(timeout: 10), "the device's waiting looser limit")
        shot("parental-devices")
        approve.tap()
        waitUntil("the signal cleared") {
            self.count("POST", "/api/users/c2/parental/signals/f1aa22bb-0000-0000-0000-000000000001/clear") == 1
        }
    }

    /// 57.08 T07: a child's Activity in Arabic: by day, with the filters.
    func testAChildsActivityInArabicFiltersByKind() {
        guardian()
        launchSignedIn("ar", sections: ["profile"], section: "profile")
        XCTAssertTrue(element("profile.family").waitForExistence(timeout: 20), "Family")
        element("profile.family").tap()
        XCTAssertTrue(element("family.child.c2").waitForExistence(timeout: 10), "the child")
        element("family.child.c2").tap()
        XCTAssertTrue(element("child.activity").waitForExistence(timeout: 10), "the child's page")
        element("child.activity").tap()
        XCTAssertTrue(element("screen.activity").waitForExistence(timeout: 10), "Activity")
        XCTAssertTrue(element("activity.event.e2").waitForExistence(timeout: 10), "what was watched")
        XCTAssertTrue(element("activity.event.e2").label.hasPrefix("شاهد"), element("activity.event.e2").label)
        XCTAssertTrue(element("activity.event.e1").label.contains("حاول فتح محتوى محظور"), element("activity.event.e1").label)
        XCTAssertTrue(app.staticTexts["اليوم"].exists, "today's heading")
        shot("parental-activity")
        home.stub("GET", "/api/users/c2/parental/activity",
                  body: #"{"events":[{"id":"e1","kind":"blocked","at":"{{now-7200}}","subject":{"kind":"video","id":"v9","title":"Night","tier":16}}]}"#)
        app.buttons["محظور"].firstMatch.tap()
        waitUntil("only what was blocked") { self.element("activity.event.e1").exists && !self.element("activity.event.e2").exists }
        XCTAssertEqual(home.requests.last { $0.path == "/api/users/c2/parental/activity" }?.value("kind"), "blocked")
    }

    /// 57.07: Allowed > Add offers every kind a rule may name; a collection is picked from the
    /// guardian's own libraries and sent as the rule's subject, and a YouTube source too. The
    /// plugins are an admin's to list: the picker says what the home answered.
    func testAGuardianAddsRulesForACollectionAndAYouTubeSource() {
        guardian()
        home.stub("GET", "/api/libraries/lib-docs/youtube/sources",
                  body: #"{"items":[{"id":"yt-1","library_id":"lib-docs","kind":"channel","url":"https://youtube.example/@docs","folder":"Docs channel","mode":"on"}]}"#)
        home.stub("GET", "/api/libraries/lib-lectures/youtube/sources", body: #"{"items":[]}"#)
        home.stub("GET", "/api/plugins", status: 403,
                  body: #"{"type":"https://maktaba.tv/problems/forbidden","title":"forbidden","status":403,"code":"admin_only"}"#)
        home.stub("POST", "/api/users/c2/parental/rules", status: 201,
                  body: #"{"id":"ru7","user_id":"c2","effect":"allow","subject_kind":"collection","subject_id":"col-mine","created_at":"{{now}}"}"#)
        launchSignedIn(sections: ["profile"], section: "profile")
        XCTAssertTrue(element("profile.family").waitForExistence(timeout: 20), "Family")
        element("profile.family").tap()
        XCTAssertTrue(element("family.child.c2").waitForExistence(timeout: 10), "the child")
        element("family.child.c2").tap()
        XCTAssertTrue(element("child.allowed").waitForExistence(timeout: 10), "the child's page")
        element("child.allowed").tap()
        XCTAssertTrue(element("rules.none").waitForExistence(timeout: 10), "no rule yet")

        element("rules.add").tap()
        for kind in ["library", "collection", "series", "channel", "youtube_source", "plugin", "video"] {
            XCTAssertTrue(element("rules.add.\(kind)").waitForExistence(timeout: 5), "Add offers a \(kind)")
        }
        shot("parental-rules-add")
        element("rules.add.collection").tap()
        let picked = element("picker.row.col-mine")
        XCTAssertTrue(picked.waitForExistence(timeout: 15), "the home's collections; the home saw \(home.seen.suffix(6))")
        XCTAssertTrue(picked.label.contains("Picked"), picked.label)
        picked.tap()
        waitUntil("the rule sent") { self.count("POST", "/api/users/c2/parental/rules") == 1 }
        var sent = body("POST", "/api/users/c2/parental/rules")
        XCTAssertEqual(sent?["effect"] as? String, "allow")
        XCTAssertEqual(sent?["subject_kind"] as? String, "collection")
        XCTAssertEqual(sent?["subject_id"] as? String, "col-mine")
        XCTAssertTrue(element("rules.rule.ru7").waitForExistence(timeout: 10), "the rule in the list")

        home.stub("POST", "/api/users/c2/parental/rules", status: 201,
                  body: #"{"id":"ru8","user_id":"c2","effect":"allow","subject_kind":"youtube_source","subject_id":"yt-1","created_at":"{{now}}"}"#)
        element("rules.add").tap()
        element("rules.add.youtube_source").tap()
        let source = element("picker.row.yt-1")
        XCTAssertTrue(source.waitForExistence(timeout: 15), "the libraries' YouTube sources")
        XCTAssertTrue(source.label.contains("Docs channel"), source.label)
        source.tap()
        waitUntil("the second rule sent") { self.count("POST", "/api/users/c2/parental/rules") == 2 }
        sent = body("POST", "/api/users/c2/parental/rules")
        XCTAssertEqual(sent?["subject_kind"] as? String, "youtube_source")
        XCTAssertEqual(sent?["subject_id"] as? String, "yt-1")
        XCTAssertTrue(element("rules.rule.ru8").waitForExistence(timeout: 10), "the rule in the list")

        // a guardian who is not an admin cannot list the plugins: the picker says so
        element("rules.add").tap()
        element("rules.add.plugin").tap()
        XCTAssertTrue(element("picker.failed").waitForExistence(timeout: 15), "what the home answered")
        XCTAssertEqual(count("POST", "/api/users/c2/parental/rules"), 2, "nothing more was sent")
    }

    /// The parent PIN's form: a number pad has no Return, so the arrows above the keyboard are
    /// the way from the PIN to the password and back.
    func testTheArrowsMoveBetweenTheParentPINAndThePassword() {
        guardian()
        launchSignedIn(sections: ["profile"], section: "profile")
        XCTAssertTrue(element("profile.family").waitForExistence(timeout: 20), "Family, for a guardian")
        element("profile.family").tap()
        XCTAssertTrue(element("screen.family").waitForExistence(timeout: 10), "the Family screen")
        let row = element("family.pin")
        if !row.waitForExistence(timeout: 5) || !row.isHittable { scrollUntil(row) }
        row.tap()
        let pin = app.secureTextFields["family.pin.new"], password = app.secureTextFields["family.pin.password"]
        XCTAssertTrue(pin.waitForExistence(timeout: 10), "the PIN's form")
        pin.tap()

        let previous = app.buttons["keyboard.previous"], next = app.buttons["keyboard.next"]
        XCTAssertTrue(next.waitForExistence(timeout: 5), "the arrows show above the number pad")
        XCTAssertFalse(previous.isEnabled, "no field before the PIN")
        next.tap()
        let focused = { (e: XCUIElement) in (e.value(forKey: "hasKeyboardFocus") as? Bool) ?? false }
        waitUntil("the down arrow moved the keyboard to the password") { focused(password) }
        XCTAssertFalse(next.isEnabled, "no field after the password")
        previous.tap()
        waitUntil("the up arrow moved it back to the PIN") { focused(pin) }
    }

    /// 57.07: an admin makes one of the home's accounts restricted (the accounts the home
    /// lists to admins, `GET /api/admin/library-acl`) with a limit, and names a guardian on a
    /// child's page.
    func testAnAdminMakesAnAccountRestrictedAndAddsAGuardian() {
        guardian()
        home.stub("GET", "/api/admin/library-acl",
                  body: #"{"users":[{"id":"u1","username":"tester"},{"id":"c2","username":"Bilal"},{"id":"u3","username":"Omar"},{"id":"u4","username":"Khalid"}],"libraries":[],"grants":[]}"#)
        home.stub("GET", "/api/users/c2/parental", body: Self.account.replacingOccurrences(of: #""access":"guardian""#, with: #""access":"admin""#))
        home.stub("PUT", "/api/users/u3/parental",
                  body: #"{"policy":{"user_id":"u3","max_tier":13,"unrated":"hide","allow_only":false,"version":1},"access":"admin","guardians":[],"signals":[]}"#)
        home.stub("POST", "/api/users/c2/parental/guardians", status: 201, body: #"{"guardian_id":"u4"}"#)
        launchSignedIn(sections: ["profile"], section: "profile")
        XCTAssertTrue(element("profile.family").waitForExistence(timeout: 20), "Family")
        element("profile.family").tap()
        let make = element("family.makeRestricted")
        XCTAssertTrue(make.waitForExistence(timeout: 15), "Make an account restricted, for an admin; the home saw \(home.seen.suffix(6))")
        make.tap()
        XCTAssertTrue(element("restrict.account.u3").waitForExistence(timeout: 10), "the home's other accounts")
        XCTAssertTrue(element("restrict.account.u4").exists)
        XCTAssertFalse(element("restrict.account.u1").exists, "not the admin themself")
        XCTAssertFalse(element("restrict.account.c2").exists, "not one restricted already")
        shot("parental-make-restricted")
        element("restrict.account.u3").tap()
        XCTAssertTrue(element("restrict.tier.13").waitForExistence(timeout: 5), "the limits")
        element("restrict.tier.13").tap()
        waitUntil("the limit sent") { self.count("PUT", "/api/users/u3/parental") == 1 }
        let put = body("PUT", "/api/users/u3/parental")
        XCTAssertEqual(put?["max_tier"] as? Int, 13)
        XCTAssertEqual(put?["version"] as? Int, 0, "a new limit")
        waitUntil("the sheet closes") { !self.element("screen.restrict").exists }

        element("family.child.c2").tap()
        let add = element("child.guardian.add")
        scrollUntil(add)
        XCTAssertTrue(add.waitForExistence(timeout: 10), "Add a guardian, for an admin")
        add.tap()
        XCTAssertTrue(element("child.guardian.add.u4").waitForExistence(timeout: 5), "the home's other accounts")
        XCTAssertFalse(element("child.guardian.add.u1").exists, "not who looks after the child already")
        XCTAssertFalse(element("child.guardian.add.c2").exists, "not the child")
        element("child.guardian.add.u4").tap()
        waitUntil("the guardian sent") { self.count("POST", "/api/users/c2/parental/guardians") == 1 }
        XCTAssertEqual(body("POST", "/api/users/c2/parental/guardians")?["guardian_id"] as? String, "u4")
    }

    // MARK: 57.12

    private static func settings(enabled: Bool, restricted: Int = 0, notice: Bool) -> String {
        #"{"enabled":\#(enabled),"restricted_accounts":\#(restricted),"can_disable":\#(restricted == 0),"child_devices":1,"child_device_notice":\#(notice)}"#
    }

    /// T06, in Arabic: parental controls are off and a signed-in device says a child uses it.
    /// An admin sees the notice in Profile and at the top of Family, mirrored; Set up leads to
    /// Rate libraries, where a lectures library is offered All ages and nothing is saved
    /// until the admin saves it; Dismiss tells the home. The switch turns the feature on, and
    /// off is refused in plain words while an account is restricted. Help says where a
    /// guardian with no iPhone goes.
    func testAnAdminSeesTheChildDeviceNoticeAndSetsUpParentalControlsInArabic() {
        home.parental(#"{"restricted":false}"#)
        home.stub("GET", "/api/admin/library-acl", body: #"{"users":[{"id":"u1","username":"tester"},{"id":"u3","username":"Omar"}],"libraries":[],"grants":[]}"#)
        home.stub("GET", "/api/parental/settings", body: Self.settings(enabled: false, notice: true))
        home.stub("GET", "/api/parental/library-suggestions",
                  body: #"{"libraries":[{"library_id":"lib-docs","name":"Documentaries","tier":null,"suggested_tier":null,"classified":20,"lectures":2},{"library_id":"lib-lectures","name":"Lectures","tier":null,"suggested_tier":0,"classified":40,"lectures":39}]}"#)
        home.stub("PUT", "/api/libraries/lib-lectures/age-tier", status: 204)
        home.stub("POST", "/api/parental/settings/notice/dismiss", body: Self.settings(enabled: false, notice: false))
        launchSignedIn("ar", sections: ["profile"], section: "profile")
        let family = element("profile.family")
        scrollUntil(family)
        XCTAssertTrue(family.waitForExistence(timeout: 20), "Family, for an admin")
        let title = element("family.notice.title")
        XCTAssertTrue(title.waitForExistence(timeout: 15), "the notice, above Family; the home saw \(home.seen.suffix(6))")
        XCTAssertEqual(title.label, "ربما يستخدم طفلٌ Maktaba")
        XCTAssertEqual(element("family.notice.body").label, "يشير جهاز مسجَّل الدخول إلى Maktaba إلى أن طفلًا يستخدمه. اضبط الرقابة الأبوية.")
        // the notice came in above Family and moved it down: brought back into reach
        scrollUntil(family)
        shot("parental-notice-profile")
        family.tap()

        XCTAssertTrue(element("screen.family").waitForExistence(timeout: 10), "the Family screen")
        let setUp = element("family.notice.setUp")
        XCTAssertTrue(setUp.waitForExistence(timeout: 15), "the notice's Set up")
        XCTAssertEqual(element("family.notice.title").label, "ربما يستخدم طفلٌ Maktaba")
        XCTAssertTrue(setUp.label.contains("إعداد"), setUp.label)
        XCTAssertEqual(element("family.notice.dismiss").label, "إغلاق")
        // mirrored: the title sits in the right half of the window, its words end at the right
        let window = app.windows.firstMatch.frame
        XCTAssertGreaterThan(element("family.notice.title").frame.midX, window.midX, "right to left: the notice hugs the right edge")
        XCTAssertGreaterThanOrEqual(setUp.frame.height, 44, "Set up is at least 44 pt tall")
        XCTAssertGreaterThanOrEqual(element("family.notice.dismiss").frame.height, 44, "Dismiss is at least 44 pt tall")
        shot("parental-notice")

        // Set up: Rate libraries, with the lectures library offered All ages and nothing saved yet
        setUp.tap()
        XCTAssertTrue(element("screen.rateLibraries").waitForExistence(timeout: 10), "Rate libraries")
        let lectures = element("family.rate.lib-lectures")
        XCTAssertTrue(lectures.waitForExistence(timeout: 15), "the libraries")
        waitUntil("the suggestion shows") { lectures.label.contains("المقترح") }
        XCTAssertTrue(lectures.label.contains("لكل الأعمار"), "All ages is offered: \(lectures.label)")
        XCTAssertFalse(element("family.rate.lib-docs").label.contains("المقترح"), "nothing is offered for the rest")
        XCTAssertEqual(count("PUT", "/api/libraries/lib-lectures/age-tier"), 0, "nothing is saved until the admin says so")
        shot("parental-rate-suggested")
        let save = element("family.rate.saveSuggested")
        XCTAssertTrue(save.waitForExistence(timeout: 5), "Save suggested ratings")
        save.tap()
        waitUntil("the suggested tier saved") { self.count("PUT", "/api/libraries/lib-lectures/age-tier") == 1 }
        XCTAssertEqual(body("PUT", "/api/libraries/lib-lectures/age-tier")?["tier"] as? Int, 0, "All ages")
        XCTAssertEqual(count("PUT", "/api/libraries/lib-docs/age-tier"), 0, "only what was suggested")
        waitUntil("the row is no longer a suggestion") { !lectures.label.contains("المقترح") }
        app.navigationBars.buttons.firstMatch.tap()

        // Dismiss: the home is told and the notice goes
        let dismiss = element("family.notice.dismiss")
        XCTAssertTrue(dismiss.waitForExistence(timeout: 10), "back in Family")
        dismiss.tap()
        waitUntil("the dismissal sent") { self.count("POST", "/api/parental/settings/notice/dismiss") == 1 }
        // (Profile, behind this sheet, keeps its copy until Family closes: Family's own goes now)
        waitUntil("the notice goes from Family") { !dismiss.exists && !self.element("family.notice.setUp").exists }

        // the switch: on is sent; off is refused while an account is restricted, said plainly
        scrollUntil(element("family.enabled"))
        let toggle = control("family.enabled", .switch)
        XCTAssertTrue(toggle.waitForExistence(timeout: 10), "the switch, for an admin")
        XCTAssertEqual(toggle.value as? String, "0", "off in this home")
        XCTAssertTrue(toggle.label.contains("الرقابة الأبوية"), toggle.label)
        home.stub("PUT", "/api/parental/settings", body: Self.settings(enabled: true, notice: false))
        press(toggle) { self.count("PUT", "/api/parental/settings") >= 1 }
        waitUntil("the switch sent") { self.count("PUT", "/api/parental/settings") == 1 }
        XCTAssertEqual(body("PUT", "/api/parental/settings")?["enabled"] as? Bool, true)
        waitUntil("the switch is on") { toggle.value as? String == "1" }
        home.stub("PUT", "/api/parental/settings", status: 409,
                  body: #"{"type":"https://maktaba.tv/problems/parental-restrictions-exist","title":"conflict","status":409,"code":"restrictions_exist"}"#)
        home.stub("GET", "/api/parental/settings", body: Self.settings(enabled: true, restricted: 1, notice: false))
        press(toggle) { self.count("PUT", "/api/parental/settings") >= 2 }
        let refused = app.alerts.firstMatch
        XCTAssertTrue(refused.waitForExistence(timeout: 10), "the home's refusal is said")
        let plain = "ارفع كل التقييدات قبل إيقاف هذا."
        XCTAssertTrue(refused.label == plain || refused.staticTexts[plain].exists, "in plain words: \(refused.debugDescription)")
        XCTAssertEqual(body("PUT", "/api/parental/settings")?["enabled"] as? Bool, false)
        refused.buttons.firstMatch.tap()
        waitUntil("the switch stays on") { toggle.value as? String == "1" }

        // Help: Screen Time, and Family on the home's web page for a guardian with no iPhone
        let web = element("family.help.web")
        scrollUntil(web)
        XCTAssertTrue(web.waitForExistence(timeout: 5), "Help's line about the web page")
        XCTAssertTrue(web.label.contains("/family"), web.label)
        XCTAssertTrue(element("family.help.screenTime").exists)
        shot("parental-family-switch")

        // Family closes: Profile reads the home again, and its copy of the notice is gone too
        element("family.done").tap()
        XCTAssertTrue(family.waitForExistence(timeout: 10), "back in Profile")
        waitUntil("the notice goes from Profile") { !self.element("family.notice.title").exists }
    }

    /// 57.07 T04: an admin's Rate libraries in Arabic, right to left: each library with the
    /// tier the home has stored, a tier picked from the row's menu sent as the library's
    /// default, and Not rated sent as none.
    func testAnAdminRatesLibrariesInArabic() {
        home.parental(#"{"restricted":false}"#)
        home.stub("GET", "/api/admin/library-acl", body: #"{"users":[{"id":"u1","username":"tester"}],"libraries":[],"grants":[]}"#)
        home.stub("GET", "/api/parental/settings", body: Self.settings(enabled: true, notice: false))
        home.stub("GET", "/api/parental/library-suggestions",
                  body: #"{"libraries":[{"library_id":"lib-docs","name":"Documentaries","tier":13,"suggested_tier":null,"classified":20,"lectures":2},{"library_id":"lib-lectures","name":"Lectures","tier":null,"suggested_tier":null,"classified":4,"lectures":1}]}"#)
        home.stub("PUT", "/api/libraries/lib-docs/age-tier", status: 204)
        home.stub("PUT", "/api/libraries/lib-lectures/age-tier", status: 204)
        launchSignedIn("ar", sections: ["profile"], section: "profile")
        let family = element("profile.family")
        scrollUntil(family)
        XCTAssertTrue(family.waitForExistence(timeout: 20), "Family, for an admin")
        family.tap()
        let rate = element("family.rateLibraries")
        XCTAssertTrue(rate.waitForExistence(timeout: 15), "Rate libraries, an admin's")
        scrollUntil(rate)
        XCTAssertTrue(rate.label.contains("تصنيف المكتبات"), rate.label)
        rate.tap()
        XCTAssertTrue(element("screen.rateLibraries").waitForExistence(timeout: 10), "Rate libraries")
        XCTAssertTrue(app.navigationBars["تصنيف المكتبات"].waitForExistence(timeout: 5), "its title in Arabic")
        let docs = element("family.rate.lib-docs"), lectures = element("family.rate.lib-lectures")
        XCTAssertTrue(docs.waitForExistence(timeout: 15), "the libraries")
        waitUntil("the stored tier shows") { docs.label.contains("13") || docs.label.contains("١٣") }
        XCTAssertFalse(docs.label.contains("المقترح"), "a stored tier is not a suggestion: \(docs.label)")
        waitUntil("a library with no tier says so") { lectures.label.contains("غير مصنَّف") }
        XCTAssertGreaterThanOrEqual(docs.frame.height, 44, "a row is at least 44 pt tall")
        // right to left: the back button is at the right edge
        let window = app.windows.firstMatch.frame
        XCTAssertGreaterThan(app.navigationBars.buttons.firstMatch.frame.midX, window.midX, "mirrored: Back sits at the right")
        shot("parental-rate-libraries")

        // a tier from the row's menu is sent as the library's default
        lectures.tap()
        let allAges = app.buttons["لكل الأعمار"].firstMatch
        XCTAssertTrue(allAges.waitForExistence(timeout: 5), "the tiers, in Arabic")
        XCTAssertTrue(app.buttons["غير مصنَّف"].firstMatch.exists, "and Not rated")
        allAges.tap()
        waitUntil("the tier sent") { self.count("PUT", "/api/libraries/lib-lectures/age-tier") == 1 }
        XCTAssertEqual(body("PUT", "/api/libraries/lib-lectures/age-tier")?["tier"] as? Int, 0, "All ages")
        waitUntil("the row says the new tier") { lectures.label.contains("لكل الأعمار") }

        // Not rated is sent as no tier
        docs.tap()
        let none = app.buttons["غير مصنَّف"].firstMatch
        XCTAssertTrue(none.waitForExistence(timeout: 5), "Not rated")
        none.tap()
        waitUntil("no tier sent") { self.count("PUT", "/api/libraries/lib-docs/age-tier") == 1 }
        let sent = body("PUT", "/api/libraries/lib-docs/age-tier")
        XCTAssertTrue(sent?["tier"] is NSNull, "none: \(String(describing: sent))")
        waitUntil("the row says not rated") { docs.label.contains("غير مصنَّف") }
        XCTAssertEqual(count("PUT", "/api/libraries/lib-lectures/age-tier"), 1, "the other library was left alone")
    }

    /// 57.15: a guardian's Time screen for a child. With no rules it says so and shows what
    /// was watched today; Add a rule opens the editor, which will not save a rule with
    /// neither watching hours nor a daily limit (what makes a rule one the home takes is
    /// MaktabaKit's `ParentalTimeRule.canBeSaved`, with its own tests); a rule with a limit and without one day is
    /// sent as the whole list; the rule the home answers shows in one line; Remove in its
    /// editor sends the list without it.
    func testAGuardianAddsAndRemovesATimeRule() {
        guardian()
        home.stub("PUT", "/api/parental/users/c2/time-rules",
                  body: #"{"rules":[{"id":"t1","days":95,"daily_minutes":75}],"time_zone":"Asia/Riyadh"}"#)
        launchSignedIn(sections: ["profile"], section: "profile")
        XCTAssertTrue(shows(element("profile.family"), within: 20), "Family")
        element("profile.family").tap()
        XCTAssertTrue(shows(element("family.child.c2"), within: 10), "the child")
        element("family.child.c2").tap()
        let time = element("child.time")
        XCTAssertTrue(shows(time, within: 10), "Time, on the child's page")
        scrollUntil(time)
        time.tap()
        XCTAssertTrue(shows(element("time.none"), within: 10), "no rules yet")
        XCTAssertEqual(element("time.none").label, "No time rules. Watching is not limited by time.")
        XCTAssertEqual(element("time.today").label, "Watched today: 25 min")
        XCTAssertTrue(app.staticTexts["Times are in the home's time zone (Asia/Riyadh)."].exists, "whose clock the rules follow")

        element("time.add").tap()
        // the editor: its first row (Sunday). The form is lazy, and on an iPad's sheet the
        // daily limit is below the fold: a row further down is in the tree only once it is
        // scrolled to (`bring`), which is what failed on CI's iPad
        XCTAssertTrue(shows(element("rule.day.0"), within: 10), "the editor")
        XCTAssertTrue(bring("rule.limit", .switch).exists, "the daily limit's switch")
        // every day but Friday (bit 5; the days are the form's first rows)
        flip("rule.day.5")
        // one step up from an hour: 1 hr 15 min a day
        let stepper = bring("rule.minutes", .stepper)
        XCTAssertTrue(stepper.exists, "the daily limit's stepper")
        let up = stepper.buttons["Increment"].firstMatch
        (up.exists ? up : stepper.buttons.element(boundBy: 1)).tap()
        // Save is a row of the form's own, under the library
        let save = bring("rule.save", .button)
        let invalid = element("rule.invalid")
        XCTAssertTrue(save.isEnabled, "a new rule starts with a daily limit: it can be saved")
        XCTAssertFalse(invalid.exists, "nothing to say about a rule that can be saved")
        // neither watching hours nor a daily limit: not a rule. Save is off, says why, and
        // a tap on it sends nothing
        flip("rule.limit")
        waitUntil("Save is off without hours or a limit") { !save.isEnabled }
        XCTAssertEqual(invalid.label, "A rule needs watching hours or a daily limit, and at least one day.")
        XCTAssertGreaterThanOrEqual(save.frame.height, 44, "Save is at least 44 pt tall")
        save.tap()
        flip("rule.limit")
        waitUntil("Save is on again") { save.isEnabled && !invalid.exists }
        XCTAssertEqual(count("PUT", "/api/parental/users/c2/time-rules"), 0, "the tap on Save while it was off sent nothing")
        shot("parental-time-rule-editor")
        save.tap()
        waitUntil("the rules sent") { self.count("PUT", "/api/parental/users/c2/time-rules") == 1 }
        let rules = body("PUT", "/api/parental/users/c2/time-rules")?["rules"] as? [[String: Any]]
        XCTAssertEqual(rules?.count, 1, "the whole list: \(String(describing: rules))")
        XCTAssertEqual(rules?.first?["daily_minutes"] as? Int, 75)
        XCTAssertEqual(rules?.first?["days"] as? Int, 127 & ~(1 << 5), "every day but Friday")
        XCTAssertNil(rules?.first?["slot_start"], "no watching hours were set")
        XCTAssertNil(rules?.first?["library_id"], "every library")
        XCTAssertNil(rules?.first?["id"], "the list replaces the rules: no id is sent")

        // the rule as the home answered it, in one line
        let rule = element("time.rule.t1")
        XCTAssertTrue(shows(rule, within: 10), "the rule the home answered")
        let line = rule.label
        XCTAssertTrue(line.contains("1 hr") && line.contains("15 min"), line)
        XCTAssertFalse(line.contains("Every day"), "not every day: \(line)")
        XCTAssertFalse(element("time.none").exists)
        shot("parental-time-rules")

        // its editor has Remove: the list goes without it
        home.stub("PUT", "/api/parental/users/c2/time-rules", body: #"{"rules":[],"time_zone":"Asia/Riyadh"}"#)
        rule.tap()
        // Remove is the form's last row, below the fold (a row off screen is not in the tree)
        let remove = element("rule.remove")
        scrollUntil(remove)
        XCTAssertTrue(shows(remove, within: 10), "Remove, in an existing rule's editor")
        remove.tap()
        waitUntil("the list sent without the rule") { self.count("PUT", "/api/parental/users/c2/time-rules") == 2 }
        XCTAssertEqual((body("PUT", "/api/parental/users/c2/time-rules")?["rules"] as? [Any])?.count, 0)
        XCTAssertTrue(shows(element("time.none"), within: 10), "no rules again")
    }

    /// Flips the switch `id` and waits until it says so (a row's toggle holds the switch
    /// itself inside it). A tap that changed nothing (it can land on the row's label) is
    /// followed by one on the row's trailing edge, where the switch is drawn.
    /// The control of `type` that `id` names, scrolled onto the screen. The editor's form is
    /// lazy: a row that is off screen (the daily limit and Save on an iPad's sheet) is in the
    /// tree only as an empty element of type Other carrying the identifier, or not at all, so
    /// the control is looked for by its type and the form is moved in short drags (a full
    /// swipe down at the top would pull the sheet away) down the form, then back up.
    @discardableResult
    private func bring(_ id: String, _ type: XCUIElement.ElementType) -> XCUIElement {
        let wanted = app.descendants(matching: type)[id].firstMatch
        let window = app.windows.firstMatch
        func drag(from: CGFloat, to: CGFloat) {
            window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: from))
                .press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: to)))
        }
        if met(2, { wanted.exists && wanted.isHittable }) { return wanted }
        for _ in 0 ..< 5 {
            drag(from: 0.62, to: 0.38)
            if wanted.exists && wanted.isHittable { return wanted }
        }
        for _ in 0 ..< 10 {
            drag(from: 0.38, to: 0.62)
            if wanted.exists && wanted.isHittable { return wanted }
        }
        // not found by its type: whatever shape the identifier has (the assertion names it)
        return control(id, type, within: 2)
    }

    private func flip(_ id: String) {
        let row = bring(id, .switch)
        XCTAssertTrue(row.exists, "the switch \(id)")
        let inner = row.switches.firstMatch
        let control = inner.exists ? inner : row
        let before = control.value as? String
        XCTAssertNotNil(before, "the switch \(id) says whether it is on")
        func changed() -> Bool { (control.value as? String) != before }
        control.tap()
        if !met(2, changed) {
            let rightToLeft = language == "ar"
            row.coordinate(withNormalizedOffset: CGVector(dx: rightToLeft ? 0.08 : 0.92, dy: 0.5)).tap()
        }
        waitUntil("the switch \(id) changed from \(before ?? "nothing")", timeout: 5, changed)
    }

    /// A play-only sign-in through Maktaba Cloud (`cloud_scope: play` in who-am-I): Family
    /// says up front that nothing can be changed here, and its controls are disabled, before
    /// the home has refused anything.
    func testAPlayOnlyCloudSignInSeesFamilyWithItsControlsDisabled() {
        guardian()
        home.stub("GET", "/api/auth/me",
                  body: #"{"user_id":"u1","is_admin":false,"libraries":[],"id":"u1","username":"tester","user":{"id":"u1","username":"tester","is_admin":false,"must_change_password":false},"home_name":"UI Test Home","cloud_scope":"play"}"#)
        launchSignedIn(sections: ["profile"], section: "profile")
        XCTAssertTrue(element("profile.family").waitForExistence(timeout: 20), "Family, for a guardian")
        element("profile.family").tap()
        XCTAssertTrue(element("family.readOnly").waitForExistence(timeout: 10), "why nothing can be changed")
        XCTAssertEqual(element("family.readOnly").label, "Connect at home, or ask an admin for manage access, to change this.")
        XCTAssertTrue(element("family.request.r1").waitForExistence(timeout: 10), "the request still shows")
        XCTAssertFalse(element("family.request.approve.r1").isEnabled, "Approve is disabled")
        XCTAssertFalse(element("family.request.deny.r1").isEnabled, "Deny is disabled")
        shot("parental-family-play-only")

        element("family.child.c2").tap()
        XCTAssertTrue(element("child.allowed").waitForExistence(timeout: 10), "the child's page still opens")
        XCTAssertTrue(element("family.readOnly").exists, "and says the same")
        XCTAssertFalse(element("child.allowOnly").isEnabled, "the limit is disabled")
        element("child.allowed").tap()
        XCTAssertTrue(element("rules.add").waitForExistence(timeout: 10), "the rules still show")
        XCTAssertFalse(element("rules.add").isEnabled, "Add is disabled")
        XCTAssertEqual(count("POST", "/api/parental/requests/r1/approve"), 0, "nothing was sent")
        XCTAssertEqual(count("PUT", "/api/users/c2/parental"), 0)
    }

    // MARK: 57.15

    private func timeOver(_ next: String = "{{now+3600}}") -> String {
        #"{"type":"https://maktaba.tv/problems/parental-time","title":"forbidden","status":403,"detail":"this account's watching time is over for now","code":"parental_time","reason":"limit_reached","next_allowed_at":"\#(next)"}"#
    }

    /// T02: the home answers `parental-time` to a progress post mid-video: the video stops,
    /// the time's-up screen shows when watching opens again, and no stream is asked for again.
    func testTimeUpMidVideoStopsAndIsNotTriedAgain() {
        home.parental(Self.child, time: #"{"allowed":true,"limited":true,"remaining_seconds":600,"slot_ends_at":null,"next_allowed_at":null,"now":"{{now}}"}"#)
        launchSignedIn(sections: ["home"], open: "watch/v1@30")
        XCTAssertTrue(element("screen.watch").waitForExistence(timeout: 20), "the player")
        waitUntil("the stream opened", timeout: 30) { self.count("POST", "/api/stream/sessions") >= 1 }
        XCTAssertTrue(element("time.left").waitForExistence(timeout: 30), "ten minutes left shows over the video")
        // time runs out: the next heartbeat is refused
        home.stub("GET", "/api/me/parental/time", body: #"{"allowed":false,"limited":true,"reason":"limit_reached","remaining_seconds":0,"slot_ends_at":null,"next_allowed_at":"{{now+3600}}","now":"{{now}}"}"#)
        home.stub("POST", "/api/stream/sessions/ss-1/progress", status: 403, body: timeOver())
        XCTAssertTrue(element("timeUp.title").waitForExistence(timeout: 40), "the time's-up screen")
        XCTAssertEqual(element("timeUp.title").label, "Time's up for today")
        XCTAssertTrue(element("timeUp.next").label.hasPrefix("You can watch again at "), element("timeUp.next").label)
        XCTAssertTrue(element("timeUp.saved").exists, "where the video stopped")
        XCTAssertEqual(element("timeUp.ask").label, "Ask a parent for more time")
        shot("parental-time-up")
        let opened = count("POST", "/api/stream/sessions")
        RunLoop.current.run(until: Date().addingTimeInterval(12))
        XCTAssertEqual(count("POST", "/api/stream/sessions"), opened, "not tried again")
        XCTAssertTrue(element("timeUp.title").exists)
        leavePlayer(by: element("timeUp.back"), player: element("timeUp.title"), "Back leaves the player")
        XCTAssertTrue(element("screen.home").waitForExistence(timeout: 10), "Back leaves the player")
    }

    /// The stream sent no progress for a minute (a long pause; the home answers the next post
    /// `parental-time` with `no_heartbeat`): that is not time's up. The stream is opened
    /// again, once, and the video plays on.
    func testAMissedHeartbeatOpensTheStreamAgainAndPlaysOn() {
        home.parental(Self.child, time: #"{"allowed":true,"limited":true,"remaining_seconds":3600,"slot_ends_at":null,"next_allowed_at":null,"now":"{{now}}"}"#)
        launchSignedIn(sections: ["home"], open: "watch/v1@30")
        XCTAssertTrue(element("screen.watch").waitForExistence(timeout: 20), "the player")
        waitUntil("the stream opened", timeout: 30) { self.count("POST", "/api/stream/sessions") == 1 }
        waitUntil("it plays", timeout: 30) { (self.element("player.surface").value as? String ?? "").contains("playing=true") }
        home.stub("POST", "/api/stream/sessions/ss-1/progress", status: 403,
                  body: #"{"type":"https://maktaba.tv/problems/parental-time","title":"forbidden","status":403,"code":"parental_time","reason":"no_heartbeat"}"#)
        waitUntil("the stream is opened again", timeout: 40) { self.count("POST", "/api/stream/sessions") == 2 }
        // the new stream's posts are taken
        home.stub("POST", "/api/stream/sessions/ss-1/progress", status: 204)
        XCTAssertFalse(element("timeUp.title").exists, "a missed heartbeat is not time's up")
        waitUntil("it plays on", timeout: 30) {
            self.element("player.surface").exists && (self.element("player.surface").value as? String ?? "").contains("playing=true")
        }
        RunLoop.current.run(until: Date().addingTimeInterval(12))
        XCTAssertEqual(count("POST", "/api/stream/sessions"), 2, "opened again once")
        XCTAssertFalse(element("timeUp.title").exists)
        XCTAssertFalse(element("player.error").exists)
    }

    /// T02 in Arabic, at the start: the home refuses the stream itself.
    func testTimeUpAtTheStartInArabic() {
        home.parental(Self.child, time: #"{"allowed":false,"limited":true,"reason":"outside_slot","remaining_seconds":0,"slot_ends_at":null,"next_allowed_at":"{{now+3600}}","now":"{{now}}"}"#)
        home.stub("POST", "/api/stream/sessions", status: 403,
                  body: #"{"type":"https://maktaba.tv/problems/parental-time","status":403,"code":"parental_time","reason":"outside_slot","next_allowed_at":"{{now+3600}}"}"#)
        launchSignedIn("ar", sections: ["home"], open: "watch/v1")
        XCTAssertTrue(element("timeUp.title").waitForExistence(timeout: 30), "the time's-up screen")
        XCTAssertEqual(element("timeUp.title").label, "لم يحن وقت المشاهدة بعد")
        XCTAssertTrue(element("timeUp.next").label.hasPrefix("يمكنك المشاهدة مجددًا عند"), element("timeUp.next").label)
        XCTAssertEqual(element("timeUp.ask").label, "اطلب من أحد والديك وقتًا إضافيًا")
        XCTAssertEqual(count("POST", "/api/stream/sessions"), 1, "asked once")
        // Ask for more time (57.06): the minutes asked for go as a `time` request
        home.stub("POST", "/api/me/parental/requests", status: 201,
                  body: #"{"request":{"id":"r9","child_id":"u1","subject_kind":"time","subject_id":"30","minutes":30,"status":"pending","created_at":"{{now}}","expires_at":"{{now+3600}}"}}"#)
        XCTAssertTrue(element("timeUp.askMore").waitForExistence(timeout: 10), "Ask for more time")
        element("timeUp.askMore").tap()
        waitUntil("the time request sent") { self.count("POST", "/api/me/parental/requests") == 1 }
        XCTAssertEqual(body("POST", "/api/me/parental/requests")?["subject_kind"] as? String, "time")
        XCTAssertEqual(body("POST", "/api/me/parental/requests")?["subject_id"] as? String, "30")
        XCTAssertTrue(element("timeUp.askLine").waitForExistence(timeout: 10), "the request's line")
        shot("parental-time-up")
    }

    /// The time left today on Home in its last 15 minutes.
    func testHomeShowsTheTimeLeft() {
        home.parental(Self.child, time: #"{"allowed":true,"limited":true,"remaining_seconds":720,"slot_ends_at":null,"next_allowed_at":null,"now":"{{now}}"}"#)
        launchSignedIn(sections: ["home"])
        XCTAssertTrue(element("time.left").waitForExistence(timeout: 30), "the time left")
        XCTAssertTrue(element("time.left").label.hasSuffix("left today"), element("time.left").label)
        shot("parental-time-left")
    }

    // MARK: 57.10

    /// T07: a channel whose programme now is above the limit shows the slate and does not play.
    func testAChannelAboveTheLimitShowsTheSlate() {
        home.parental(Self.child)
        home.stub("GET", "/api/channels/ch-1/access", body: #"{"channel_id":"ch-1","restricted":true,"allowed":false,"until":null}"#)
        launchSignedIn(sections: ["home", "live"], open: "channel/ch-1")
        XCTAssertTrue(element("live.slate").waitForExistence(timeout: 30), "the slate")
        XCTAssertEqual(element("live.slate.text").label,
                       "Not available right now. This channel comes back when the next programme starts.")
        XCTAssertFalse(home.seen.contains("POST /api/tv/remote/tune"), "nothing was tuned")
        shot("parental-live-slate")
    }

    /// The home's streaming refuses the programme itself (403 `restricted`, reason
    /// `programme`) although the access answer said it may be watched (it came just before
    /// the programme changed, or this device's clock is off): the slate at once, not an error.
    func testAChannelWhoseStreamTheHomeRefusesForItsProgrammeShowsTheSlate() {
        home.parental(Self.child)
        home.stub("GET", "/api/channels/ch-1/access", body: #"{"channel_id":"ch-1","restricted":true,"allowed":true,"until":null}"#)
        home.stub("GET", "/stream/channel/ch-1/index.m3u8", status: 403,
                  body: #"{"type":"https://maktaba.tv/problems/parental-restricted","title":"forbidden","status":403,"detail":"not available right now","code":"restricted","reason":"programme","retry_at":"{{now+1800}}"}"#)
        launchSignedIn(sections: ["home", "live"], open: "channel/ch-1")
        XCTAssertTrue(element("live.slate").waitForExistence(timeout: 40), "the slate; the home saw \(home.seen.suffix(8))")
        XCTAssertEqual(element("live.slate.text").label,
                       "Not available right now. This channel comes back when the next programme starts.")
        XCTAssertTrue(home.seen.contains("GET /stream/channel/ch-1/index.m3u8"), "the channel was asked for, and refused")
        XCTAssertFalse(element("live.player.error").exists, "not an error")
        let asked = count("GET", "/stream/channel/ch-1/index.m3u8")
        RunLoop.current.run(until: Date().addingTimeInterval(8))
        XCTAssertEqual(count("GET", "/stream/channel/ch-1/index.m3u8"), asked, "not asked for again at once")
        XCTAssertTrue(element("live.slate").exists)
    }

    /// The same when the channel opens before the home said the account has a limit (the
    /// first moments after sign-in): nothing starts until the home has said, then the slate.
    /// It used to start as for an account with no limit, and never showed the slate.
    func testAChannelOpenedBeforeTheLimitIsKnownStillShowsTheSlate() {
        home.parental(Self.child)
        home.stub("GET", "/api/channels/ch-1/access", body: #"{"channel_id":"ch-1","restricted":true,"allowed":false,"until":null}"#)
        home.delay("GET", "/api/me/parental", by: 5)
        launchSignedIn(sections: ["home", "live"], open: "channel/ch-1")
        XCTAssertTrue(element("live.slate").waitForExistence(timeout: 40), "the slate, once the home said the limit")
        XCTAssertFalse(home.seen.contains("GET /api/tv/info"), "the channel was not started before the home said: \(home.seen)")
        XCTAssertFalse(home.seen.contains("POST /api/tv/remote/tune"), "nothing was tuned")
    }

    /// The same when the home is slow to say it has channels (a loaded iPad runner): the
    /// shell shows without Live TV after its wait, the channel opens on the first section's
    /// stack, and when Live TV's section comes the channel goes there with it. It used to
    /// stay behind on Home's stack, under Live TV's first screen.
    func testAChannelOpenedBeforeLiveTVShowsGoesWithItAndShowsTheSlate() {
        home.parental(Self.child)
        home.stub("GET", "/api/channels/ch-1/access", body: #"{"channel_id":"ch-1","restricted":true,"allowed":false,"until":null}"#)
        // longer than the shell waits for the answer (`LiveSectionGate.patience`, 3 s)
        home.delay("GET", "/api/channels/now", by: 6)
        launchSignedIn(sections: ["home", "live"], open: "channel/ch-1")
        waitUntil("the home said it has channels", timeout: 40) { self.home.seen.contains("GET /api/channels/now") }
        // past the move to Live TV: the slate is there after it, not only before
        RunLoop.current.run(until: Date().addingTimeInterval(8))
        XCTAssertTrue(element("live.slate").waitForExistence(timeout: 20), "the slate, after Live TV's section showed")
        XCTAssertEqual(element("live.slate.text").label,
                       "Not available right now. This channel comes back when the next programme starts.")
        XCTAssertFalse(home.seen.contains("POST /api/tv/remote/tune"), "nothing was tuned")
    }
}
