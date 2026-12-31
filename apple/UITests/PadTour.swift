import XCTest

/// Goes to every screen of an iPad and takes a picture of each, for looking at them. pad.sh runs it
/// on a simulator where test1SignIn has signed in, against the scene. Each test starts the app
/// anew, so one that fails takes nothing else along.
/// PAD is put before the names of the pictures, PAD_WAY is "portrait" or "across", and
/// PAD_OUT is the folder on this Mac for the pictures.
@MainActor final class PadTour: XCTestCase {
    private let app = XCUIApplication()
    private let env = ProcessInfo.processInfo.environment

    override func setUp() async throws {
        continueAfterFailure = true
        app.terminate() // turning waits a minute for one that shows something moving
        turn()
    }
    override func tearDown() async throws { XCUIDevice.shared.orientation = .portrait }

    private func turn() {
        XCUIDevice.shared.orientation = env["PAD_WAY"] == "across" ? .landscapeLeft : .portrait
        sleep(1)
    }

    private func shot(_ name: String) {
        usleep(700_000)
        guard let d = env["PAD_OUT"] else { return XCTFail("nowhere to put the pictures") }
        let i = XCUIScreen.main.screenshot().image, f = UIGraphicsImageRendererFormat()
        f.scale = i.scale
        // drawn, or one of an iPad held across lies on its side
        try? UIGraphicsImageRenderer(size: i.size, format: f).jpegData(withCompressionQuality: 0.8) { _ in i.draw(at: .zero) }.write(to: URL(filePath: d).appending(path: "\(env["PAD"] ?? "") \(name).jpg"))
    }

    /// For what is done anywhere on the screen. A place in the app itself is that of the whole
    /// iPad, also when its window is small and stands somewhere else.
    private var list: XCUIElement { app.collectionViews.allElementsBoundByIndex.last ?? app.scrollViews.firstMatch }

    private func labeled(_ s: String) -> NSPredicate { NSPredicate(format: "label CONTAINS %@", s) }
    private func there(_ e: XCUIElement) -> Bool {
        guard e.exists, let f = try? e.snapshot().frame, f.minY.isFinite, !f.isEmpty, app.frame.contains(CGPoint(x: f.midX, y: f.midY)) else { return false }
        usleep(150_000) // asking about one that is still on its way ends the test
        guard let g = try? e.snapshot().frame, g == f else { return false }
        return e.isHittable
    }
    /// A line of a list, also when the sidebar has one that is called the same.
    private func row(_ s: String) -> XCUIElement {
        let all = app.collectionViews.cells.containing(labeled(s)).allElementsBoundByIndex
        return all.last { there($0) } ?? app.collectionViews.cells.containing(labeled(s)).firstMatch
    }
    private func button(_ s: String) -> XCUIElement {
        let q = app.buttons.matching(NSPredicate(format: "label == %@", s))
        return q.allElementsBoundByIndex.last { there($0) } ?? q.firstMatch
    }

    @discardableResult private func tap(_ what: String, _ e: () -> XCUIElement, _ t: Double = 8) -> Bool {
        let end = Date(timeIntervalSinceNow: t)
        while !e().exists, Date() < end { usleep(300_000) }
        for i in 0..<8 where !there(e()) { i < 5 ? list.swipeUp(velocity: .slow) : list.swipeDown() }
        let x = e()
        guard there(x) else {
            shot("99 lost \(what)")
            XCTFail("never seen: \(what)")
            return false
        }
        x.tap()
        usleep(900_000)
        return true
    }
    @discardableResult private func line(_ s: String, _ t: Double = 8) -> Bool { tap(s, { self.row(s) }, t) }
    @discardableResult private func press(_ s: String, _ t: Double = 8) -> Bool { tap(s, { self.button(s) }, t) }
    private func hold(_ e: XCUIElement) {
        if there(e) { e.press(forDuration: 1.2) } else { XCTFail("nothing to hold") }
        sleep(1)
    }

    private func start() {
        app.terminate()
        app.launch()
        if !app.wait(for: .runningForeground, timeout: 60) { app.launch() }
        _ = app.collectionViews.cells.firstMatch.waitForExistence(timeout: 30)
        sleep(3)
    }

    private func place(_ name: String) {
        let c = app.collectionViews.cells.matching(NSPredicate(format: "label BEGINSWITH %@", name)).firstMatch // a section can be called the same, further down
        if there(c) { c.tap() } else { press(name) }
        sleep(2)
    }

