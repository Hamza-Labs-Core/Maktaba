import XCTest

/// The sign-in form from the keyboard (each field needs a Next key to the next field):
/// Return on the username moves the keyboard to the password, the password is in sight above
/// the on-screen keyboard, and Return on the password signs in. The mock home refuses the
/// password; what is checked is that it was sent.
///
/// The on-screen keyboard is the one measured (`app.keyboards`, its frame), and a missing one
/// fails here instead of the field passing as "above" the screen's edge. CI's simulators keep
/// the software keyboard up (`.github/workflows/_apple-apps.yml`: no hardware keyboard, no
/// minimizing it while keys are typed). Its shots are of the whole screen: the keyboard is a
/// window of its own, which the app's screenshot leaves out.
final class PlayerSignInKeyboardUITests: PlayerUITestCase {
    func testReturnMovesToThePasswordThenSignsIn() {
        returnMovesToThePasswordThenSignsIn()
    }

    /// At AX3 the brand and the method picker push the password down to where the keyboard
    /// rises: it is in sight only once the form has scrolled it up (`keepsFocusInView`).
    func testThePasswordScrollsAboveTheKeyboardAtALargeTextSize() {
        returnMovesToThePasswordThenSignsIn(extra: Self.ax3Text, shotName: "signin-keyboard-password-ax3")
    }

