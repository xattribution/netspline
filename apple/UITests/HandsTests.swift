import XCTest

/// Pointer, keyboard and dragging on an iPad, against the server of test-server.sh, whose files are
/// looked at afterwards. hands.sh runs it on a simulator where test1SignIn has signed in.
/// PAD is put before the names of the pictures, PAD_WAY is "portrait" or "across", PAD_OUT is the
/// folder for the pictures, and DATA has the folders of the server.
@MainActor final class HandsTests: XCTestCase {
    private let app = XCUIApplication()
    private let env = ProcessInfo.processInfo.environment
    private var data: URL { URL(filePath: env["DATA"]!) }
    private var here = ""

    override func setUp() async throws {
        continueAfterFailure = env["PAD_ON"] != nil
        XCUIDevice.shared.orientation = env["PAD_WAY"] == "across" ? .landscapeLeft : .portrait
        sleep(1)
    }
    override func tearDown() async throws {
        if let r = testRun, !r.hasSucceeded, let d = env["PAD_OUT"] { try? app.debugDescription.write(toFile: d + "/\(name.filter(\.isLetter)) \(env["PAD"] ?? "").txt", atomically: true, encoding: .utf8) }
        shot("\(name.dropFirst(2).dropLast().split(separator: " ").last ?? "") end")
    }

    private func shot(_ name: String) {
        usleep(600_000)
        guard let d = env["PAD_OUT"] else { return }
        let i = XCUIScreen.main.screenshot().image, f = UIGraphicsImageRendererFormat()
        f.scale = i.scale
        try? UIGraphicsImageRenderer(size: i.size, format: f).jpegData(withCompressionQuality: 0.8) { _ in i.draw(at: .zero) }.write(to: URL(filePath: d).appending(path: "\(env["PAD"] ?? "") hands \(name).jpg"))
    }

    private func labeled(_ s: String) -> NSPredicate { NSPredicate(format: "label BEGINSWITH %@", s) }
    private func see(_ e: XCUIElement, _ t: Double = 20, line: UInt = #line) -> XCUIElement {
        XCTAssertTrue(e.waitForExistence(timeout: t), "never seen: \(e)", line: line)
        return e
    }
    /// A file or folder in what is on screen, as a line or an icon.
    private func item(_ s: String) -> XCUIElement { app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@ AND (elementType == %d OR elementType == %d OR elementType == %d)", s, XCUIElement.ElementType.button.rawValue, XCUIElement.ElementType.other.rawValue, XCUIElement.ElementType.staticText.rawValue)).firstMatch }
    private func chosen(_ s: String) -> Bool { app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@ AND selected == true", s)).firstMatch.exists }
    private func wait(_ what: @autoclosure () -> String, _ t: Double = 15, line: UInt = #line, _ f: () -> Bool) {
        let end = Date(timeIntervalSinceNow: t)
        while !f(), Date() < end { usleep(250_000) }
        XCTAssertTrue(f(), what(), line: line)
    }
    private func choice(_ names: [String], of all: [String], line: UInt = #line) {
        wait("chosen are \(all.filter(chosen)) and not \(names)", 6, line: line) { all.filter(chosen) == names }
    }
    private func there(_ p: String) -> Bool { FileManager.default.fileExists(atPath: data.appending(path: p).path) }

    private let files = ["Alpha.txt", "Bravo.txt", "Charlie.txt", "Delta.txt", "Echo.txt"]

    /// A folder of its own for each test, and the app in it.
    private func begin(icons: Bool = false, beside: Bool = false) throws {
        here = "Hands " + String(name.filter(\.isLetter).suffix(16)) + (icons ? " i" : "")
        let at = data.appending(path: "Family/" + here)
        try? FileManager.default.removeItem(at: at)
        try FileManager.default.createDirectory(at: at.appending(path: "Box"), withIntermediateDirectories: true)
        for f in files { try "This is \(f)\n".write(to: at.appending(path: f), atomically: true, encoding: .utf8) }
        app.launchArguments = ["-grid", icons ? "YES" : "NO", "-beside", beside ? "YES" : "NO"]
        app.launch()
        _ = see(app.collectionViews.cells.firstMatch, 40)
        sleep(2)
        let top = app.collectionViews.buttons["Family"].firstMatch, back = app.navigationBars.buttons["BackButton"].firstMatch
        for _ in 0..<5 where !top.exists && back.exists { back.tap(); sleep(1) } // a window comes back where it was
        see(top).tap()
        let l = app.collectionViews.cells.containing(labeled(here)).firstMatch, g = item(here)
        wait("no folder", 20) { l.exists || g.exists }
        item(here).tap()
        _ = see(item("Alpha.txt"))
        sleep(1)
    }

    func testClicksInTheList() throws { try clicks(false) }
    func testClicksOnIcons() throws { try clicks(true) }
    private func clicks(_ icons: Bool) throws {
        let w = icons ? "icons" : "list"
        try begin(icons: icons)
        XCTAssertTrue(XCUIDevice.shared.supportsPointerInteraction)
        item("Bravo.txt").hover()
        shot("\(w) hover")
        item("Bravo.txt").click()
        choice(["Bravo.txt"], of: files)
        shot("\(w) one click")
        XCUIElement.perform(withKeyModifiers: .command) { item("Delta.txt").click() }
        choice(["Bravo.txt", "Delta.txt"], of: files)
        item("Bravo.txt").click()
        XCUIElement.perform(withKeyModifiers: .shift) { item("Delta.txt").click() }
        choice(["Bravo.txt", "Charlie.txt", "Delta.txt"], of: files)
        shot("\(w) shift")
        item("Charlie.txt").rightClick()
        sleep(1)
        shot("\(w) menu for several")
        XCTAssertTrue(see(app.buttons["Copy…"]).exists)
        XCTAssertFalse(app.buttons["Rename"].exists)
        app.typeKey(".", modifierFlags: .command)
        sleep(1)
        if app.buttons["Copy…"].exists { app.coordinate(withNormalizedOffset: CGVector(dx: 0.45, dy: 0.95)).tap() }
        sleep(1)
        item("Box").rightClick()
        _ = see(app.buttons["Open in New Window"])
        shot("\(w) menu for a folder")
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.45, dy: 0.95)).tap()
        sleep(1)
        item("Box").click()
        choice(["Box"], of: files + ["Box"])
        item("Box").doubleClick()
        _ = see(app.staticTexts["Empty"], 10)
    }

