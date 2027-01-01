import XCTest

/// The app on an iPad against the server of test-server.sh, as a person uses it. simulator.sh
/// starts both. Each test starts the app anew, and all but the first need its sign-in.
@MainActor final class PadTests: AppTests {
    override func tearDown() async throws { XCUIDevice.shared.orientation = .portrait }

    /// Waits until the window has turned too. A slow Mac takes seconds for it.
    private func turn(_ o: UIDeviceOrientation) {
        XCUIDevice.shared.orientation = o
        wait("the window turned") { (self.app.frame.width > self.app.frame.height) == o.isLandscape }
        sleep(1)
    }

    /// Held across, where the sidebar is open by itself.
    private func start() {
        app.launch()
        turn(.landscapeLeft)
        see(side("Files"), 40).tap()
        let back = app.navigationBars.buttons["BackButton"].firstMatch
        for _ in 0..<5 { // a window comes back where it was
            guard back.waitForExistence(timeout: 2) else { break }
            back.tap()
            sleep(1)
        }
    }

    /// A tap shows a file beside the list, and the button there shows it over the whole window.
    private func open(_ name: String) {
        see(row(name)).tap()
        see(app.buttons["Full Screen"].firstMatch).tap()
        _ = see(bar((name as NSString).deletingPathExtension), 40)
    }

    private func wait(_ what: String, _ seconds: Double = 20, file: StaticString = #filePath, line: UInt = #line, _ f: () -> Bool) {
        let end = Date(timeIntervalSinceNow: seconds)
        while !f() {
            guard Date() < end else { return XCTFail("never happened: \(what)", file: file, line: line) }
            usleep(300_000)
        }
    }

    /// A place in the sidebar. A heading can be called the same and stands further down.
    private func side(_ name: String) -> XCUIElement { app.collectionViews.cells.matching(NSPredicate(format: "label == %@ OR label BEGINSWITH %@", name, name + ",")).firstMatch }

    /// The page's title says that it is there. The sidebar has the same word.
    private func go(_ name: String) {
        see(side(name)).tap()
        _ = see(app.navigationBars[name].firstMatch)
    }

    /// A line on the page, not one of the sidebar.
    private func line(_ name: String) -> XCUIElement {
        let edge = app.frame.width > app.frame.height ? side("Files").frame.maxX : 0
        let all = app.collectionViews.cells.containing(NSPredicate(format: "label CONTAINS %@", name)).allElementsBoundByIndex
        return all.first { $0.exists && $0.frame.minX >= edge } ?? row(name)
    }

