import XCTest

/// The app on an iPad against the server of test-server.sh, as a person uses it. simulator.sh
/// starts both. Each test starts the app anew, and all but the first need its sign-in.
@MainActor final class PadTests: AppTests {
    override func setUp() async throws {
        try await super.setUp()
        try XCTSkipUnless(UIDevice.current.userInterfaceIdiom == .pad, "this isn't an iPad")
    }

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
        _ = see(side("Files"), 40)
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
        row("Route.txt").tap()
        _ = see(bar("Route"))
        sleep(10) // Quick Look takes long on a slow Mac, and this is for the picture
        picture("21 a file")

        // of another device, from the sidebar
        app.terminate()
        start()
        see(side("Studio")).tap()
        find("Drawings").tap()
        see(row("Red roof.txt")).tap()
        _ = see(bar("Red roof"))
    }

    func test3ShareALink() async throws {
        start()
        find("Documents").tap()
        see(row("Budget 2027.txt")).press(forDuration: 1.2)
        see(app.buttons["Share Link"].firstMatch).tap()
        see(app.buttons["Make Link"].firstMatch).tap()
        let at = see(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'localhost:48824/s/'")).firstMatch)
        picture("30 the link")
        let page = try await Person(server: server).look(URL(string: "https://" + at.label + "/raw")!)
        XCTAssertEqual(page.code, 200)
        XCTAssertEqual(page.page, "income 12, rent 9\n")
        see(app.buttons["Done"].firstMatch).tap()
        _ = see(says(row("Budget 2027.txt"), ["Has a link"]))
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
        see(row("Route.txt")).tap()
        _ = see(bar("Route"))
        turn(.landscapeRight)
        XCTAssertTrue(bar("Route").exists, "the file closed")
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
}