    /// What is clicked shows beside the list.
    func testClickShowsIt() throws {
        try begin(beside: true)
        item("Bravo.txt").click()
        choice(["Bravo.txt"], of: files)
        sleep(3)
        shot("a click with the preview")
        XCUIElement.perform(withKeyModifiers: .command) { item("Delta.txt").click() }
        choice(["Bravo.txt", "Delta.txt"], of: files)
        shot("two with the preview")
    }

    func testBand() throws {
        try begin(icons: true)
        let a = item("Box").frame, b = item("Bravo.txt").frame
        let o = app.coordinate(withNormalizedOffset: .zero), f = app.frame
        let from = o.withOffset(CGVector(dx: b.maxX - f.minX + 8, dy: b.maxY - f.minY + 60)), to = o.withOffset(CGVector(dx: a.midX - f.minX, dy: a.midY - f.minY))
        from.click(forDuration: 0.1, thenDragTo: to, withVelocity: .slow, thenHoldForDuration: 0.5)
        shot("band")
        wait("the band chose nothing") { self.chosen("Box") && self.chosen("Alpha.txt") }
        from.click()
        choice([], of: files + ["Box"])
    }

    func testKeysInTheList() throws { try keys(false) }
    func testKeysOnIcons() throws { try keys(true) }
    private func keys(_ icons: Bool) throws {
        try begin(icons: icons)
        let next: XCUIKeyboardKey = icons ? .rightArrow : .downArrow, all = ["Box"] + files
        app.typeKey(next, modifierFlags: [])
        choice(["Box"], of: all)
        app.typeKey(next, modifierFlags: [])
        choice(["Alpha.txt"], of: all)
        app.typeKey(next, modifierFlags: .shift)
        app.typeKey(next, modifierFlags: .shift)
        choice(["Alpha.txt", "Bravo.txt", "Charlie.txt"], of: all)
        shot("keys \(icons ? "icons" : "list")")
        app.typeKey("a", modifierFlags: .command)
        choice(all, of: all)
        app.typeKey(".", modifierFlags: .command)
        choice([], of: all)
        item("Alpha.txt").click()
        choice(["Alpha.txt"], of: files)
        for (k, m, n) in [(" ", [], "space"), (XCUIKeyboardKey.downArrow.rawValue, .command, "Command-Down")] as [(String, XCUIElement.KeyModifierFlags, String)] {
            app.typeKey(k, modifierFlags: m)
            _ = see(app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS 'Alpha'")).firstMatch, 25)
            shot("opened with \(n)")
            k == " " ? app.typeKey(" ", modifierFlags: []) : app.typeKey(".", modifierFlags: .command)
            wait("\(n) didn't close it") { !self.app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS 'Alpha'")).firstMatch.exists }
            sleep(1)
        }
        choice(["Alpha.txt"], of: files)
        app.typeKey("c", modifierFlags: .command)
        app.typeKey(".", modifierFlags: .command)
        item("Box").click()
        app.typeKey("o", modifierFlags: .command)
        _ = see(app.staticTexts["Empty"])
        sleep(1)
        app.typeKey("v", modifierFlags: .command)
        wait("nothing was pasted") { self.there("Family/\(self.here)/Box/Alpha.txt") }
        XCTAssertTrue(there("Family/\(here)/Alpha.txt"))
        app.typeKey(.upArrow, modifierFlags: .command)
        wait("it is still open") { !self.app.navigationBars["Box"].exists }
        _ = see(item("Echo.txt"))
        sleep(1)
        app.typeKey("n", modifierFlags: [.command, .shift])
        _ = see(app.alerts["New Folder"])
        app.alerts.buttons["Cancel"].tap()
        sleep(1)
        app.typeKey("f", modifierFlags: .command)
        wait("no search field") { self.app.searchFields.firstMatch.exists }
        app.typeText("ech")
        wait("it searches") { !self.item("Alpha.txt").exists && self.item("Echo.txt").exists }
        shot("found in the folder")
    }

    func testDragIntoAFolderInTheList() throws { try dragIntoAFolder(false) }
    func testDragIntoAFolderOnIcons() throws { try dragIntoAFolder(true) }
    private func dragIntoAFolder(_ icons: Bool) throws {
        try begin(icons: icons)
        let inBox = { (n: String) in self.there("Family/\(self.here)/Box/\(n)") }
        func both(_ a: String, _ b: String) {
            item(a).click()
            XCUIElement.perform(withKeyModifiers: .command) { item(b).click() }
            choice([a, b], of: files.filter { !inBox($0) })
        }
        // several, with a finger. With the pointer a simulator is often too slow to lift them before the test lets go
        both("Alpha.txt", "Charlie.txt")
        carry("they weren't moved", { inBox("Alpha.txt") && inBox("Charlie.txt") }) { item("Charlie.txt").press(forDuration: 2, thenDragTo: item("Box"), withVelocity: .slow, thenHoldForDuration: 0.5) }
        XCTAssertFalse(there("Family/\(here)/Alpha.txt"))
        wait("still in the list") { !self.item("Alpha.txt").exists }
        // one
        carry("a finger didn't move it", { inBox("Bravo.txt") }) { item("Bravo.txt").press(forDuration: 1, thenDragTo: item("Box"), withVelocity: .slow, thenHoldForDuration: 0.6) }
        carry("it wasn't moved", { inBox("Echo.txt") }) { icons ? item("Echo.txt").click(forDuration: 1, thenDragTo: item("Box"), withVelocity: .slow, thenHoldForDuration: 0.6) : item("Echo.txt").press(forDuration: 1, thenDragTo: item("Box"), withVelocity: .slow, thenHoldForDuration: 0.6) }
        shot("dragged \(icons ? "icons" : "list")")
        // on icons this fails now and then: after a drag with the pointer the simulator sometimes gives the app no keys at all
        sleep(4) // it is there before the device has said so
        app.typeKey("z", modifierFlags: .command)
        wait("not undone") { self.there("Family/\(self.here)/Echo.txt") }
    }

    /// Drags once more when nothing came of it: on a slow Mac a drag can begin only when it is over.
    private func carry(_ what: String, _ done: () -> Bool, line: UInt = #line, _ drag: () -> Void) {
        for _ in 0..<3 {
            drag()
            let end = Date(timeIntervalSinceNow: 12)
            while !done(), Date() < end { usleep(250_000) }
            if done() { return }
            // it may have opened the folder
            if app.navigationBars["Box"].exists { app.navigationBars.buttons["BackButton"].firstMatch.tap() }
            sleep(1)
        }
        XCTFail(what, line: line)
    }

    /// XCTest has no call for two fingers that move, so this one is put together from what it has inside.
    private func sweep(_ a: CGPoint, _ b: CGPoint) throws {
        typealias Start = @convention(c) (AnyObject, Selector, CGPoint, Double) -> Unmanaged<AnyObject>
        typealias Lift = @convention(c) (AnyObject, Selector, Double) -> Void
        typealias Named = @convention(c) (AnyObject, Selector, NSString, Int) -> Unmanaged<AnyObject>
        typealias Send = @convention(c) (AnyObject, Selector, UnsafeMutablePointer<NSError?>?) -> Bool
        func alloc(_ n: String) throws -> NSObject { try XCTUnwrap((NSClassFromString(n) as AnyObject?)?.perform(NSSelectorFromString("alloc"))?.takeUnretainedValue() as? NSObject) }
        func call<F>(_ o: NSObject, _ s: String, _: F.Type) -> (Selector, F) { (NSSelectorFromString(s), unsafeBitCast(o.method(for: NSSelectorFromString(s)), to: F.self)) }
        let r0 = try alloc("XCSynthesizedEventRecord"), (si, fi) = call(r0, "initWithName:interfaceOrientation:", Named.self)
        let record = try XCTUnwrap(fi(r0, si, "two fingers", 1).takeUnretainedValue() as? NSObject)
        for dx in [0.0, 60] {
            let p0 = try alloc("XCPointerEventPath"), (ss, fs) = call(p0, "initForTouchAtPoint:offset:", Start.self)
            let p = try XCTUnwrap(fs(p0, ss, CGPoint(x: a.x + dx, y: a.y), 0).takeUnretainedValue() as? NSObject)
            let (sm, fm) = call(p, "moveToPoint:atOffset:", Start.self)
            for i in 1...20 { _ = fm(p, sm, CGPoint(x: a.x + dx + (b.x - a.x) * Double(i) / 20, y: a.y + (b.y - a.y) * Double(i) / 20), 0.1 + Double(i) * 0.05) }
            let (sl, fl) = call(p, "liftUpAtOffset:", Lift.self)
            fl(p, sl, 1.4)
            record.perform(NSSelectorFromString("addPointerEventPath:"), with: p)
        }
        let (sy, fy) = call(record, "synthesizeWithError:", Send.self)
        var bad: NSError?
        XCTAssertTrue(fy(record, sy, &bad), "\(String(describing: bad))")
        sleep(2)
    }

    func testTwoFingers() throws {
        XCUIDevice.shared.orientation = .portrait
        sleep(2)
        for icons in [false, true] {
            try begin(icons: icons)
            let a = item("Alpha.txt").frame, c = item("Charlie.txt").frame
            try sweep(CGPoint(x: a.minX + 60, y: a.midY), CGPoint(x: c.minX + 60, y: c.midY))
            shot("two fingers \(icons ? "icons" : "list")")
            choice(["Alpha.txt", "Bravo.txt", "Charlie.txt"], of: files)
            XCTAssertTrue(app.buttons["Done"].firstMatch.exists)
        }
    }

    /// Studio shares one folder, so what is let go on it goes there.
    func testDragToADevice() throws {
        try begin()
        XCUIDevice.shared.orientation = .landscapeLeft // upright, the sidebar covers the files
        sleep(3)
        let s = app.cells.matching(labeled("Studio")).firstMatch
        if !s.exists { app.buttons.matching(NSPredicate(format: "label CONTAINS[c] 'sidebar'")).firstMatch.tap(); sleep(1) }
        _ = see(s)
        carry("it isn't there", { FileManager.default.fileExists(atPath: self.data.deletingLastPathComponent().appending(path: "data2/Drawings/Bravo.txt").path) }) { item("Bravo.txt").click(forDuration: 1, thenDragTo: s, withVelocity: .slow, thenHoldForDuration: 0.8) }
        shot("let go on a device")
        XCTAssertTrue(there("Family/\(here)/Bravo.txt"))
        // Atlas has several
        carry("nobody asks where to", { self.app.navigationBars.buttons["Move"].exists }) { item("Delta.txt").click(forDuration: 1, thenDragTo: app.cells.matching(labeled("Atlas")).firstMatch, withVelocity: .slow, thenHoldForDuration: 0.8) }
        shot("let go on a device with several folders")
    }

    /// While something is held over a folder, it opens.
    func testStayOverAFolder() throws {
        try begin()
        carry("it isn't there", { there("Family/\(here)/Box/Bravo.txt") }) { item("Bravo.txt").click(forDuration: 1, thenDragTo: item("Box"), withVelocity: .slow, thenHoldForDuration: 3) }
        _ = see(app.navigationBars["Box"])
    }

    func testWindow() throws {
        try begin()
        item("Box").rightClick()
        see(app.buttons["Open in New Window"]).tap()
        sleep(4)
        shot("a second window")
        print("WINDOWS", app.windows.count, app.navigationBars.allElementsBoundByIndex.map(\.identifier))
        app.typeKey("n", modifierFlags: .command)
        wait("no new window") { !self.app.navigationBars["Box"].isHittable }
        sleep(2)
        shot("a third window")
        print("WINDOWS", app.windows.count, app.navigationBars.allElementsBoundByIndex.map(\.identifier))
    }

    func testEdge() throws {
        try begin()
        let to = app.coordinate(withNormalizedOffset: CGVector(dx: 0.998, dy: 0.5)), box = item("Box").coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5))
        box.press(forDuration: 1.2, thenDragTo: to, withVelocity: .slow, thenHoldForDuration: 2)
        sleep(4)
        shot("a folder at the edge")
        if app.navigationBars["Box"].exists { return }
        box.click(forDuration: 0.8, thenDragTo: to, withVelocity: .slow, thenHoldForDuration: 2)
        sleep(4)
        shot("a folder at the edge with the pointer")
        XCTAssertTrue(app.navigationBars["Box"].exists)
        print("WINDOWS", app.windows.count, app.navigationBars.allElementsBoundByIndex.map(\.identifier))
    }