    private func bar(_ name: String) -> XCUIElement { app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS %@", name)).firstMatch }

    func test1SignIn() { signIn() }

    func test2OpenAFolderAndAFile() {
        start()
        find("Photos").tap()
        see(row("Canada 2026")).tap()
        _ = see(row("Route.txt"))
        sleep(2)
        picture("20 a folder")
        open("Route.txt")
        sleep(10) // Quick Look takes long on a slow Mac, and this is for the picture
        picture("21 a file")

        // of another device, from the sidebar
        app.terminate()
        start()
        see(side("Studio")).tap()
        find("Drawings").tap()
        open("Red roof.txt")
    }

    func test3ShareALink() async throws {
        start()
        find("Documents").tap()
        see(row("Budget 2027.txt")).press(forDuration: 1.2)
        see(app.buttons["Share Link"].firstMatch).tap()
        let make = see(app.buttons["Make Link"].firstMatch)
        wait("nobody looked for a link it has") { make.isEnabled } // until then a tap does nothing
        make.tap()
        let at = see(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'localhost:48824/s/'")).firstMatch)
        picture("30 the link")
        let page = try await Person(server: server).look(URL(string: "https://" + at.label + "/raw")!)
        XCTAssertEqual(page.code, 200)
        XCTAssertEqual(page.page, "income 12, rent 9\n")
        see(app.buttons["Done"].firstMatch).tap()
        go("Links")
        _ = see(row("Budget 2027.txt"))
        picture("31 links")
    }

    /// What is open stays open, and the sidebar makes room when the iPad is held upright.
    func test4Turn() {
        start()
        find("Photos").tap()
        see(row("Canada 2026")).tap()
        _ = see(row("Route.txt"))
        turn(.portrait)
        XCTAssertTrue(bar("Canada 2026").exists, "the folder closed")
        wait("the sidebar closed") { !self.side("Settings").isHittable }
        picture("40 a folder upright")
        open("Route.txt")
        turn(.landscapeRight)
        XCTAssertTrue(bar("Route").exists, "the file closed")
        sleep(10)
        picture("41 a file turned")
        app.terminate()
        start()
        XCTAssertTrue(side("Settings").isHittable, "the sidebar didn't come back")
    }

    func test5Settings() {
        start()
        go("Settings")
        _ = see(app.staticTexts["This iPad"].firstMatch)
        _ = see(says(line("Name"), ["iPad"]))
        picture("50 settings")
        see(line("Photo Backup")).tap()
        _ = see(app.navigationBars["Photo Backup"].firstMatch)
        XCTAssertEqual(see(app.switches["Photo Backup"].firstMatch).value as? String, "0")
        picture("51 photo backup")
        app.navigationBars.buttons["BackButton"].firstMatch.tap()
        see(line("Recovery Code")).tap()
        _ = see(app.navigationBars["Recovery Code"].firstMatch)
        _ = see(app.buttons["Make Recovery Code"].firstMatch)
        picture("52 recovery code")
    }

    /// Its kind is that of an iPhone, so the name has to say it.
    func test6ThisIPad() {
        start()
        go("Devices")
        let mine = see(says(app, ["This device"]))
        picture("60 devices")
        mine.tap()
        let kind = line("Kind")
        _ = see(says(kind, ["iPad"]))
        XCTAssertFalse(says(kind, ["iPhone"]).exists)
        picture("61 this iPad")
    }

    // MARK: what only a wide window has

    private let files = ["Alpha.txt", "Bravo.csv", "Charlie.md"]
    private var data: URL { URL(filePath: ProcessInfo.processInfo.environment["DATA"]!) }
    private var here = ""
    private func there(_ p: String) -> Bool { FileManager.default.fileExists(atPath: data.appending(path: "Family/\(here)/\(p)").path) }

    /// A folder of its own on the server, with three files and a folder in it, and the app there.
    private func begin(_ name: String) throws {
        here = name
        let at = data.appending(path: "Family/" + name)
        try? FileManager.default.removeItem(at: at)
        try FileManager.default.createDirectory(at: at.appending(path: "Box"), withIntermediateDirectories: true)
        for (f, size, days) in [("Alpha.txt", 2000, 2.0), ("Bravo.csv", 1000, 1), ("Charlie.md", 3000, 3)] {
            let u = at.appending(path: f)
            try String(repeating: "a line, 9\n", count: size / 10).write(to: u, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.modificationDate: Date(timeIntervalSinceNow: -days * 86400)], ofItemAtPath: u.path)
        }
        start()
        find("Family").tap()
        see(row(name)).tap()
        _ = see(row("Alpha.txt"))
        sleep(1)
    }

    private func chosen(_ s: String) -> Bool { app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@ AND selected == true", s)).firstMatch.exists }
    private func choice(_ names: [String], line: UInt = #line) { wait("chosen are \(names)", 10, line: line) { (self.files + ["Box"]).allSatisfy { self.chosen($0) == names.contains($0) } } }

    func test7PreviewBesideTheList() throws {
        try begin("Preview")
        let about = { (s: String) in self.app.staticTexts.matching(NSPredicate(format: "label ENDSWITH %@ AND NOT label CONTAINS '.'", s)).firstMatch } // the line has the name too
        row("Alpha.txt").tap()
        choice(["Alpha.txt"])
        _ = see(about(", 2 KB"))
        XCTAssertGreaterThan(about(", 2 KB").frame.minX, row("Alpha.txt").frame.midX, "it isn't beside the list")
        XCTAssertTrue(row("Charlie.md").isHittable, "it covers the list")
        row("Charlie.md").tap()
        choice(["Charlie.md"])
        _ = see(about(", 3 KB"))
        sleep(8)
        picture("70 a file beside the list")
        // hidden, it stays so, and a tap opens the file
        see(app.buttons["Preview"].firstMatch).tap()
        XCTAssertTrue(app.buttons["Full Screen"].firstMatch.waitForNonExistence(timeout: 10))
        app.terminate()
        start()
        find("Family").tap()
        see(row(here)).tap()
        see(row("Alpha.txt")).tap()
        _ = see(bar("Alpha"), 40)
        XCTAssertFalse(app.buttons["Full Screen"].firstMatch.exists)
        app.buttons.matching(NSPredicate(format: "label ==[c] 'close'")).firstMatch.tap()
        see(app.buttons["Preview"].firstMatch).tap()
        _ = see(app.buttons["Select"].firstMatch)
    }

    /// Each heading has an order of its own here, and a second tap turns it around.
    func test8SortByAHeading() throws {
        try begin("Sorting")
        see(app.buttons["Preview"].firstMatch).tap() // the kinds have room without it
        let head = { (s: String) in self.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", s)).allElementsBoundByIndex.first { $0.frame.minX > self.side("Files").frame.maxX && $0.frame.maxY <= self.row("Box").frame.minY + 1 && $0.frame.minY > 60 } }
        func order(_ s: String, _ names: [String], line: UInt = #line) {
            wait("no heading \(s)", line: line) { head(s) != nil }
            head(s)?.tap()
            wait("by \(s) it isn't \(names)", 10, line: line) { self.files.sorted { self.row($0).frame.minY < self.row($1).frame.minY } == names }
        }
        order("Name", ["Charlie.md", "Bravo.csv", "Alpha.txt"]) // it was that already, so it turns
        order("Date", ["Bravo.csv", "Alpha.txt", "Charlie.md"])
        order("Date", ["Charlie.md", "Alpha.txt", "Bravo.csv"])
        order("Size", ["Charlie.md", "Alpha.txt", "Bravo.csv"])
        order("Size", ["Bravo.csv", "Alpha.txt", "Charlie.md"])
        order("Kind", ["Bravo.csv", "Charlie.md", "Alpha.txt"])
        picture("80 by kind")
        order("Name", files)
        see(app.buttons["Preview"].firstMatch).tap()
    }

    func test9ChooseSeveral() throws {
        try begin("Several")
        see(app.buttons["Select"].firstMatch).tap()
        see(row("Alpha.txt")).tap()
        row("Charlie.md").tap()
        _ = see(app.navigationBars["2 Selected"].firstMatch)
        _ = see(app.staticTexts["2 items"].firstMatch)
        picture("90 two chosen")
        see(app.buttons["Delete"].firstMatch).tap()
        wait("they are still there") { !self.there("Alpha.txt") && !self.there("Charlie.md") }
        XCTAssertTrue(there("Bravo.csv"))
        XCTAssertTrue(there("Box"))
        wait("they are still in the list") { !self.row("Alpha.txt").exists && !self.row("Charlie.md").exists }
        _ = see(row("Bravo.csv"))
    }

    // the names of those after 9 begin with a letter, because tests run in the order of their names

    func testDragOntoAFolder() throws {
        try begin("Dragging")
        for _ in 0..<3 where !there("Box/Bravo.csv") { // on a slow Mac a drag can begin only when it is over
            if app.navigationBars["Box"].exists { app.navigationBars.buttons["BackButton"].firstMatch.tap(); sleep(1) }
            row("Bravo.csv").press(forDuration: 1.2, thenDragTo: row("Box"), withVelocity: .slow, thenHoldForDuration: 0.6)
            for _ in 0..<40 where !there("Box/Bravo.csv") { usleep(300_000) }
        }
        XCTAssertTrue(there("Box/Bravo.csv"), "it didn't get there")
        XCTAssertFalse(there("Bravo.csv"), "it was copied")
        wait("it is still in the list") { !self.row("Bravo.csv").exists }
        picture("A0 dragged into a folder")
    }

    /// Arrows, and a click with Command, then two files copied into another folder without a touch.
    func testKeys() throws {
        try begin("Keys")
        app.typeKey(.downArrow, modifierFlags: [])
        choice(["Box"])
        app.typeKey(.downArrow, modifierFlags: [])
        choice(["Alpha.txt"])
        app.typeKey(.downArrow, modifierFlags: .shift)
        choice(["Alpha.txt", "Bravo.csv"])
        app.typeKey("a", modifierFlags: .command)
        choice(files + ["Box"])
        row("Alpha.txt").click()
        choice(["Alpha.txt"])
        XCUIElement.perform(withKeyModifiers: .command) { row("Charlie.md").click() }
        choice(["Alpha.txt", "Charlie.md"])
        picture("B0 chosen with keys and pointer")
        app.typeKey("c", modifierFlags: .command)
        row("Box").click()
        choice(["Box"])
        app.typeKey("o", modifierFlags: .command)
        _ = see(app.navigationBars["Box"].firstMatch)
        _ = see(app.staticTexts["Empty"].firstMatch)
        sleep(1)
        app.typeKey("v", modifierFlags: .command)
        wait("nothing was pasted", 30) { self.there("Box/Alpha.txt") && self.there("Box/Charlie.md") }
        XCTAssertFalse(there("Box/Bravo.csv"))
        XCTAssertTrue(there("Alpha.txt"))
        app.typeKey(.upArrow, modifierFlags: .command)
        wait("Box is still open") { !self.app.navigationBars["Box"].exists }
        row("Bravo.csv").click()
        choice(["Bravo.csv"])
        app.typeKey(" ", modifierFlags: [])
        _ = see(bar("Bravo"), 40)
    }

    func testSecondWindow() throws {
        try begin("Windows")
        let before = app.windows.count
        row("Box").press(forDuration: 1.2)
        see(app.buttons["Open in New Window"].firstMatch).tap()
        wait("no window with the folder") { self.app.navigationBars["Box"].firstMatch.isHittable }
        XCTAssertGreaterThan(app.windows.count, before, "it opened in the same window")
        sleep(2)
        picture("C0 a second window")
        XCTAssertTrue(app.navigationBars[here].exists, "the first window left its folder")
    }

    /// The places have keys, and the menu bar's Settings go to their own place of the sidebar.
    func testPlacesWithKeys() {
        start()
        // As the very first key after the start, this one opens the system's own Settings on a simulator.
        app.typeKey("2", modifierFlags: .command)
        _ = see(app.navigationBars["Links"].firstMatch)
        app.typeKey(",", modifierFlags: .command)
        _ = see(app.navigationBars["Settings"].firstMatch)
        XCTAssertFalse(app.navigationBars.buttons["BackButton"].firstMatch.exists, "they opened under Files")
        wait("another place is chosen") { self.side("Settings").isSelected }
    }

    // MARK: what changes meanwhile, and other windows

    private func text(_ s: String) -> XCUIElement { app.textViews.matching(NSPredicate(format: "label CONTAINS %@ OR value CONTAINS %@", s, s)).firstMatch }
    private func refresh() {
        let a = app.coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.3))
        a.press(forDuration: 0.1, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.9)))
    }
    /// Of several windows the one in front.
    private func front(_ name: String) -> XCUIElement {
        let all = app.collectionViews.cells.containing(NSPredicate(format: "label CONTAINS %@", name))
        return all.allElementsBoundByIndex.first { $0.exists && $0.isHittable } ?? all.firstMatch
    }

