import XCTest

/// What pictures don't show: thousands of files, the system's own check of contrast, type and
/// touch, and what is left when no device answers. tour.sh runs them ("many", "audit", "away").
@MainActor final class LookTests: XCTestCase {
    private let app = XCUIApplication()

    override func setUp() async throws { continueAfterFailure = true }

    private func shot(_ name: String) {
        usleep(700_000)
        let a = XCTAttachment(screenshot: XCUIDevice.shared.hinge == nil ? XCUIScreen.main.screenshot() : app.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }
    private func row(_ s: String) -> XCUIElement { app.collectionViews.cells.containing(NSPredicate(format: "label CONTAINS %@", s)).firstMatch }
    private func find(_ s: String) -> XCUIElement {
        _ = app.collectionViews.cells.firstMatch.waitForExistence(timeout: 30)
        for _ in 0..<14 where !row(s).isHittable || row(s).frame.maxY > app.frame.maxY - 130 { app.swipeUp(velocity: .slow) } // not under the bar
        return row(s)
    }
    private func time(_ what: String, _ f: () -> Void) {
        let t = Date()
        f()
        print("TOOK", what, String(format: "%.2f s", Date().timeIntervalSince(t)))
    }

    func testMany() {
        app.launch()
        find("Photos").tap()
        _ = row("Camera uploads").waitForExistence(timeout: 10)
        time("nothing, to compare") { _ = row("Camera uploads").exists }
        time("5000 files until the first is there") {
            row("Camera uploads").tap()
            _ = row("IMG_0001").waitForExistence(timeout: 30)
        }
        shot("70 many")
        time("ten flings") { for _ in 0..<10 { app.swipeUp(velocity: .fast) } }
        shot("71 many further down")
        app.buttons["More"].firstMatch.tap()
        time("sorting by size") {
            app.buttons["Size"].firstMatch.tap()
            _ = app.buttons["More"].firstMatch.waitForExistence(timeout: 10)
        }
        app.buttons["More"].firstMatch.tap()
        app.buttons["Name"].firstMatch.tap()
        app.buttons["More"].firstMatch.tap()
        app.buttons["Icons"].firstMatch.tap()
        sleep(2)
        time("ten flings in the grid") { for _ in 0..<10 { app.swipeUp(velocity: .fast) } }
        shot("72 many icons")
        app.buttons["More"].firstMatch.tap()
        app.buttons["List"].firstMatch.tap()
        for _ in 0..<4 where !app.searchFields.firstMatch.exists { app.swipeDown(velocity: .fast) }
        let f = app.searchFields.firstMatch
        if f.waitForExistence(timeout: 3) {
            f.tap()
            time("typing nine letters of a name") { f.typeText("IMG_4999.") }
            XCTAssertTrue(row("IMG_4999").waitForExistence(timeout: 5))
            shot("73 one of many")
        } else { XCTFail("no field to look for a name in this folder") }
    }

    /// Show in Folder, for a folder that has a link and for one of 5000 files: it comes to where one
    /// can see it, in the list and in the icons. How it lights up is in the pictures and the film.
    func testJump() {
        app.launch()
        func place(_ name: String) { // the bar is small after scrolling
            let b = app.buttons.matching(NSPredicate(format: "label == %@", name))
            for _ in 0..<4 where b.allElementsBoundByIndex.first(where: \.isHittable) == nil { app.swipeDown() }
            b.allElementsBoundByIndex.first(where: \.isHittable)?.tap()
            sleep(1)
        }
        func moments(_ name: String) { // no waiting for the app to be still, that is what these are about
            for i in 0..<12 {
                let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
                (a.name, a.lifetime) = (String(format: "%@ %02d", name, i), .keepAlways)
                add(a)
            }
        }
        func lands(_ name: String, _ folder: String) {
            XCTAssertTrue(app.navigationBars[folder].waitForExistence(timeout: 10), "\(folder) opens")
            let e = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ AND (elementType == %d OR elementType == %d)", name, XCUIElement.ElementType.cell.rawValue, XCUIElement.ElementType.button.rawValue)).firstMatch
            XCTAssertTrue(e.waitForExistence(timeout: 10) && e.isHittable && e.frame.minY > 90 && e.frame.maxY < app.frame.maxY - 60, "\(name) is in view: \(e.exists ? "\(e.frame)" : "not there")")
        }
        for look in ["Icons", "List"] {
            place("Files")
            while app.navigationBars.buttons["BackButton"].firstMatch.exists { app.navigationBars.buttons["BackButton"].firstMatch.tap() }
            find("Photos").tap()
            _ = row("Camera uploads").waitForExistence(timeout: 10)
            app.buttons["More"].firstMatch.tap()
            app.buttons[look].firstMatch.tap()

            place("Links")
            if app.navigationBars.buttons["BackButton"].firstMatch.exists { app.navigationBars.buttons["BackButton"].firstMatch.tap() }
            find("Canada 2026").tap()
            let show = app.buttons.matching(NSPredicate(format: "label CONTAINS 'Show in Folder'")).firstMatch
            for _ in 0..<6 where !show.waitForExistence(timeout: 2) || !show.isHittable { app.swipeUp(velocity: .slow) }
            show.tap()
            moments("80 from a link \(look)")
            lands("Canada 2026", "Photos")

            place("Search")
            let f = app.searchFields.firstMatch
            if !f.waitForExistence(timeout: 5) { app.navigationBars.buttons["BackButton"].firstMatch.tap() }
            _ = f.waitForExistence(timeout: 5)
            f.tap()
            if look == "Icons" { f.typeText("IMG_3001") }
            let one = row("IMG_3001")
            XCTAssertTrue(one.waitForExistence(timeout: 15))
            one.press(forDuration: 1.2)
            let item = app.buttons["Show in Folder"].firstMatch
            XCTAssertTrue(item.waitForExistence(timeout: 5))
            item.tap()
            moments("81 one of 5000 \(look)")
            lands("IMG_3001", "Camera uploads")
            app.navigationBars.buttons["BackButton"].firstMatch.tap()
        }
    }

    /// The system's own check. What it finds is printed; some of it is about its own parts.
    func testAudit() {
        app.launch()
        _ = app.collectionViews.cells.firstMatch.waitForExistence(timeout: 30)
        sleep(3)
        audit("Files")
        for n in ["Links", "Transfers", "Devices"] {
            app.buttons[n].firstMatch.tap()
            sleep(2)
            audit(n)
        }
        app.buttons["Links"].firstMatch.tap()
        app.buttons["Receive Files"].firstMatch.tap()
        sleep(1)
        audit("Receive Files")
        app.buttons["Cancel"].firstMatch.tap()
        app.buttons["Files"].firstMatch.tap()
        for n in ["Activity", "AIs", "Settings"] {
            if app.buttons["More"].firstMatch.exists { app.buttons["More"].firstMatch.tap() }
            app.buttons[n].firstMatch.tap()
            sleep(2)
            audit(n)
            if app.buttons["BackButton"].firstMatch.exists { app.buttons["BackButton"].firstMatch.tap() }
        }
        find("Photos").tap()
        _ = row("Canada 2026").waitForExistence(timeout: 10)
        row("Canada 2026").tap()
        sleep(2)
        audit("a folder")
        row("iMac Blue").press(forDuration: 1.2)
        app.buttons["Share Link"].firstMatch.tap()
        sleep(2)
        audit("Share Link")
    }

    private func audit(_ screen: String) {
        try? app.performAccessibilityAudit { i in
            guard !["nearly", "partially"].contains(where: i.compactDescription.contains) else { return true } // the system's own gray and type
            print("AUDIT", screen, "|", i.compactDescription, "|", i.element?.label ?? "-", "|", i.element.map { "\($0.elementType.rawValue) \($0.frame)" } ?? "-")
            return true
        }
    }

    /// Quick Look: how a picture opens, and that the next ones are there.
    func testPictures() {
        app.launch()
        let p = app.collectionViews.buttons["Photos"].firstMatch
        if p.waitForExistence(timeout: 3) { p.tap() } else { find("Photos").tap() }
        _ = row("Winter 2025").waitForExistence(timeout: 10)
        row("Winter 2025").tap()
        _ = row("iMac Blue").waitForExistence(timeout: 10)
        row("iMac Blue").tap()
        sleep(3)
        shot("75 a picture")
        for i in 1...4 {
            app.swipeLeft()
            sleep(1)
            shot("76 after \(i)")
        }
        let x = app.buttons.matching(NSPredicate(format: "label ==[c] 'close'")).firstMatch
        print("CLOSE", x.exists, app.buttons.allElementsBoundByIndex.prefix(12).map(\.label))
        if x.exists { x.tap() } else { app.coordinate(withNormalizedOffset: CGVector(dx: 0.09, dy: 0.096)).tap() }
        XCTAssertTrue(row("iMac Blue").waitForExistence(timeout: 5))
        sleep(1)
        XCTAssertTrue(row("iMac Blue").isHittable, "it is closed")
    }

    /// The devices went away while the app was used, and it starts again without them. AWAY
    /// is a file that tells the script to take them away.
    func testAway() throws {
        app.launch()
        find("Photos").tap()
        if !row("Canada 2026").waitForExistence(timeout: 10) { shot("79 lost") }
        FileManager.default.createFile(atPath: ProcessInfo.processInfo.environment["AWAY"]!, contents: nil)
        sleep(3)
        row("Canada 2026").tap()
        sleep(1)
        shot("80 away, a folder that was seen before")
        sleep(12)
        shot("81 away, a while later")
        if row("iMac Pink").exists { row("iMac Pink").tap() }
        sleep(12)
        shot("82 away, a file")
        app.terminate()
        app.launch()
        sleep(5)
        shot("83 started without them")
        sleep(25)
        shot("84 started, a while later")
        app.swipeUp()
        shot("85 further down")
        app.swipeDown() // the bar got small
        app.buttons["Devices"].firstMatch.tap()
        shot("86 devices")
        app.buttons["Links"].firstMatch.tap()
        sleep(2)
        shot("87 links")
    }
}
