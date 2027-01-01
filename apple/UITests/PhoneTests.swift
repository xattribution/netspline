import XCTest

/// The app on a simulator against the server of test-server.sh, as a person uses it.
/// simulator.sh starts both. Each test goes on where the one before stopped.
@MainActor final class PhoneTests: AppTests {
    func test1SignIn() { signIn() }

    func test2OpenAFile() {
        app.launch()
        find("Photos").tap()
        see(row("Canada 2026")).tap()
        _ = see(row("Route.txt"))
        sleep(2)
        picture("5 a folder")
        row("Route.txt").tap()
        _ = see(app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS 'Route'")).firstMatch)
        picture("6 a file")

        // of another device
        app.terminate()
        app.launch()
        find("Drawings").tap()
        see(row("Red roof.txt")).tap()
        _ = see(app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS 'Red roof'")).firstMatch)
    }

    func test3SendAPhotoAndComeBack() {
        app.launch()
        find("Family").tap()
        see(app.buttons["New"]).tap()
        see(app.buttons["Upload Photos"]).tap()
        let photo = see(app.scrollViews.images.matching(NSPredicate(format: "label CONTAINS 'Photo'")).firstMatch, 150) // the system's own list is slow to come the first time on a new simulator
        photo.tap()
        picture("7 choosing")
        see(app.buttons["Add"].firstMatch).tap()
        _ = see(app.collectionViews.cells.containing(NSPredicate(format: "label CONTAINS[c] '.jp' OR label CONTAINS 'IMG_'")).firstMatch, 40)
        picture("8 sent")

        XCUIDevice.shared.press(.home)
        sleep(45) // the system has suspended it by then
        app.activate()
        sleep(2)
        app.buttons["BackButton"].tap()
        if !row("Documents").waitForExistence(timeout: 2) { app.swipeDown() }
        find("Documents").tap()
        _ = see(row("Budget 2027.txt"), 8)
        picture("9 back again")
    }

    func test4Places() {
        app.launch()
        _ = see(app.collectionViews.cells.firstMatch)
        app.buttons["Devices"].firstMatch.tap()
        _ = see(says(row("Atlas"), ["Home network"]), 15)
        _ = see(says(row("Studio"), ["Through localhost:48824"]), 15) // it says nowhere else where it is
        picture("10 devices")
        app.buttons["Transfers"].firstMatch.tap()
        picture("11 transfers")
        XCTAssertFalse(app.buttons["More"].exists, "too many places for the bar")
    }

    func test5LinkForCertainPeople() async throws {
        app.launch()
        find("Documents").tap()
        see(row("Budget 2027.txt")).press(forDuration: 1.2)
        see(app.buttons["Share Link"].firstMatch).tap()
        see(app.buttons.matching(NSPredicate(format: "label CONTAINS 'Who Can Open It'")).firstMatch).tap()
        see(app.buttons["Only these people"].firstMatch).tap()
        let make = app.buttons["Make Link"].firstMatch, f = see(app.textFields["Email address"])
        XCTAssertFalse(make.isEnabled)
        f.typeText("mom\n")
        _ = see(app.staticTexts["“mom” isn’t an email address."])
        f.typeText("@gmail.com\n")
        sleep(1)
        f.typeText("sam@example.com")
        app.swipeUp() // the keyboard goes, and the switch comes from below it
        see(app.switches["Email Them the Link"].firstMatch).switches.firstMatch.tap()
        picture("12 for certain people")
        see(make).tap()
        _ = see(app.staticTexts["sam@example.com"])
        sleep(1)
        picture("13 the link")
        // someone else has the link, then Sam does
        let mail = URL(filePath: ProcessInfo.processInfo.environment["MAIL"]!)
        var came: URL?
        for _ in 0..<50 where came == nil {
            usleep(100_000)
            let got = try? String(contentsOf: mail.appending(path: "sam@example.com"), encoding: .utf8)
            came = got?.replacing("=\r\n", with: "").firstMatch(of: /https:\/\/[^\s]*\/s\/[\w-]+/).flatMap { URL(string: String($0.output)) }
        }
        let l = try XCTUnwrap(came, "no mail with the link")
        let eve = Person(server: server), sam = Person(server: server)
        let shut = try await eve.look(l)
        XCTAssertEqual(shut.code, 401)
        XCTAssertFalse(shut.page.contains("Budget"))
        let hers = try await eve.prove("eve@example.com", at: l, mail: mail), his = try await sam.prove("sam@example.com", at: l, mail: mail)
        XCTAssertFalse(hers)
        XCTAssertTrue(his)
        let open = try await sam.look(l)
        XCTAssertTrue(open.page.contains("Budget 2027.txt"))
        see(app.buttons["Remove sam@example.com"]).tap()
        XCTAssertTrue(app.staticTexts["sam@example.com"].waitForNonExistence(timeout: 5))
        sleep(1)
        let after = try await sam.look(l)
        XCTAssertEqual(after.code, 403, "taken off the list, he is still in")
        app.buttons["Done"].firstMatch.tap()
        app.buttons["Links"].firstMatch.tap()
        _ = see(says(row("Budget 2027.txt"), ["for 1 person"]))
        picture("14 links")
    }

    /// Made on the server, for a file that is on another device of the account.
    func test5LinkToAnotherDevice() async throws {
        app.launch()
        find("Drawings").tap()
        see(row("Red roof.txt")).press(forDuration: 1.2)
        see(app.buttons["Share Link"].firstMatch).tap()
        let keep = app.switches["Keep a Copy on Atlas"].firstMatch
        XCTAssertTrue(says(app, ["Atlas itself"]).waitForExistence(timeout: 20), "it doesn't say where the link will open") // the server of the tests is at localhost
        for _ in 0..<3 where !keep.exists { app.swipeUp(velocity: .slow) }
        _ = see(keep)
        picture("15 a link to another device")
        see(app.buttons["Make Link"].firstMatch).tap()
        let at = see(app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'localhost:48824/s/'")).firstMatch)
        picture("16 the link")
        let page = try await Person(server: server).look(URL(string: "https://" + at.label + "/raw")!)
        XCTAssertEqual(page.code, 200)
        XCTAssertEqual(page.page, "a house with a red roof\n")
        app.buttons["Done"].firstMatch.tap()
        XCTAssertTrue(says(row("Red roof.txt"), ["Has a link"]).waitForExistence(timeout: 10))
        picture("17 the file with a link")
        app.buttons["Links"].firstMatch.tap()
        _ = see(row("Red roof.txt"))
        picture("18 links")
    }

    func test6Start() { measure(metrics: [XCTApplicationLaunchMetric(waitUntilResponsive: true)]) { app.launch() } }
}