    /// With Command. The simulator sometimes loses the first such key after the app started or another
    /// window came, and then it is pressed again.
    private func press(_ key: String, until done: () -> Bool) {
        for _ in 0..<3 {
            app.typeKey(key, modifierFlags: .command)
            let end = Date(timeIntervalSinceNow: 8)
            while Date() < end { if done() { return }; usleep(300_000) }
        }
    }

    func testChangedMeanwhile() throws {
        try begin("Changing")
        _ = see(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH '4 items, '")).firstMatch)
        row("Bravo.csv").press(forDuration: 1.2)
        see(app.buttons["Delete"].firstMatch).tap()
        _ = see(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH '3 items, '")).firstMatch)
        row("Alpha.txt").tap()
        _ = see(text("a line, 9"), 40)
        try "written anew\n".write(to: data.appending(path: "Family/Changing/Alpha.txt"), atomically: true, encoding: .utf8)
        refresh()
        _ = see(text("written anew"), 40)
        picture("D0 written anew")
        // and the folder itself goes
        try FileManager.default.removeItem(at: data.appending(path: "Family/Changing"))
        refresh()
        _ = see(app.staticTexts["It was moved, renamed or deleted."].firstMatch)
        XCTAssertFalse(row("Alpha.txt").exists, "what is gone is still in the list")
        picture("D1 the folder is gone")
    }

    /// Keys of the menu bar do nothing behind a sheet, which would be gone with all that was set in it.
    func testKeysBehindASheet() throws {
        try begin("Behind")
        row("Alpha.txt").tap()
        choice(["Alpha.txt"])
        app.typeKey("l", modifierFlags: [.command, .shift])
        _ = see(app.navigationBars["Share Link"].firstMatch)
        sleep(2)
        app.typeKey("n", modifierFlags: [.command, .shift])
        app.typeKey("2", modifierFlags: .command)
        XCTAssertFalse(app.alerts.firstMatch.waitForExistence(timeout: 4), "it asks for a name behind the sheet")
        XCTAssertTrue(app.navigationBars["Share Link"].exists, "the sheet is gone")
        app.navigationBars["Share Link"].buttons.firstMatch.tap()
        XCTAssertTrue(app.navigationBars["Share Link"].waitForNonExistence(timeout: 10))
        XCTAssertTrue(app.navigationBars[here].exists, "another place came behind it")
        app.typeKey("n", modifierFlags: [.command, .shift])
        see(app.alerts["New Folder"].buttons["Cancel"]).tap()
    }

    /// What another app has copied keeps its name.
    func testPasteFromAnotherApp() throws {
        try begin("Pasting")
        let u = URL.temporaryDirectory.appending(path: "From another app.txt")
        try "from elsewhere\n".write(to: u, atomically: true, encoding: .utf8)
        UIPasteboard.general.setItemProviders([try XCTUnwrap(NSItemProvider(contentsOf: u))], localOnly: false, expirationDate: nil)
        row("Box").click()
        choice(["Box"])
        let ask = XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons["Allow Paste"].firstMatch
        press("v") {
            if ask.exists { ask.tap() }
            return self.there("From another app.txt")
        }
        wait("it isn't there under its name") { self.there("From another app.txt") }
    }

    func testSameFolderInTwoWindows() throws {
        try begin("Both")
        row("Box").press(forDuration: 1.2)
        see(app.buttons["Open in New Window"].firstMatch).tap()
        wait("no window with the folder") { self.app.navigationBars["Box"].firstMatch.isHittable }
        sleep(1)
        press(XCUIKeyboardKey.upArrow.rawValue) { self.front("Bravo.csv").isHittable }
        wait("the second window isn't in the folder") { self.front("Bravo.csv").isHittable }
        let all = app.collectionViews.cells.containing(NSPredicate(format: "label CONTAINS 'Bravo.csv'"))
        front("Bravo.csv").press(forDuration: 1.2)
        see(app.buttons["Delete"].firstMatch).tap()
        wait("it isn't deleted") { !self.there("Bravo.csv") }
        wait("the other window still has it") { all.count == 0 }
    }

    /// Comes last, because nobody is signed in afterwards.
    func testZSignOut() throws {
        try begin("Leaving")
        open("Alpha.txt")
        app.typeKey("n", modifierFlags: .command)
        wait("no new window") { !self.bar("Alpha").isHittable }
        sleep(2)
        app.typeKey(",", modifierFlags: .command)
        _ = see(app.navigationBars["Settings"].firstMatch)
        let out = app.buttons["Sign Out"].firstMatch
        for _ in 0..<5 where !(out.exists && out.isHittable) { app.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.8)).press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.2))) }
        out.tap()
        let sure = app.popovers.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Sign Out'")).firstMatch
        wait("nobody asks") { sure.exists && sure.isHittable } // not while the question is still coming
        sure.tap()
        _ = see(app.buttons["Change server"].firstMatch, 60)
        sleep(2)
        picture("E0 signed out")
        XCTAssertFalse(bar("Alpha").exists, "the file is still open in the other window")
    }
}
