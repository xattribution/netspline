import XCTest

/// What PhoneTests and PadTests share: finding things on the screen, pictures, and signing in.
@MainActor class AppTests: XCTestCase {
    let server = URL(string: "https://localhost:48824")!
    let password = "correct horse battery"
    let app = XCUIApplication()

    override func setUp() async throws {
        continueAfterFailure = false
        // Xcode reads what the system writes to the log for each thing a test looks at. On a slow Mac it
        // falls behind, the app waits for it, and a test ends with "Timed out while evaluating UI query".
        app.launchEnvironment["OS_ACTIVITY_MODE"] = "disable"
        app.launchEnvironment["OS_ACTIVITY_DT_MODE"] = "NO"
    }

    func see(_ e: XCUIElement, _ seconds: Double = 20, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        XCTAssertTrue(e.waitForExistence(timeout: seconds), "never seen: \(e)", file: file, line: line)
        return e
    }

    func picture(_ name: String) {
        let s = XCUIDevice.shared.hinge == nil ? XCUIScreen.main.screenshot() : app.screenshot() // a Duo has two screens, and only one is on
        let i = s.image
        // drawn anew, or one of an iPad held across lies on its side
        let a = i.imageOrientation == .up ? XCTAttachment(screenshot: s) : XCTAttachment(image: UIGraphicsImageRenderer(size: i.size).image { _ in i.draw(at: .zero) })
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    func row(_ name: String) -> XCUIElement { app.collectionViews.cells.containing(NSPredicate(format: "label CONTAINS %@", name)).firstMatch }

    func says(_ e: XCUIElement, _ any: [String]) -> XCUIElement {
        e.descendants(matching: .any).matching(NSCompoundPredicate(orPredicateWithSubpredicates: any.map { NSPredicate(format: "label CONTAINS %@", $0) })).firstMatch
    }

    /// A list only has the rows near the screen.
    func find(_ name: String) -> XCUIElement {
        _ = app.collectionViews.cells.firstMatch.waitForExistence(timeout: 20)
        let one = app.collectionViews.buttons[name].firstMatch // side by side on a wide screen
        for _ in 0..<12 where !(one.exists ? one : row(name)).isHittable { app.swipeUp(velocity: .slow) }
        return one.exists ? one : see(row(name))
    }

    /// Every tap of a person who adds this device to a server of their own.
    var taps = 0
    func tap(_ e: XCUIElement, _ seconds: Double = 20) {
        see(e, seconds).tap()
        taps += 1
    }

    /// Typing by a test takes the keyboard off the screen for a second or two. What is centered above
    /// it moves when it comes back, and a tap in between lands beside the button.
    func settle() {
        let k = app.keyboards.firstMatch
        for _ in 0..<40 where !k.exists || k.frame.maxY > app.frame.maxY + 1 { usleep(200_000) }
        sleep(1)
    }

    /// Typing fails while no field has the keys, and on a slow Mac one gets them a moment after it was tapped.
    private func keys(_ f: XCUIElement, _ seconds: Double = 5) -> Bool {
        let end = Date(timeIntervalSinceNow: seconds)
        while (f.value(forKey: "hasKeyboardFocus") as? Bool) != true {
            guard Date() < end else { return false }
            usleep(300_000)
        }
        return true
    }

    /// The page may be slower than the test. What is typed then lands in the other field, or keys get
    /// lost. So each field is looked at after typing, and typed again from the start if it isn't right.
    private func fill(_ name: XCUIElement, _ pass: XCUIElement) {
        let said = { (f: XCUIElement) in f.value as? String ?? "" }
        let named = { said(name) == "mara" }, passed = { said(pass).count == self.password.count } // it says a dot for each letter
        func soon(_ f: () -> Bool) -> Bool {
            for _ in 0..<8 where !f() { usleep(500_000) }
            return f()
        }
        func type(_ s: String, _ f: XCUIElement) {
            for _ in 0..<4 where !said(f).isEmpty && said(f) != f.placeholderValue {
                app.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: said(f).count + 2))
                sleep(1)
            }
            app.typeText(s)
        }
        for _ in 0..<5 {
            if !named() {
                name.tap()
                guard keys(name) else { continue }
                type("mara", name)
            }
            if soon(named), !passed() {
                if !keys(name, 1) { name.tap() }
                guard keys(name) else { continue }
                app.typeText("\t") // the keyboard may cover the next field
                if !keys(pass, 3) { pass.tap() }
                guard keys(pass) else { continue }
                type(password, pass)
            }
            if soon({ named() && passed() }) { return }
            print("FIELDS", said(name), said(pass))
        }
        XCTFail("the page has “\(said(name))” and “\(said(pass))”")
    }

    /// From the first screen to the files, on a server of their own.
    func signIn() {
        app.launch()
        picture("1 sign in")
        tap(app.buttons["Use my own server"].firstMatch)
        let f = see(app.textFields["Server address"])
        for _ in 0..<3 where !keys(f, 10) { f.tap() } // it has the keys by itself, a moment later on a slow Mac
        f.typeText("127.0.0.1:1\n") // nobody there
        _ = see(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'No server found at 127.0.0.1:1.'")).firstMatch, 10)
        XCTAssertFalse(app.webViews.firstMatch.exists)
        XCTAssertFalse(app.alerts.firstMatch.exists)
        picture("1 no server")
        f.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 11) + "localhost:48824")
        settle()
        tap(app.buttons["Use This Server"])
        _ = see(app.buttons["Continue with Google"])
        picture("1 ways in")
        tap(app.buttons["Sign in with a password"])
        tap(XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons["Continue"])
        let web = see(app.webViews.firstMatch, 120), add = web.buttons["Add this device"] // long on a simulator that was just started
        if !add.waitForExistence(timeout: 8) { // else the page still knows her
            _ = see(web.textFields.firstMatch, 120) // its first page took 50 seconds once
            fill(web.textFields.firstMatch, web.secureTextFields.firstMatch)
            app.typeText("\n")
            let offer = app.buttons["Not Now"] // the system offers to save the password, over the page
            for _ in 0..<90 where !add.exists && !offer.exists { sleep(1) } // a crowded Mac took 34 seconds to sign her in
            if offer.waitForExistence(timeout: 25) { offer.tap() } // it may come a while after the page
        }
        _ = see(add)
        picture("2 the server's page")
        tap(add)
        // no digits, no question, nobody to approve it: the next thing is the files
        let files = app.collectionViews.cells.firstMatch, asks = app.staticTexts.matching(NSPredicate(format: "label CONTAINS[c] 'digits' OR label CONTAINS[c] 'approve this'")).firstMatch
        for _ in 0..<60 where !files.exists {
            XCTAssertFalse(asks.exists, "it asks for more")
            usleep(300_000)
        }
        _ = see(files)
        picture("4 files")
        print("TAPS", taps)
        XCTAssertEqual(taps, 5)
    }
}