    func testComesBack() throws {
        try begin()
        XCUIDevice.shared.press(.home)
        sleep(6)
        app.terminate()
        app.launch()
        _ = see(item("Alpha.txt"), 40)
        shot("back after a restart")
    }

    /// Puts a window on one half of the screen, with the menu Window.
    private func half(_ a: XCUIApplication, _ name: String, _ side: String) {
        let board = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        let find = { (m: String) in [a, board].flatMap { x in [x.menuItems, x.buttons, x.menuBarItems, x.staticTexts].map { $0.matching(NSPredicate(format: "label CONTAINS %@", m)).firstMatch } }.first { $0.exists && $0.isHittable } }
        board.staticTexts[name].firstMatch.tap()
        sleep(2)
        find("Window")?.tap()
        sleep(2)
        shot("menu Window of \(name)")
        if find(side) == nil { find("Move & Resize")?.tap(); sleep(2); shot("menu Window of \(name), more") }
        if let b = find(side) { b.tap() } else if let d = env["PAD_OUT"] { try? (a.debugDescription + board.debugDescription).write(toFile: d + "/window menu \(name).txt", atomically: true, encoding: .utf8) }
        sleep(3)
    }

    /// To Apple's Files and from it, side by side.
    func testWithFiles() throws {
        try begin()
        let store = URL(filePath: try XCTUnwrap(env["FILES"]))
        try? FileManager.default.removeItem(at: store.appending(path: "Bravo.txt"))
        try "from Files\n".write(to: store.appending(path: "Above.txt"), atomically: true, encoding: .utf8)
        let theirs = XCUIApplication(bundleIdentifier: "com.apple.DocumentsApp")
        theirs.launch()
        sleep(5)
        let mine = { (s: String) in theirs.descendants(matching: .any).matching(self.labeled(s)).allElementsBoundByIndex.last { $0.exists && $0.isHittable } }
        for b in ["Continue", "Not Now"] where theirs.buttons[b].exists { theirs.buttons[b].tap(); sleep(2) }
        mine("Browse")?.tap()
        sleep(1)
        mine("On My iPad")?.tap()
        sleep(8)
        half(theirs, "Files", "Right")
        app.activate()
        sleep(3)
        half(app, "Netspline", "Left")
        shot("beside Files")
        // an app's own place is the whole screen's or the window's, so it is counted from what is seen in it
        let free = try XCTUnwrap(mine("Above")).coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).withOffset(CGVector(dx: 300, dy: 350))
        carry("Files didn't get it", { FileManager.default.fileExists(atPath: store.appending(path: "Bravo.txt").path) }) { item("Bravo.txt").coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5)).press(forDuration: 3, thenDragTo: free, withVelocity: 90, thenHoldForDuration: 2) }
        shot("Files has it")
        free.tap() // the first touch only brings a window to the front
        sleep(1)
        // its icon is above the name
        try XCTUnwrap(mine("Above")).coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0)).withOffset(CGVector(dx: 0, dy: -45)).press(forDuration: 3, thenDragTo: item("Bravo.txt").coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)), withVelocity: 90, thenHoldForDuration: 2)
        wait("nothing came from Files", 30) { self.there("Family/\(self.here)/Above.txt") }
        shot("and the other way")
    }

    func testWithPhotos() throws {
        try begin()
        half(app, "Netspline", "Left")
        shot("on the left half")
        let photos = XCUIApplication(bundleIdentifier: "com.apple.mobileslideshow")
        photos.launch()
        sleep(6)
        _ = photos.buttons["Continue"].waitForExistence(timeout: 25)
        for _ in 0..<20 where photos.buttons["Continue"].exists { // it can't be pressed at first
            if photos.buttons["Continue"].isEnabled { photos.buttons["Continue"].tap() }
            sleep(2)
        }
        let no = XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons["Don’t Allow"].firstMatch
        if no.waitForExistence(timeout: 5) { no.tap() }
        half(photos, "Photos", "Right")
        app.activate()
        sleep(3)
        if no.waitForExistence(timeout: 8) { no.tap(); sleep(1) }
        shot("beside Photos")
        let title = photos.descendants(matching: .any).matching(labeled("Collections")).firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        title.withOffset(CGVector(dx: 100, dy: 500)).tap() // the first touch only brings a window to the front
        sleep(1)
        // the first photo is at the left of its half, below the title
        let photo = title.withOffset(CGVector(dx: -345, dy: 119))
        let came = { (try? FileManager.default.contentsOfDirectory(atPath: self.data.appending(path: "Family/\(self.here)").path))?.contains { ["jpg", "jpeg", "heic", "png"].contains(($0 as NSString).pathExtension.lowercased()) } == true }
        carry("no photo came", came) { photo.press(forDuration: 3, thenDragTo: item("Bravo.txt").coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)), withVelocity: 90, thenHoldForDuration: 2) }
        shot("a photo came")
    }

    func testMenus() throws {
        try begin()
        item("Box").click()
        let top = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0)), board = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        let bar = { (m: String) in [self.app, board].flatMap { [$0.menuBarItems[m].firstMatch, $0.buttons[m].firstMatch, $0.staticTexts[m].firstMatch] }.first { $0.exists && $0.isHittable } }
        // the name of the app in the status bar opens it
        let named = board.staticTexts["Netspline"].firstMatch
        named.exists ? named.tap() : board.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: 215, dy: 12)).tap()
        sleep(2)
        shot("menu bar")
        if bar("Go") == nil {
            top.withOffset(CGVector(dx: 0, dy: 1)).press(forDuration: 0, thenDragTo: top.withOffset(CGVector(dx: 0, dy: 300)), withVelocity: .fast, thenHoldForDuration: 0)
            sleep(2)
            shot("menu bar pulled")
        }
        for m in ["File", "Edit", "View", "Go"] {
            guard let b = bar(m) else {
                if let d = env["PAD_OUT"] { try? (app.debugDescription + board.debugDescription).write(toFile: d + "/menus.txt", atomically: true, encoding: .utf8) }
                return XCTFail("no menu \(m)")
            }
            b.tap()
            sleep(1)
            shot("menu \(m)")
        }
    }
}