    private func folder(_ path: String...) {
        for (i, p) in path.enumerated() {
            let one = app.collectionViews.buttons[p].firstMatch
            if i == 0, one.exists || !row(p).exists { tap(p) { one.exists ? one : self.row(p) } } else { line(p) }
            sleep(1)
        }
        sleep(1)
    }
    private func look(_ s: String) {
        views()
        press(s)
        sleep(1)
    }
    /// Opens the menu with List and Icons. Where the bar has no room for all, it is in More.
    private func views() {
        if !button("View").exists { press("More") }
        if button("View").exists { press("View") }
    }
    /// Whether the bar has room for all that a wide window has there.
    private var wide: Bool { app.buttons["Select"].firstMatch.exists }
    private func select() {
        if !wide { press("More") }
        press("Select")
    }
    /// Beside the list first, where there is room for that.
    private func full(_ f: String, _ wait: UInt32 = 4) {
        guard app.buttons["Full Screen"].firstMatch.waitForExistence(timeout: 2) else { return }
        sleep(wait)
        shot(f + " beside the list")
        press("Full Screen")
    }
    private func part(_ f: () -> Void) {
        let t = Date()
        start()
        f()
        print("PART", name, Int(Date().timeIntervalSince(t)), "s", app.frame)
    }

    func testHome() {
        part {
            shot("01 home")
            press("New")
            shot("02 new")
            list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97)).tap()
            if button("More").exists { // the sidebar has it all
                press("More")
                shot("03 more")
                list.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97)).tap()
            }
            list.swipeUp()
            shot("04 home below")
        }
    }

    func testFolder() {
        part {
            folder("Photos", "Canada 2026")
            if !row("Mac Blue").exists { look("List") }
            shot("10 list")
            views()
            shot("11 folder menu")
            press("List")
            select()
            line("Mac Blue")
            line("iMac Orange")
            shot("12 selected in the list")
            press("Done")
            look("Icons")
            shot("13 icons")
            hold(app.buttons.matching(labeled("iMac Orange")).firstMatch)
            shot("14 file menu")
            press("Get Info")
            shot("15 info")
            if button("Done").exists { press("Done") } else { app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97)).tap(); sleep(1) }
            select()
            tap("Mac Blue") { self.app.buttons.matching(self.labeled("Mac Blue")).firstMatch }
            tap("iMac Pink") { self.app.buttons.matching(self.labeled("iMac Pink")).firstMatch }
            shot("16 selected in icons")
            press("Move")
            shot("17 move")
            press("Cancel")
            press("Copy")
            shot("18 copy")
            press("Cancel")
            press("Done")
            look("List")
        }
    }

    func testMany() {
        part {
            folder("Photos", "Camera uploads")
            shot("19 many list")
            look("Icons")
            shot("19 many icons")
            look("List")
        }
    }

    func testDocuments() {
        part {
            folder("Documents")
            shot("20 documents")
            look("Icons")
            shot("20 documents icons")
            look("List")
        }
    }

    func testViewPhoto() {
        part {
            folder("Photos", "Canada 2026")
            line("Mac Blue")
            full("21 photo")
            sleep(3)
            shot("21 photo")
        }
    }

    private func close() {
        app.buttons.matching(NSPredicate(format: "label ==[c] 'close'")).firstMatch.tap()
        sleep(1)
    }
    private func title(_ s: String) -> XCUIElement { app.navigationBars[s].firstMatch }
    private func isChosen(_ s: String) -> Bool { app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ AND isSelected == true", s)).firstMatch.waitForExistence(timeout: 5) }
    private func turn(_ o: UIDeviceOrientation) {
        XCUIDevice.shared.orientation = o
        sleep(3)
    }

    /// What only a wide window has: headings that sort, the preview and what becomes of it all when
    /// the iPad is turned.
    func testWide() {
        part {
            turn(.landscapeLeft)
            folder("Photos", "Canada 2026")
            if !row("Mac Blue").exists { look("List") }
            @MainActor func first() -> String { app.collectionViews.cells.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS '.jpg' OR label CONTAINS '.txt'")).firstMatch.label }
            if first().contains("Route") { press("Name") }
            XCTAssertTrue(first().contains("iMac Blue"), first())
            press("Name")
            XCTAssertTrue(first().contains("Route"), first())
            shot("a1 names the other way")
            press("Size")
            XCTAssertTrue(first().contains("Mac Blue"), first())
            shot("a2 by size")
            press("Name")
            line("iMac Pink")
            XCTAssertTrue(isChosen("iMac Pink"))
            sleep(2)
            shot("a3 chosen")
            turn(.portrait)
            XCTAssertTrue(title("Canada 2026").exists)
            XCTAssertTrue(isChosen("iMac Pink"))
            shot("a4 upright")
            turn(.landscapeLeft)
            XCTAssertTrue(isChosen("iMac Pink"))
            press("Full Screen")
            sleep(2)
            tap("Mac Blue") { self.app.buttons["Mac Blue.jpg"].firstMatch }
            shot("a5 another from the foot")
            turn(.portrait)
            shot("a6 photo upright")
            XCTAssertTrue(title("Mac Blue.jpg").exists)
            close()
            turn(.landscapeLeft)
            press("Preview")
            sleep(1)
            shot("a7 without the preview")
            line("iMac Pink")
            sleep(2)
            shot("a8 a tap opens then")
            close()
            press("Preview")
            // the name is no element of its own; it stands in the middle beside the sidebar
            app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: (app.frame.width + 280) / 2, dy: 54)).tap()
            sleep(1)
            shot("a9 the way up")
            XCTAssertTrue(app.buttons["Atlas"].firstMatch.exists, "the device is in the menu of the name")
            press("Photos")
            sleep(1)
            XCTAssertTrue(title("Photos").exists)
            press("Search")
            sleep(1)
            app.typeText("wint")
            sleep(2)
            shot("b0 looking in a folder")
        }
    }

    /// A place that only the sidebar has, and a device, when the iPad is turned.
    func testTurned() {
        part {
            turn(.landscapeLeft)
            place("Settings")
            shot("b1 settings at the side")
            turn(.portrait)
            XCTAssertTrue(title("Settings").exists)
            shot("b2 settings upright")
            turn(.landscapeLeft)
            XCTAssertTrue(title("Settings").exists)
            shot("b3 settings again")
            tap("Atlas") { self.app.cells.containing(self.labeled("Atlas")).firstMatch }
            sleep(2)
            shot("b4 a device")
            line("Documents")
            sleep(2)
            turn(.portrait)
            XCTAssertTrue(title("Documents").exists)
            shot("b5 its folder upright")
            app.navigationBars.buttons["BackButton"].firstMatch.tap()
            sleep(1)
            XCTAssertTrue(title("Atlas").exists)
            turn(.landscapeLeft)
            XCTAssertTrue(title("Atlas").exists)
            shot("b6 the device again")
        }
    }

    func testEmptyFolder() {
        part {
            folder("Family", "Christmas")
            shot("30 empty folder")
        }
    }

    private func viewer(_ n: String, _ f: String) {
        part {
            folder("Documents", "Kinds")
            line(n)
            full(f, 20) // Quick Look takes long on a slow Mac
            sleep(5)
            shot(f)
            sleep(15) // Quick Look takes long on a slow Mac
            shot(f + " later")
        }
    }
    func testViewFilm() {
        viewer("film.mkv", "22 film")
        guard app.frame.width > 600 else { return } // see list: the tap would land beside a small window
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4)).tap()
        shot("22 film controls")
    }
    func testViewSmallFilm() { viewer("h264-aac.mp4", "23 film small") }
    func testViewPDF() { viewer("Lease.pdf", "24 pdf") }
    func testViewDocument() { viewer("plan.docx", "25 document") }
    func testViewTable() { viewer("costs.xlsx", "26 table") }
    func testViewText() { viewer("readme.md", "27 text") }
    func testViewArchive() { viewer("things.zip", "28 archive") }
    func testViewSound() { viewer("cover.mp3", "29 sound") }
    func testViewNothing() { viewer("Old backup.bin", "29 cannot") }

    func testShare() {
        part {
            folder("Photos", "Canada 2026")
            hold(row("Mac Blue"))
            press("Share Link")
            sleep(3)
            if button("Turn Off").exists { press("Turn Off"); sleep(2) }
            shot("31 share")
            press("Make Link")
            sleep(2)
            shot("32 link made")
        }
    }

    func testSystemShare() {
        part {
            folder("Photos", "Canada 2026")
            hold(row("Mac Blue"))
            press("Share…")
            sleep(6)
            shot("38 the system's share sheet")
        }
    }

    func testLinks() {
        part {
            place("Links")
            sleep(2)
            shot("33 links")
            press("Receive Files")
            sleep(1)
            shot("34 receive")
            line("Choose a folder")
            shot("35 save in")
        }
    }

    func testLink() {
        part {
            place("Links")
            sleep(1)
            line("Canada 2026")
            sleep(2)
            shot("36 a link")
            let s = app.switches["Message"].firstMatch
            if s.exists, s.isHittable {
                s.switches.firstMatch.tap()
                shot("36 a switch that is on")
                s.switches.firstMatch.tap()
            }
            list.swipeUp()
            shot("37 a link below")
        }
    }

    func testPlaces() {
        part {
            place("Transfers")
            shot("40 transfers")
            place("Devices")
            shot("41 devices")
            press("Add Device")
            press("Show Code")
            sleep(1)
            shot("43 add a device")
            press("Done")
            line("Studio")
            sleep(1)
            shot("42 a device")
        }
    }

    func testApprove() {
        part {
            place("Devices")
            if row("Computer").waitForExistence(timeout: 20) || row("PC").exists || row("Mac").exists {
                let j = ["Mac", "Computer", "computer", "PC"].map(row).first { $0.exists }
                j?.tap()
                sleep(2)
                shot("44 approve")
            }
        }
    }

    func testSidebar() {
        part {
            let bar = { self.app.buttons.matching(NSPredicate(format: "label CONTAINS[c] 'sidebar'")).firstMatch }
            let open = { self.there(self.app.cells.matching(NSPredicate(format: "label BEGINSWITH 'Files'")).firstMatch) } // held across it is, by itself
            if !open() { tap("sidebar", bar) }
            sleep(1)
            shot("60 sidebar")
            tap("Studio") { self.app.cells.containing(self.labeled("Studio")).firstMatch }
            sleep(2)
            shot("61 a device in the sidebar")
            if !open() { tap("sidebar", bar) }
            tap("Files") { self.app.cells.matching(NSPredicate(format: "label == 'Files'")).firstMatch }
            sleep(1)
            folder("Photos", "Canada 2026")
            shot("62 a folder with the sidebar")
            line("Mac Blue")
            sleep(3)
            shot("63 a photo with the sidebar")
            start()
            shot("64 started with the sidebar")
        }
    }

    private func more(_ n: String, _ k: String, _ f: () -> Void = {}) {
        part {
            if button("More").exists {
                press("More")
                press(n)
            } else { place(n) }
            sleep(3)
            shot(k)
            f()
        }
    }
    func testActivity() { more("Activity", "50 activity") }
    func testAIs() {
        more("AIs", "51 ais") {
            line("Kitchen render")
            shot("52 handed on")
        }
    }
    func testDeleted() { more("Recently Deleted", "53 deleted") }
    func testSettings() {
        more("Settings", "54 settings") {
            list.swipeUp()
            shot("55 settings below")
            list.swipeDown()
            line("Photo Backup")
            shot("56 photo backup")
            app.navigationBars.buttons["BackButton"].firstMatch.tap()
            sleep(1)
            line("Recovery Code")
            shot("57 recovery")
        }
    }

    func testSearch() {
        part {
            place("Search")
            sleep(1)
            shot("70 search")
            let f = app.searchFields.firstMatch
            if f.waitForExistence(timeout: 5) {
                f.tap()
                f.typeText("blue")
                sleep(3)
                shot("71 found")
                app.typeText("zzz")
                sleep(3)
                shot("72 nothing found")
            }
        }
    }

    /// Where someone just signed in to a server with next to nothing on it.
    func testEmpty() {
        start()
        shot("80 home")
        for (n, k) in [("Links", "81 no links"), ("Transfers", "82 no transfers")] {
            place(n)
            sleep(2)
            shot(k)
        }
        for (n, k) in [("Activity", "83 no activity"), ("AIs", "84 no ais"), ("Recently Deleted", "85 nothing deleted")] {
            start()
            if button("More").exists {
                press("More")
                press(n)
            } else { place(n) }
            sleep(3)
            shot(k)
        }
    }

    /// The screens before that, up to the page of the server.
    func testWelcome() {
        app.launch()
        for w in [UIDeviceOrientation.portrait, .landscapeLeft] {
            XCUIDevice.shared.orientation = w
            let s = w == .portrait ? "" : " across"
            sleep(2)
            shot("90 sign in" + s)
            press("Use my own server")
            sleep(3)
            shot("91 server" + s)
            app.textFields.firstMatch.typeText("127.0.0.1:1\n")
            sleep(4)
            shot("92 no server" + s)
            press("Back")
        }
    }

    /// Makes the window small, as a person does it: with its corner. It stays so for the tests after it.
    func testShrink() {
        start()
        let w = app.frame
        print("WINDOW before", w)
        shot("00 before")
        let from = app.coordinate(withNormalizedOffset: CGVector(dx: 1, dy: 1)).withOffset(CGVector(dx: -6, dy: -6))
        let to = app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: 400, dy: 900))
        for _ in 0..<3 where app.frame.width > 500 {
            from.press(forDuration: 0.4, thenDragTo: to, withVelocity: .slow, thenHoldForDuration: 0.3)
            sleep(3)
        }
        print("WINDOW after", app.frame)
        XCTAssertLessThan(app.frame.width, 500)
        shot("00 after")
    }

    /// A window made smaller step by step, and large again: the folder and the choice stay.
    func testResize() {
        part {
            folder("Photos", "Canada 2026")
            if !row("Mac Blue").exists { look("List") }
            line("iMac Pink")
            var corner = CGVector(dx: app.frame.width - 6, dy: app.frame.height - 6)
            let origin = app.coordinate(withNormalizedOffset: .zero), whole = corner
            @MainActor func drag(_ x: Double, _ name: String) {
                let to = CGVector(dx: x, dy: name.hasPrefix("4") ? whole.dy : whole.dy - 60)
                origin.withOffset(corner).press(forDuration: 0.4, thenDragTo: origin.withOffset(to), withVelocity: .slow, thenHoldForDuration: 0.3)
                sleep(3)
                // it stays in the middle, so both of its sides move
                corner = CGVector(dx: whole.dx / 2 + app.frame.width / 2 - 6, dy: app.frame.height - 6)
                print("WINDOW", name, app.frame)
                XCTAssertTrue(title("Canada 2026").exists, name)
                shot("c \(name)")
            }
            drag(whole.dx / 2 + 430, "1 middle")
            drag(whole.dx / 2 + 360, "2 smaller")
            drag(whole.dx / 2 + 190, "3 narrow")
            drag(whole.dx, "4 large again")
            XCTAssertTrue(isChosen("iMac Pink"))
        }
    }

    /// The small window next to one of another app.
    func testBeside() {
        XCUIApplication(bundleIdentifier: "com.apple.mobileslideshow").launch()
        sleep(5)
        app.activate()
        sleep(3)
        shot("98 beside another app")
    }

    /// Apple's own Files with the same pictures, to compare with.
    func testApple() {
        for (id, n) in [("com.apple.DocumentsApp", "a files"), ("com.apple.mobileslideshow", "a photos"), ("com.apple.Preferences", "a settings")] {
            let a = XCUIApplication(bundleIdentifier: id)
            a.launch()
            sleep(5)
            for b in ["Continue", "Not Now"] where a.buttons[b].exists { a.buttons[b].tap(); sleep(2) }
            shot("01 " + n)
            guard id == "com.apple.DocumentsApp" else { continue }
            let mine = { (s: String) in a.descendants(matching: .any).matching(self.labeled(s)).allElementsBoundByIndex.first { $0.exists && $0.isHittable } }
            mine("Browse")?.tap()
            sleep(1)
            mine("On My iPad")?.tap()
            sleep(8) // it finds what was put there after a while
            shot("02 on my ipad")
            mine("Canada 2026")?.tap()
            sleep(5)
            shot("03 a folder")
            a.buttons.matching(NSPredicate(format: "label CONTAINS[c] 'view' OR label CONTAINS[c] 'icons'")).allElementsBoundByIndex.first { $0.isHittable }?.tap()
            sleep(2)
            shot("03 its view menu")
            mine("List")?.tap()
            sleep(3)
            shot("03 a folder as a list")
            print("FILES", a.debugDescription.prefix(9000))
            let p = mine("Mac Blue")
            p?.press(forDuration: 1.2)
            sleep(1)
            shot("04 its menu")
            a.coordinate(withNormalizedOffset: CGVector(dx: 0.97, dy: 0.97)).tap()
            sleep(1)
            mine("Mac Blue")?.tap()
            sleep(3)
            shot("05 its viewer")
        }
    }
}