    /// The arrows above the keyboard go from field to field: down to the password, up to the
    /// username, each dimmed where there is no field further.
    func testTheArrowsAboveTheKeyboardMoveBetweenTheFields() {
        launch()
        let field = app.textFields["picker.address"]
        XCTAssertTrue(element("start.brand").waitForExistence(timeout: 20), "the start screen")
        if !field.waitForExistence(timeout: 2) { scrollUntil(field) }
        field.typeExactly(home.url, in: app)
        field.typeText("\n")

        let user = app.textFields["signin.username"], password = app.secureTextFields["signin.password"]
        XCTAssertTrue(user.waitForExistence(timeout: 10), "the sign-in screen")
        if !user.isHittable { scrollUntil(user) }
        user.typeExactly("tester", in: app)

        let previous = app.buttons["keyboard.previous"], next = app.buttons["keyboard.next"]
        XCTAssertTrue(next.waitForExistence(timeout: 5), "the arrows show above the keyboard")
        XCTAssertFalse(previous.isEnabled, "no field before the username")
        shot("signin-keyboard-arrows", wholeScreen: true)
        next.tap()
        XCTAssertTrue(hasFocus(password), "the down arrow moved the keyboard to the password")
        assertAboveTheKeyboard(password, file: #filePath, line: #line)
        XCTAssertTrue(waitUntil(timeout: 5) { !next.isEnabled && previous.isEnabled }, "no field after the password")
        previous.tap()
        XCTAssertTrue(hasFocus(user), "the up arrow moved the keyboard back to the username")
        XCTAssertEqual(user.value as? String, "tester", "what was typed stays")
    }

    /// The cloud's sign-in has the arrows too, and Advanced's address is one field more.
    func testTheArrowsReachTheCloudsAddressOnceAdvancedShowsIt() {
        launch()
        XCTAssertTrue(element("start.brand").waitForExistence(timeout: 20), "the start screen")
        let cloud = element("picker.cloud")
        if !cloud.waitForExistence(timeout: 2) || !cloud.isHittable { scrollUntil(cloud) }
        cloud.tap()
        let email = app.textFields["cloud.email"], password = app.secureTextFields["cloud.password"]
        XCTAssertTrue(email.waitForExistence(timeout: 10), "the cloud's sign-in")
        email.typeExactly("tester@example.com", in: app)

        let previous = app.buttons["keyboard.previous"], next = app.buttons["keyboard.next"]
        XCTAssertTrue(next.waitForExistence(timeout: 5), "the arrows show above the keyboard")
        next.tap()
        XCTAssertTrue(hasFocus(password), "the down arrow moved the keyboard to the password")
        XCTAssertTrue(waitUntil(timeout: 5) { !next.isEnabled }, "no field after the password")

        // the row beside the arrows takes its taps with the keyboard still up
        let advanced = element("cloud.advanced")
        if !advanced.isHittable { scrollUntil(advanced) }
        shot("cloud-keyboard-arrows", wholeScreen: true)
        // else the tap says nothing of a row beside the arrows: a scroll may have put them away
        XCTAssertTrue(app.keyboards.firstMatch.exists && next.exists && advanced.isHittable, "Advanced beside the keyboard's arrows")
        advanced.tap()
        let address = app.textFields["cloud.address"]
        // under the keyboard at first: a form lists only the rows in sight
        if !address.waitForExistence(timeout: 2) { scrollUntil(address) }
        XCTAssertTrue(address.exists, "Advanced shows the address")
        // the scroll or the tap may have put the keyboard away
        if !next.exists { password.tap() }
        XCTAssertTrue(waitUntil(timeout: 5) { next.exists && next.isEnabled }, "the address is after the password")
        next.tap()
        XCTAssertTrue(hasFocus(address), "the down arrow moved the keyboard to the address")
        previous.tap()
        XCTAssertTrue(hasFocus(password), "the up arrow moved it back to the password")
    }

    private func returnMovesToThePasswordThenSignsIn(extra: [String] = [], shotName: String = "signin-keyboard-password",
                                                    file: StaticString = #filePath, line: UInt = #line) {
        launch(extra: extra)
        let field = app.textFields["picker.address"]
        XCTAssertTrue(element("start.brand").waitForExistence(timeout: 20), "the start screen", file: file, line: line)
        if !field.waitForExistence(timeout: 2) { scrollUntil(field) }
        field.typeExactly(home.url, in: app)
        // Return on the address connects (its key says Go)
        field.typeText("\n")

        home.stub("POST", "/api/auth/login", status: 401, body: #"{"title":"invalid credentials"}"#)
        let user = app.textFields["signin.username"]
        XCTAssertTrue(user.waitForExistence(timeout: 10), "the sign-in screen", file: file, line: line)
        if !user.isHittable { scrollUntil(user) }
        user.typeExactly("tester", in: app)
        user.typeText("\n")

        let password = app.secureTextFields["signin.password"]
        XCTAssertTrue(hasFocus(password), "Return on the username moved the keyboard to the password", file: file, line: line)
        assertAboveTheKeyboard(password, file: file, line: line)
        shot(shotName, wholeScreen: true)

        // the password already has the keyboard (typeExactly taps only a field that has not)
        password.typeExactly("not-the-password", in: app, secure: true)
        password.typeText("\n")
        XCTAssertTrue(element("signin.problem").waitForExistence(timeout: 10), "Return on the password signed in (refused)",
                      file: file, line: line)
        XCTAssertTrue(home.seen.contains("POST /api/auth/login"), "the sign-in was sent", file: file, line: line)
    }

    /// The on-screen keyboard is up (a full keyboard, not a hardware keyboard's minimized
    /// bar), and `e` lies wholly on the screen above the keyboard's top edge once the form has
    /// scrolled to it. Fails, with both frames, when the keyboard never shows or `e` stays
    /// under it.
    private func assertAboveTheKeyboard(_ e: XCUIElement, timeout: TimeInterval = 5, file: StaticString, line: UInt) {
        let keyboard = app.keyboards.firstMatch
        XCTAssertTrue(keyboard.waitForExistence(timeout: 5),
                      "the on-screen keyboard shows (the simulator has no hardware keyboard)", file: file, line: line)
        let screen = app.windows.firstMatch.frame
        var kb = CGRect.null, field = CGRect.null
        let end = Date().addingTimeInterval(timeout)
        repeat {
            kb = keyboard.exists ? keyboard.frame : .null
            field = e.exists ? e.frame : .null
            let up = !kb.isNull && kb.height >= Self.fullKeyboard && kb.minY < screen.maxY
            if up, !field.isNull, !field.isEmpty, field.minY >= screen.minY, field.maxY <= kb.minY {
                // in the test's log (the CI report): what was measured
                print("\(e.identifier) at \(field), above the on-screen keyboard at \(kb) (screen \(screen))")
                return
            }
            RunLoop.current.run(until: Date().addingTimeInterval(0.25))
        } while Date() < end
        XCTFail("\(e.identifier) at \(field) is not above the on-screen keyboard at \(kb) (screen \(screen))",
                file: file, line: line)
    }

    /// The least height of a full on-screen keyboard (an iPhone's is some 290 pt, an iPad's
    /// more); a hardware keyboard's minimized bar is far less.
    private static let fullKeyboard: CGFloat = 150

    private func hasFocus(_ e: XCUIElement, timeout: TimeInterval = 5) -> Bool {
        let focused = NSPredicate(format: "hasKeyboardFocus == true")
        return XCTWaiter().wait(for: [XCTNSPredicateExpectation(predicate: focused, object: e)], timeout: timeout) == .completed
    }
}
