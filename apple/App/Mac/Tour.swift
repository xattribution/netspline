#if os(macOS) && DEBUG
    import AppKit
    import NetsplineKit
    import Quartz
    import SwiftUI

    /// Walks through the screens and takes a picture of each, also over SSH, where nobody is
    /// signed in at the screen (apple/mac-tour.sh). The views draw themselves, so glass is
    /// missing: it is the window server that makes it.
    @MainActor enum Tour {
        /// The menus of the real app, with their keys: Netspline --menus
        static func menus() {
            func say(_ m: NSMenu, _ depth: Int) {
                for i in m.items where !i.isSeparatorItem {
                    let f = i.keyEquivalentModifierMask, k = i.keyEquivalent.isEmpty ? "" : "   " + [(NSEvent.ModifierFlags.control, "⌃"), (.option, "⌥"), (.shift, "⇧"), (.command, "⌘")].filter { f.contains($0.0) }.map(\.1).joined() + i.keyEquivalent.unicodeScalars.map { $0.value < 33 || $0.value > 126 ? "<\($0.value)>" : String($0) }.joined()
                    print(String(repeating: "  ", count: depth) + i.title + k)
                    if let s = i.submenu { s.update(); say(s, depth + 1) }
                }
            }
            if let m = NSApp.mainMenu { say(m, 0) }
        }

        /// Copy and Paste in the menus of the real app: Netspline --edit, signed in by the tour.
        static func edit(_ m: Model) async {
            let n = m.calls
            if Desk.front == nil { m.engine.open?(id: "main") } // over SSH none comes by itself
            for _ in 0..<60 where m.state?.phase != .ready || m.devices.first(where: { $0.name == "Atlas" })?.online != true || Desk.front == nil { await wait(0.5) }
            guard let nas = m.devices.first(where: { $0.name == "Atlas" })?.id, let desk = Desk.front, let menu = NSApp.mainMenu?.items.compactMap(\.submenu).first(where: { $0.items.contains { $0.action == Selector(("paste:")) } }) else {
                return check(false, "the app has a window and an Edit menu")
            }
            func item(_ s: String) -> Bool { // whether it can be chosen, and chooses it
                menu.update()
                guard let i = menu.items.firstIndex(where: { $0.action == Selector((s)) }), menu.items[i].isEnabled else { return false }
                menu.performActionForItem(at: i)
                return true
            }
            let name = "from the menu.txt", from = URL.temporaryDirectory.appending(path: name), clip = NSPasteboard.withUniqueName()
            try? Data(name.utf8).write(to: from)
            Clipboard.board = clip
            clip.writeObjects([from as NSURL])
            desk.trail.visit(.files, .folder(Spot(device: nas, path: "Family")))
            await wait(3)
            check(!item("copy:"), "Copy can't be chosen while nothing is")
            check(item("paste:"), "Paste can be chosen in the menu")
            var there = false
            for _ in 0..<16 where !there {
                await wait(0.5)
                there = ((try? await n.list(nas, "Family"))?.entries ?? []).contains { $0.name == name }
            }
            check(there, "and pastes")
            _ = try? await n.delete(nas, ["Family/" + name])
            print("ENDED")
        }

        /// Nothing limits its size, and it acts as the one in front.
        private final class Plain: NSWindow {
            override func constrainFrameRect(_ r: NSRect, to _: NSScreen?) -> NSRect { r }
            override var isKeyWindow: Bool { true }
            override var isMainWindow: Bool { true }
        }

        private static var out = URL.temporaryDirectory
        private static var look = ""

        static func run(_ to: URL) {
            out = to
            setlinebuf(stdout)
            let app = NSApplication.shared, m = Model(engine: Engine())
            Carried.calls = m.engine.calls
            m.follow()
            let d = Ending() // it is what lets Quick Look in
            d.model = m
            app.delegate = d
            d.applicationWillFinishLaunching(Notification(name: NSApplication.willFinishLaunchingNotification))
            Task {
                do {
                    let a = CommandLine.arguments
                    if a.contains("reveal") { try await jumps(m) } else if a.contains("see") { try await see(m) } else if a.contains("hands") { try await hands(m, d) } else { try await walk(m, d) }
                } catch { print("TOUR FAILED", error) }
                m.engine.stop()
                print("ENDED")
                exit(0)
            }
            app.run()
        }

        private static func window(_ v: some View, _ w: Double = 1180, _ h: Double = 760) -> NSWindow {
            let c = NSHostingController(rootView: v.environment(\.appearsActive, true))
            (c.sizingOptions, c.sceneBridgingOptions) = ([], .all)
            let x = Plain(contentRect: NSRect(x: 0, y: 0, width: w, height: h), styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView], backing: .buffered, defer: false)
            x.isReleasedWhenClosed = false
            x.identifier = .init("main tour")
            x.contentViewController = c
            x.setFrame(NSRect(x: 0, y: 0, width: w, height: h), display: true)
            x.makeKeyAndOrderFront(nil)
            return x
        }

        private static func wait(_ s: Double = 1.2) async { try? await Task.sleep(for: .seconds(s)) }

        private static func picture(_ v: NSView, _ size: NSSize? = nil) -> NSImage {
            let i = NSImage(size: v.bounds.size)
            let r = v.bitmapImageRepForCachingDisplay(in: v.bounds)!
            v.cacheDisplay(in: v.bounds, to: r)
            i.addRepresentation(r)
            return i
        }

        private static func all<T: NSView>(_ v: NSView, _: T.Type) -> [T] { (v as? T).map { [$0] } ?? v.subviews.flatMap { all($0, T.self) } }

        private static func shot(_ name: String, _ w: NSWindow) async throws {
            for (i, x) in ([w] + NSApp.windows.filter { $0 !== w && $0.isVisible && $0.className.contains("Sheet") }).enumerated() {
                all(x.contentView!, NSTableView.self).forEach { $0.tile(); $0.sizeLastColumnToFit() }
                x.displayIfNeeded()
                let top = x.contentView!.superview!, s = top.bounds.size
                let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(s.width * 2), pixelsHigh: Int(s.height * 2), bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
                rep.size = s
                NSGraphicsContext.saveGraphicsState()
                NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
                NSApp.effectiveAppearance.performAsCurrentDrawingAppearance {
                    NSColor.windowBackgroundColor.setFill()
                    NSRect(origin: .zero, size: s).fill()
                    picture(top).draw(in: NSRect(origin: .zero, size: s))
                    for o in all(top, NSOutlineView.self) { // what lies on glass; what is chosen would be black without it
                        guard let c = o.enclosingScrollView, o.style == .sourceList || c.bounds.width < 400, s.width > 600 else { continue } // the sidebar
                        let f = c.convert(c.bounds, to: top)
                        NSColor.underPageBackgroundColor.blended(withFraction: 0.75, of: .windowBackgroundColor)?.setFill()
                        f.fill()
                        let had = o.selectionHighlightStyle, y = f.maxY - c.contentInsets.top - o.bounds.height
                        if o.selectedRow >= 0 {
                            let r = o.rect(ofRow: o.selectedRow)
                            NSColor.unemphasizedSelectedContentBackgroundColor.setFill()
                            NSBezierPath(roundedRect: NSRect(x: f.minX + 10, y: y + o.bounds.height - r.maxY, width: f.width - 20, height: r.height), xRadius: 8, yRadius: 8).fill()
                            o.selectionHighlightStyle = .none
                        }
                        defer { o.selectionHighlightStyle = had }
                        picture(o).draw(in: NSRect(x: f.minX, y: y, width: o.bounds.width, height: o.bounds.height))
                    }
                }
                NSGraphicsContext.restoreGraphicsState()
                try rep.representation(using: .png, properties: [:])!.write(to: out.appending(path: "\(name)\(i > 0 ? "-sheet" : "")-\(look).png"))
            }
            print("picture", name, look)
        }

        private static func key(_ w: NSWindow, _ c: String, _ code: UInt16, _ m: NSEvent.ModifierFlags = []) {
            for t in [NSEvent.EventType.keyDown, .keyUp] { w.sendEvent(NSEvent.keyEvent(with: t, location: .zero, modifierFlags: m, timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: w.windowNumber, context: nil, characters: c, charactersIgnoringModifiers: c, isARepeat: false, keyCode: code)!) }
        }

        private static func check(_ ok: Bool, _ what: String) { print(ok ? "ok" : "WRONG", what) }

        // MARK: the way

        private static func walk(_ m: Model, _ end: Ending) async throws {
            let env = ProcessInfo.processInfo.environment, n = m.calls
            var desk = Desk(), w = window(Root(desk: desk).environment(\.model, m))
            for _ in 0..<40 where m.state == nil { await wait(0.25) }
            func both(_ name: String, _ x: NSWindow? = nil) async throws {
                for d in [false, true] {
                    look = d ? "dark" : "light"
                    NSApp.appearance = NSAppearance(named: d ? .darkAqua : .aqua)
                    await wait(0.5)
                    try await shot(name, x ?? w)
                }
            }
            if m.state?.phase == .welcome {
                try await both("01-start")
                let x = window(Welcome(state: m.state!, asking: .server).environment(\.model, m), 900, 600)
                await wait()
                for c in "127.0.0.1:1" { key(x, String(c), 0) }
                try await both("01-server", x)
                key(x, "\r", 36)
                await wait(2)
                try await both("01-no-server", x)
                x.close()
                check(m.state?.phase == .welcome, "a wrong address opens no browser")
                try await n.useServer(env["NETSPLINE_SERVER"]!)
                await wait()
                try await both("02-sign-in")
                try await n.join(code: env["TOUR_CODE"]!)
                for _ in 0..<60 where m.state?.phase != .ready { await wait(0.5) }
                await wait(2)
                try await both("03-first-folders")
                try await n.share(folder: URL(filePath: env["HOME"]! + "/Documents"))
                try await n.share(folder: URL(filePath: env["HOME"]! + "/Pictures"))
                await m.refresh()
                w.close()
                (desk, w) = { let d = Desk(); return (d, window(Root(desk: d).environment(\.model, m))) }()
            }
            check(m.state?.phase == .ready, "signed in")
            await wait(6)
            try await both("04-files")
            guard let nas = m.devices.first(where: { $0.name == "Atlas" })?.id, let mac = m.state?.device.id else { return print("WRONG no Atlas") }

            let photos = Spot(device: nas, path: "Photos/Canada 2026")
            UserDefaults.standard.set(false, forKey: "grid")
            UserDefaults.standard.set(true, forKey: "beside")
            desk.trail.visit(.files, .folder(photos))
            await wait(3)
            try await both("05-list")
            check(all(w.contentView!, NSOutlineView.self).contains { o in (0..<o.numberOfRows).contains { o.level(forRow: $0) > 1 } }, "the sidebar opens a device and has its folders")
            key(w, "\u{F701}", 125, .function) // down
            await wait(2.5)
            check(desk.picked.entries.count == 1, "an arrow key chooses the first file")
            try await both("06-list-chosen")
            key(w, "\u{F701}", 125, [.function, .shift])
            await wait(1)
            check(desk.picked.entries.count == 2, "with shift, two")
            try await both("07-list-two")
            UserDefaults.standard.set(true, forKey: "grid")
            await wait(3)
            try await both("08-icons")
            key(w, "a", 0, .command)
            await wait(0.6)
            check(desk.picked.entries.count == 7, "⌘A chooses all icons: \(desk.picked.entries.map(\.name))")
            key(w, "\u{F703}", 124, .function)
            await wait(1.5)
            check(desk.picked.entries.count == 1, "the arrow keys work among icons")
            try await both("09-icons-chosen")
            desk.trail.visit(.files, .folder(Spot(device: nas, path: "Documents")))
            await wait(2)
            try await both("10-icons-documents")
            UserDefaults.standard.set(false, forKey: "grid")
            await wait(1)
            try await both("11-list-documents")

            // thousands of files
            let t = Date.now
            desk.trail.visit(.files, .folder(Spot(device: nas, path: "Photos/Camera uploads")))
            for _ in 0..<200 where m.seen[Spot(device: nas, path: "Photos/Camera uploads")] == nil { await wait(0.05) }
            print("5000 files are there after", Date.now.timeIntervalSince(t).formatted(.number.precision(.fractionLength(2))), "s")
            await wait(1)
            for (c, k) in zip("img_4321", [34, 46, 5, 27, 21, 20, 19, 18] as [UInt16]) { key(w, String(c), k) }
            await wait(1.5)
            check(desk.picked.entries.map(\.name) == ["IMG_4321.jpg"], "typing a name goes to it: \(desk.picked.entries.map(\.name))")
            try await both("11-many")
            UserDefaults.standard.set(true, forKey: "grid")
            await wait(2.5)
            try await both("11-many-icons")
            UserDefaults.standard.set(false, forKey: "grid")
            desk.trail.visit(.files, .folder(Spot(device: nas, path: "Photos")))
            await wait(1)
            desk.query = "blue"
            await wait(2)
            try await both("11-search-near")
            desk.query = ""

            // quicker than previews can come and go
            for i in 0..<30 {
                desk.trail.visit(.files, .folder(Spot(device: i % 3 == 0 ? mac : nas, path: i % 2 == 0 ? "Documents" : "Photos/Canada 2026")))
                await wait(0.1 + Double(i % 5) * 0.12)
                for _ in 0..<(i % 4) {
                    key(w, "\u{F701}", 125, .function)
                    await wait(0.15)
                }
            }
            check(true, "going from folder to folder in haste")

            // a folder of this Mac's own, and what can be done in it
            let own = Spot(device: mac, path: "Documents")
            desk.trail.visit(.files, .folder(own))
            await wait(2)
            try await both("12-own-folder")

            for (name, tab) in [("13-links", Tabs.links), ("14-transfers", .transfers), ("15-devices", .devices), ("16-activity", .activity), ("17-ais", .ais), ("18-deleted", .deleted), ("19-device-files", .device(nas))] {
                desk.trail.visit(tab)
                await wait(3)
                try await both(name)
            }
            desk.trail.visit(.devices, .device(nas))
            await wait(1.5)
            try await both("20-device")
            if let l = try await n.shares(nas).first(where: { $0.on }) {
                desk.trail.visit(.links, .link(nas, l.id))
                await wait(2.5)
                try await both("21-link")
            }
            desk.query = "boat"
            await wait(2)
            try await both("22-search")
            desk.query = ""

            let boat = try await n.list(nas, "Photos").entries.first { !$0.dir }!
            for (name, s) in [("23-share", Desk.Sheet.share(nas, boat)), ("24-receive", .receive(nil)), ("25-copy", .copy(nas, [boat])), ("26-move", .move(nas, [boat])), ("27-info", .info(nas, boat)), ("28-add-device", .addDevice)] {
                desk.sheet = s
                await wait(2)
                try await both(name)
                desk.sheet = nil
                await wait(1)
            }
            w.setFrame(NSRect(x: 0, y: 0, width: 760, height: 440), display: true)
            desk.trail.visit(.files, .folder(photos))
            await wait(2)
            try await both("29-small-window")

            for i in 0..<3 {
                let s = window(SettingsWindow(tab: i).environment(\.model, m), 560, 520)
                await wait(2)
                try await both("3\(i)-settings", s)
                s.close()
            }
            let c = window(FirstCode {}.environment(\.model, m), 900, 620)
            await wait(2)
            try await both("33-first-code", c)
            c.close()
            try await act(m, nas, mac)
            try await hands(m, end)
            w.setFrame(NSRect(x: 0, y: 0, width: 1180, height: 760), display: true)
            desk.trail.visit(.transfers)
            await wait(3)
            try await both("34-transfers")
            desk.sheet = .approve(try m.state?.joins.first ?? JSONDecoder().decode(AppState.Join.self, from: Data(#"{"id":"none","kind":"ios","created":800000000,"ip":"192.168.1.20"}"#.utf8)))
            await wait(2)
            try await both("35-approve")
            desk.sheet = nil
            var s = m.state!
            for (name, ask, code) in [("36-digits", "", "482913"), ("37-confirm", "confirm", "482913"), ("38-waiting", "", "")] {
                (s.phase, s.approve.ask, s.approve.code, s.approve.waiting) = (.approve, ask, code, "device")
                let x = window(Welcome(state: s).environment(\.model, m), 900, 600)
                await wait()
                try await both(name, x)
                x.close()
            }
        }

        // MARK: what can't be seen in a picture

        private static func act(_ m: Model, _ nas: String, _ mac: String) async throws {
            let n = m.calls, photos = Spot(device: nas, path: "Photos"), docs = Spot(device: nas, path: "Documents")
            func names(_ s: Spot) async -> [String] { ((try? await n.list(s.device, s.path))?.entries ?? []).map(\.name) }
            func until(_ what: String, _ f: () async -> Bool) async {
                for _ in 0..<40 { if await f() { return check(true, what) }; await wait(0.5) }
                check(false, what)
            }
            let from = URL.temporaryDirectory.appending(path: UUID().uuidString)
            try FileManager.default.createDirectory(at: from.appending(path: "Trip/Day 1"), withIntermediateDirectories: true)
            try Data("hello".utf8).write(to: from.appending(path: "Trip/Day 1/a.txt"))
            try Data("note".utf8).write(to: from.appending(path: "note.txt"))
            let undo = UndoManager()
            m.put([.file(from.appending(path: "note.txt")), .file(from.appending(path: "Trip"))], into: docs, undo: undo)
            await until("a file and a folder let go here arrive") { let l = await names(docs), d = await names(docs.into("Trip/Day 1")); return l.contains("note.txt") && d == ["a.txt"] }

            let note = try await n.list(nas, "Documents").entries.first { $0.name == "note.txt" }!
            m.put([.entry(Carried(device: nas, entry: note))], into: photos, undo: undo)
            await until("within a device it is moved") { let a = await names(photos), b = await names(docs); return a.contains("note.txt") && !b.contains("note.txt") }
            undo.undo()
            await until("and undo brings it back") { await names(docs).contains("note.txt") }
            m.put([.entry(Carried(device: nas, entry: note))], into: Spot(device: mac, path: "Documents"), undo: undo)
            await until("to another device it is copied") { let a = await names(Spot(device: mac, path: "Documents")), b = await names(docs); return a.contains("note.txt") && b.contains("note.txt") }

            let p = NSItemProvider()
            p.register(Carried(device: nas, entry: note))
            print("types offered", p.registeredTypeIdentifiers, p.suggestedName ?? "-")
            let got: String? = await withCheckedContinuation { c in _ = p.loadFileRepresentation(forTypeIdentifier: "public.data") { u, _ in c.resume(returning: u.map { "\($0.lastPathComponent) \((try? String(contentsOf: $0, encoding: .utf8)) ?? "")" }) } }
            check(got?.hasSuffix("note") == true, "a file dragged out is that file: \(got ?? "nothing")")
            let trip = try await n.list(nas, "Documents").entries.first { $0.name == "Trip" }!
            let whole = try await Opened.whole(n, nas, trip)
            check(FileManager.default.fileExists(atPath: whole.appending(path: "Day 1/a.txt").path), "a folder dragged out is a folder again: \(whole.lastPathComponent)")
            m.download(Desk(), nas, [note])
            await until("a download is in Downloads") { (try? String(contentsOf: URL.downloadsDirectory.appending(path: "note.txt"), encoding: .utf8)) == "note" }
            await m.run { try await $0.setDrive(true) }
            await m.refresh()
            await until("the drive is there") { await m.refresh(); return m.state?.drive?.path.isEmpty == false && m.state?.drive?.on == true }
            let there = await m.real(nas, note)
            check(there.flatMap { try? String(contentsOf: $0, encoding: .utf8) } == "note", "with the drive another device's file is opened in it: \(there?.path ?? "nothing")")
            if let film = try await n.list(nas, "Films").entries.first(where: { Film.plays($0) }) {
                let desk = Desk()
                desk.open(m, nas, film)
                await until("a film of another device plays in the app, also with the drive on") { desk.look.screen.on }
                desk.look.screen.close()
            } else { check(false, "there is a film") }
            await m.run { try await $0.setDrive(false) }
            let here = await m.real(mac, note)
            check(here?.path.hasSuffix("Documents/note.txt") == true, "this Mac's own file is opened where it is: \(here?.path ?? "nothing")")
        }

        // MARK: links

        /// Links to a file of this Mac, made in the sheet, and what someone without the account
        /// gets from them. The server's address is one that nobody but curl finds.
        private static func links(_ m: Model, _ desk: Desk, _ w: NSWindow, _ nas: String, _ mac: String) async throws {
            let n = m.calls, env = ProcessInfo.processInfo.environment, path = "Documents/Shopping.txt", server = "https://atlas.example.com:48824/s/"
            let want = try Data(contentsOf: URL(filePath: env["HOME"]! + "/" + path)), make = NSPoint(x: 407, y: 32)
            func until(_ what: String, _ f: () async -> Bool) async {
                for _ in 0..<24 { if await f() { return check(true, what) }; await wait(0.5) }
                check(false, what)
            }
            func both(_ name: String) async throws {
                for d in [false, true] {
                    (look, NSApp.appearance) = (d ? "dark" : "light", NSAppearance(named: d ? .darkAqua : .aqua))
                    await wait(1.5) // also for who takes pictures of the screen
                    try await shot(name, w)
                }
                NSApp.appearance = nil
            }
            func curl(_ u: String) async -> Data? {
                await Task.detached {
                    let p = Process(), out = Pipe()
                    (p.executableURL, p.arguments, p.standardOutput) = (URL(filePath: "/usr/bin/curl"), ["-sf", "--resolve", "atlas.example.com:48824:127.0.0.1", "--cacert", env["SSL_CERT_FILE"]!, u], out)
                    guard (try? p.run()) != nil else { return nil }
                    let d = out.fileHandleForReading.readDataToEndOfFile()
                    p.waitUntilExit()
                    return p.terminationStatus == 0 ? d : nil
                }.value
            }
            func made() async -> Share? { try? await n.shares(nas, of: path, on: mac).first }
            func sheet(_ s: Desk.Sheet) async -> NSWindow? {
                desk.sheet = s
                for _ in 0..<20 where w.attachedSheet == nil { await wait(0.3) }
                await wait(2.5)
                return w.attachedSheet
            }
            func close() async {
                desk.sheet = nil
                for _ in 0..<10 where w.attachedSheet != nil { await wait(0.3) }
                await wait(0.5)
            }
            for _ in 0..<20 where (try? await n.list(mac, "Documents"))?.entries.isEmpty != false { await wait(0.5) }
            let e = try await n.list(mac, "Documents").entries.first { $0.path == path }!
            UserDefaults.standard.set(false, forKey: "grid")
            try await n.rename(to: "MacBook") // the lines stand elsewhere under a long name
            await m.refresh()

            guard let s = await sheet(.share(mac, e)) else { return check(false, "the sheet opens") }
            try await both("50-link-of-this-mac")
            Hands.press(s, make)
            await until("a link to a file of this Mac is made on the server") { await made() != nil }
            await wait(2)
            try await both("51-link-made")
            guard let l = await made() else { return }
            check(l.url.hasPrefix(server) && l.onDevice == mac, "it has the server's address: \(l.url)")
            check(((try? await n.shares(mac, of: path)) ?? [l]).isEmpty, "and none was made on the Mac")
            let got = await curl(l.url + "/raw")
            check(got == want, "curl gets the file with it: \(got?.count ?? -1) of \(want.count) bytes")
            await close()
            desk.trail.visit(.files, .folder(Spot(device: mac, path: "Documents")))
            await wait(2.5)
            check(m.links(mac, e) == 1, "the file has the mark of a link")
            try await both("52-file-with-link")
            desk.trail.visit(.links)
            await wait(3)
            try await both("53-links")
            desk.trail.visit(.links, .link(nas, l.id))
            await wait(3)
            try await both("54-link-page")
            _ = await sheet(.share(mac, e))
            check(await made()?.id == l.id, "the sheet makes no other one")
            await close()
            var c = ShareChange()
            c.revoked = true
            _ = try await n.change(nas, l.id, c)
            check(await curl(l.url + "/raw") == nil, "turned off, it opens no more")
            try await n.deleteLink(nas, l.id)

            // one that an older version made on the Mac itself
            c = ShareChange()
            (c.expiresHours, c.maxDownloads, c.note) = (24, 5, "For the weekend")
            let old = try await n.makeLink(mac, path, c)
            check(old.opens != .anywhere, "a link of the Mac's own: \(old.url)")
            _ = await sheet(.share(mac, e))
            try await both("55-old-link")
            if let s = w.attachedSheet { Hands.press(s, NSPoint(x: 134, y: s.frame.height - 234)) } // Make a Link That Opens Anywhere
            await until("the sheet makes a better one") { await made() != nil }
            await wait(2)
            try await both("56-new-link")
            let new = await made(), was = try await n.shares(mac).first { $0.id == old.id }
            check(new?.expires == old.expires && new?.maxDownloads == 5 && new?.note == "For the weekend", "it ends as the old one would: \(new?.maxDownloads ?? -1)")
            check(was?.on == false, "the old one is off")
            if let new {
                check(await curl(new.url + "/raw") == want, "curl gets the file with the new one")
                try await n.deleteLink(nas, new.id)
            }
            await close()
            try await n.deleteLink(mac, old.id)
            await m.readFar()
        }

        // MARK: with the mouse and the keys

        /// Every kind of file of ci/view, opened as a person does.
        private static func see(_ m: Model) async throws {
            guard try await signedIn(m) != nil else { return check(false, "there is Atlas") }
            UserDefaults.standard.set(false, forKey: "beside")
            let desk = Desk(), w = window(Root(desk: desk).environment(\.model, m))
            await See.run(m, desk, out)
            w.close()
        }

        /// Signs in, unless the tour did it already, and waits for the other device.
        private static func signedIn(_ m: Model) async throws -> String? {
            let env = ProcessInfo.processInfo.environment
            for _ in 0..<20 where m.state == nil { await wait(0.5) }
            if m.state?.phase != .ready, let code = env["TOUR_CODE"], let server = env["NETSPLINE_SERVER"] {
                try await m.calls.useServer(server)
                try await m.calls.join(code: code)
                for _ in 0..<60 where m.state?.phase != .ready { await wait(0.5) }
                try await m.calls.share(folder: URL(filePath: env["HOME"]! + "/Documents"))
            }
            for _ in 0..<60 where m.state?.phase != .ready { await wait(0.5) }
            await m.refresh()
            for _ in 0..<40 where m.devices.first(where: { $0.name == "Atlas" })?.online != true { await wait(0.5) }
            return m.devices.first { $0.name == "Atlas" }?.id
        }

        /// Show in Folder: from a link, to the last of thousands, to what is gone, and what is on
        /// the screen while it lights up. The screen itself is taken, so with somebody signed in at it.
        private static func jumps(_ m: Model) async throws {
            Hands.watch()
            guard let nas = try await signedIn(m) else { return check(false, "there is Atlas") }
            let n = m.calls
            print("  Reduce Motion is", NSWorkspace.shared.accessibilityDisplayShouldReduceMotion ? "on, so it only fades" : "off, so it lights up twice")
            try await n.makeFolder(nas, "Documents/Jump")
            UserDefaults.standard.set(true, forKey: "setup")
            UserDefaults.standard.set(false, forKey: "beside")
            let desk = Desk(), w = window(Root(desk: desk).environment(\.model, m)), screen = NSScreen.screens[0]
            w.setFrameOrigin(NSPoint(x: screen.visibleFrame.minX, y: screen.visibleFrame.maxY - w.frame.height))
            w.level = .floating
            NSApp.setActivationPolicy(.regular)
            NSApp.activate()
            w.makeKeyAndOrderFront(nil)
            await wait(1)
            if !NSApp.isActive, Hands.may { await Hands.tap(w.convertPoint(toScreen: NSPoint(x: 500, y: 120))) }
            func camera(_ name: String, _ more: [String]) {
                let p = Process(), f = w.frame
                (p.executableURL, p.arguments) = (URL(filePath: "/usr/sbin/screencapture"), ["-x"] + more + ["-R\(Int(f.minX)),\(Int(screen.frame.maxY - f.maxY)),\(Int(f.width)),\(Int(f.height))", out.appending(path: name).path])
                try? p.run()
            }
            /// Pictures of the next moments, by when each was begun.
            func film(_ name: String) {
                camera(name + ".mov", ["-v", "-V6"])
                Task { for i in 0..<24 { camera("\(name)-\(String(format: "%04d", i * 130)).png", []); try? await Task.sleep(for: .milliseconds(130)) } }
            }
            func glows() -> Int { Hands.views(w.contentView!.superview!).count { $0 is Glow } }
            func chosen(_ what: String, _ path: String, _ folder: String, _ grid: Bool) async {
                var glowed = 0, there = false
                for _ in 0..<120 {
                    there = desk.picked.entries.map(\.path) == [path] && desk.trail.here.stop == .folder(Spot(device: nas, path: folder))
                    glowed = max(glowed, glows())
                    if there, grid || glowed > 0 { break }
                    await wait(0.05)
                }
                check(there, "\(what): it is chosen in the folder above: \(desk.picked.entries.map(\.path))")
                if !grid {
                    check(glowed == 1, "\(what): its row lights up: \(glowed)")
                    if let t = Hands.table(w), t.selectedRow >= 0 {
                        let r = t.rect(ofRow: t.selectedRow), v = t.visibleRect
                        check(v.contains(r), "\(what): in view, row \(t.selectedRow) of \(t.numberOfRows), \(Int(r.midY - v.minY)) of \(Int(v.height))")
                        check(w.firstResponder === t, "\(what): with the keys on it")
                    } else { check(false, "\(what): a row is chosen") }
                }
                await wait(2)
                check(glows() == 0, "\(what): and it ends")
            }
            let photos = Stop.folder(Spot(device: nas, path: "Photos"))
            let link = try await n.shares(nas).first { $0.path == "Photos/Canada 2026" }
            for grid in [false, true] {
                let as_ = grid ? "icons" : "the list"
                UserDefaults.standard.set(grid, forKey: "grid")
                NSApp.appearance = NSAppearance(named: grid ? .darkAqua : .aqua)
                desk.trail.visit(.links, link.map { .link(nas, $0.id) })
                await wait(4)
                camera("60-link-\(grid ? "icons" : "list").png", [])
                await wait(1)
                film("61-from-link-\(grid ? "icons" : "list")")
                await wait(0.6)
                // where the button is depends on what stands above it, so the pointer looks for it
                if Hands.may {
                    for y in stride(from: 40.0, to: 240, by: 24) where desk.trail.here.stop != photos { await Hands.tap(w.convertPoint(toScreen: NSPoint(x: 460, y: y))) }
                    check(desk.trail.here.stop == photos, "\(as_): the pointer finds Show in Folder on the page of the link")
                } else { print("not tried: the button on the page of a link, because this Mac doesn't let a program move the pointer") }
                if desk.trail.here.stop != photos { desk.show(nas, ["Photos/Canada 2026"]) }
                await chosen("\(as_), from a link to a folder", "Photos/Canada 2026", "Photos", grid)

                await wait(5) // the film before this one ends
                film("62-many-\(grid ? "icons" : "list")")
                await wait(0.6)
                desk.show(nas, ["Photos/Camera uploads/IMG_3001.jpg"])
                await chosen("\(as_), one of 5000", "Photos/Camera uploads/IMG_3001.jpg", "Photos/Camera uploads", grid)
                await wait(4)
                camera("63-after-\(grid ? "icons" : "list").png", [])
                await wait(1)

                desk.trail.back()
                await wait(1)
                desk.trail.ahead()
                var again = 0
                for _ in 0..<30 { again = max(again, glows()); await wait(0.05) }
                check(again == 0 && desk.jump == nil && desk.picked.entries.isEmpty, "\(as_): coming back it isn't pointed at again")

                // a shared folder itself: the list of the device's folders
                desk.show(nas, ["Photos"])
                await chosen("\(as_), a folder that is shared", "Photos", "", grid)

                // in the folder on screen, and one that went away since
                let f = "Documents/Jump/\(grid ? "a" : "b").txt"
                try await n.copy(from: nas, "Documents/Budget 2027.txt", to: nas, f)
                for _ in 0..<20 where ((try? await n.list(nas, "Documents/Jump"))?.entries.contains { $0.path == f }) != true { await wait(0.3) }
                desk.show(nas, [f])
                await chosen("\(as_), a new file", f, "Documents/Jump", grid)
                desk.trail.visit(.files)
                await wait(1)
                _ = try await n.delete(nas, [f])
                m.trouble = nil
                desk.show(nas, [f])
                for _ in 0..<40 where m.trouble == nil { await wait(0.1) }
                check(m.trouble?.contains("isn’t in this folder any more") == true && desk.trail.here.stop == .folder(Spot(device: nas, path: "Documents/Jump")), "\(as_): of one that is gone it says so: \(m.trouble ?? "nothing")")
                m.trouble = nil
                await wait(1)
            }
            _ = try? await n.delete(nas, ["Documents/Jump"])
            await wait(1)
        }

        private static func hands(_ m: Model, _ end: Ending) async throws {
            Hands.watch()
            let kept = Hands.keepDrags(), env = ProcessInfo.processInfo.environment
            check(kept || Hands.may, "drags can be tried in one way or the other")
            if !kept { print("not tried: what a drag holds, because this macOS begins one in another way") }
            guard let nas = try await signedIn(m), let mac = m.state?.device.id else { return check(false, "there is Atlas") }
            let n = m.calls, tmp = URL.temporaryDirectory.appending(path: UUID().uuidString), home = "Documents/Hands", at = Spot(device: nas, path: home)
            func dir(_ s: String) throws -> URL {
                let u = tmp.appending(path: s + " " + UUID().uuidString.prefix(4))
                try FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
                return u
            }
            func file(_ name: String) throws -> URL {
                let u = try dir("from").appending(path: name)
                try Data(name.utf8).write(to: u)
                return u
            }
            func names(_ p: String) async -> [String] { ((try? await n.list(nas, p))?.entries ?? []).map(\.name).sorted() }
            func until(_ what: String, _ f: () async -> Bool) async {
                for _ in 0..<16 { if await f() { return check(true, what) }; await wait(0.5) }
                check(false, what)
            }
            if CommandLine.arguments.contains("links") {
                let desk = Desk()
                return try await links(m, desk, window(Root(desk: desk).environment(\.model, m)), nas, mac)
            }
            _ = try? await n.delete(nas, [home])
            try await n.makeFolder(nas, home)
            for f in ["A folder", "B empty"] { try await n.makeFolder(nas, home + "/" + f) }
            try await n.copy(from: nas, "Documents/Budget 2027.txt", to: nas, home + "/A folder/in.txt")
            let pics = try await n.list(nas, "Photos/Canada 2026").entries.filter { $0.ext == "jpg" }
            for (p, to) in zip(pics, ["c.jpg", "d.jpg"]) { try await n.copy(from: nas, p.path, to: nas, home + "/" + to) }
            await until("the folder for this is ready") { await names(home) == ["A folder", "B empty", "c.jpg", "d.jpg"] }
            UserDefaults.standard.set(false, forKey: "beside") // it fetches what is chosen
            let desk = Desk(), w = window(Root(desk: desk).environment(\.model, m))
            func go(_ s: Spot, _ grid: Bool) async {
                UserDefaults.standard.set(grid, forKey: "grid")
                desk.trail.visit(.files)
                await wait(0.5)
                desk.trail.visit(.files, .folder(s))
                await wait(2.5)
            }
            func size(_ s: String) async -> Int64 { ((try? await n.list(nas, home))?.entries.first { $0.name == s })?.size ?? -1 }
            func edit(_ s: String) -> Bool { // as the menu does it: along the responders, and the delegate last
                let s = Selector((s))
                if w.firstResponder?.tryToPerform(s, with: nil) == true { return true }
                guard let d = NSApp.delegate as? NSObject, d.responds(to: s) else { return false }
                d.perform(s, with: nil)
                return true
            }

            for grid in [false, true] {
                let as_ = grid ? "icons" : "the list", want = await size("c.jpg")
                if kept {
                    // out
                    await go(at, grid)
                    Hands.begun = []
                    Hands.click(w, Hands.spot(2, grid, w), drag: NSSize(width: 60, height: -60))
                    await wait(1.5)
                    check(Hands.begun.count == 1, "\(as_): a photo can be dragged: \(Hands.begun.count)")
                    let photo = Hands.begun
                    if let i = photo.first {
                        let u = await Hands.finder(i, into: try dir("Desktop")), b = u.flatMap { try? Data(contentsOf: $0) } ?? Data()
                        check(u?.lastPathComponent == "c.jpg" && Int64(b.count) == want && NSImage(data: b) != nil, "\(as_): Finder gets the photo: \(u?.lastPathComponent ?? "nothing"), \(b.count) of \(want) bytes")
                    }
                    await go(at, grid) // the clicks are over
                    Hands.begun = []
                    Hands.click(w, Hands.spot(0, grid, w), drag: NSSize(width: 60, height: -60))
                    await wait(1.5)
                    if let i = Hands.begun.first {
                        let u = await Hands.finder(i, into: try dir("Desktop"))
                        check(u?.lastPathComponent == "A folder" && u.map { FileManager.default.fileExists(atPath: $0.appending(path: "in.txt").path) } == true, "\(as_): Finder gets a folder as a folder")
                    } else { check(false, "\(as_): a folder can be dragged") }
                    await go(at, grid)
                    key(w, "\u{F701}", 125, .function)
                    await wait(0.4)
                    if grid { key(w, "a", 0, .command) } else { _ = edit("selectAll:") }
                    await wait(0.8)
                    Hands.begun = []
                    Hands.click(w, Hands.spot(3, grid, w), drag: NSSize(width: 60, height: -60))
                    await wait(1.5)
                    let to = try dir("Desktop")
                    for i in Hands.begun { _ = await Hands.finder(i, into: to) }
                    let came = ((try? FileManager.default.contentsOfDirectory(atPath: to.path)) ?? []).sorted()
                    let full = (try? Data(contentsOf: to.appending(path: "c.jpg")).count).map(Int64.init) == want
                    check(came == ["A folder", "B empty", "c.jpg", "d.jpg"] && full, "\(as_): Finder gets all that is chosen: \(came) of \(desk.picked.entries.count), \(Hands.begun.count) dragged")

                    // within Netspline
                    if let i = photo.first?.item as? any NSPasteboardWriting {
                        await go(at, grid)
                        Opened.clear()
                        let ok = await Hands.drop(Hands.board([i]), at: Hands.spot(1, grid, w), in: w)
                        await until("\(as_): a photo let go on a folder here is moved into it: \(ok)") { let a = await names(home), b = await names(home + "/B empty"); return !a.contains("c.jpg") && b == ["c.jpg"] }
                        check(Opened.size() == 0, "\(as_): nothing was fetched for that")
                        try? await n.move(nas, from: home + "/B empty/c.jpg", to: home + "/c.jpg")
                    }
                }

                // with the real pointer, where it may be moved
                if Hands.may {
                    let stood = w.frame, menu = NSScreen.screens[0].visibleFrame
                    print("  the screen:", menu)
                    w.setFrameOrigin(NSPoint(x: min(menu.minX, menu.maxX - stood.width - 140), y: menu.maxY - stood.height))
                    w.level = .floating
                    NSApp.setActivationPolicy(.regular)
                    NSApp.activate()
                    if env["TOUR_DESKTOP"] != nil { NSApp.hideOtherApplications(nil) }
                    w.makeKeyAndOrderFront(nil)
                    await go(at, grid)
                    Hands.real = true
                    func on(_ p: NSPoint) -> NSPoint { w.convertPoint(toScreen: p) }
                    if !NSApp.isActive { // the system doesn't let every app come to the front, and the first click only does that
                        await Hands.tap(on(NSPoint(x: 500, y: 120)))
                        for _ in 0..<20 where !NSApp.isActive { await wait(0.2) }
                    }
                    check(NSApp.isActive, "\(as_): the app is in front")
                    let from = Hands.spot(2, grid, w), into = Hands.spot(1, grid, w)
                    for (what, by, to) in [("straight", nil, into), ("around", NSPoint(x: from.x + 120, y: from.y - 80), into)] + (grid ? [] : [("onto another column", nil, NSPoint(x: into.x + 560, y: into.y))]) as [(String, NSPoint?, NSPoint)] {
                        await go(at, grid)
                        await Hands.carry(on(from), on(to), by: by.map(on))
                        await until("\(as_): the pointer carries a photo into a folder, \(what)") { let a = await names(home), b = await names(home + "/B empty"); return !a.contains("c.jpg") && b == ["c.jpg"] }
                        try? await n.move(nas, from: home + "/B empty/c.jpg", to: home + "/c.jpg")
                    }
                    await go(at, grid)
                    await Hands.tap(on(Hands.spot(2, grid, w)))
                    await wait(1)
                    check(desk.picked.entries.map(\.name) == ["c.jpg"], "\(as_): after that a click still chooses: \(desk.picked.entries.map(\.name))")
                    if let d = env["TOUR_DESKTOP"].map({ URL(filePath: $0) }) { // the real one, only on a Mac that is nobody's
                        let free = NSPoint(x: w.frame.maxX + 70, y: menu.midY)
                        for (i, name, step) in [(2, "c.jpg", nil), (0, "A folder", nil), (0, "A folder", NSPoint(x: 0, y: -20)), (0, "A folder", NSPoint(x: 5, y: -60)), (3, "d.jpg", NSPoint(x: -3, y: 40))] as [(Int, String, NSPoint?)] {
                            await go(at, grid)
                            let whole = await size(name), from = Hands.spot(i, grid, w), to = d.appending(path: name)
                            await Hands.carry(on(from), free, first: step.map { on(NSPoint(x: from.x + $0.x, y: from.y + $0.y)) })
                            await until("\(as_): the pointer carries \(name) to the Desktop\(step == nil ? "" : ", with a first step of \(Int(step!.y))")") {
                                let there = ((try? FileManager.default.contentsOfDirectory(atPath: d.path)) ?? []).filter { !$0.hasPrefix(".") }
                                return there == [name] && ((try? Data(contentsOf: name == "A folder" ? to.appending(path: "in.txt") : to))?.count ?? 0) == (name == "A folder" ? 18 : Int(whole))
                            }
                            let there = ((try? FileManager.default.contentsOfDirectory(atPath: d.path)) ?? []).filter { !$0.hasPrefix(".") }
                            if there != [name] { print("  on the Desktop:", there) }
                            for f in there where ["A folder", "B empty", "c.jpg", "d.jpg"].contains(f) { try? FileManager.default.removeItem(at: d.appending(path: f)) }
                        }
                        let name = "carried in, \(as_).txt", u = d.appending(path: name)
                        try Data(name.utf8).write(to: u)
                        await wait(3)
                        if let p = Hands.onDesktop(name) {
                            await go(at, grid)
                            await Hands.carry(p, on(NSPoint(x: 500, y: 120)))
                            await until("\(as_): the pointer carries a file from the Desktop onto the empty area") { await names(home).contains(name) }
                        } else { check(false, "\(as_): Finder says where the file is") }
                        _ = try? await n.delete(nas, [home + "/" + name])
                        try? FileManager.default.removeItem(at: u)
                    }
                    Hands.real = false
                    w.level = .normal
                    w.setFrame(stood, display: true)
                } else { print("not tried: the real pointer, because this Mac doesn't let a program move it") }

                // in
                for (what, s, p, f) in [("the empty area", at, NSPoint(x: 500, y: 120), home), ("a folder", at, Hands.spot(0, grid, w), home + "/A folder"), ("an empty folder", at.into("B empty"), NSPoint(x: 500, y: 300), home + "/B empty")] {
                    await go(s, grid)
                    let name = "from Finder on \(what), \(as_).txt", ok = await Hands.drop(Hands.board([try file(name) as NSURL, try file("2 " + name) as NSURL]), at: p, in: w)
                    await until("\(as_): two files from Finder arrive on \(what): \(ok)") { let l = await names(f); return l.contains(name) && l.contains("2 " + name) }
                    check(m.copies.contains { $0.name == name }, "\(as_): Transfers has them")
                    _ = try? await n.delete(nas, [f + "/" + name, f + "/2 " + name])
                }

                // copy and paste
                let clip = NSPasteboard.withUniqueName()
                Clipboard.board = clip
                await go(at, grid)
                let name = "pasted, \(as_).txt"
                clip.clearContents()
                clip.writeObjects([try file(name) as NSURL])
                check(edit("paste:"), "\(as_): Paste is there")
                await until("\(as_): a file copied in Finder is pasted") { await names(home).contains(name) }
                _ = try? await n.delete(nas, [home + "/" + name])
                await go(at, grid)
                Hands.click(w, Hands.spot(2, grid, w))
                await wait(1)
                check(desk.picked.entries.map(\.name) == ["c.jpg"] && edit("copy:"), "\(as_): Copy is there: \(desk.picked.entries.map(\.name))")
                await until("\(as_): Finder can paste it") { clip.string(forType: .fileURL).flatMap { URL(string: $0) }.flatMap { try? Data(contentsOf: $0) }.map { Int64($0.count) } == want }
                await go(at.into("A folder"), grid)
                _ = edit("paste:")
                await until("\(as_): what was copied here is pasted in another folder") { await names(home + "/A folder") == ["c.jpg", "in.txt"] }
                await go(at.into("A folder"), grid)
                _ = edit("paste:")
                await until("\(as_): and once more with a number") { await names(home + "/A folder") == ["c 2.jpg", "c.jpg", "in.txt"] }
                _ = try? await n.delete(nas, [home + "/A folder/c.jpg", home + "/A folder/c 2.jpg"])
                clip.releaseGlobally()
            }

            // Quick Look
            func shown() async -> URL? {
                guard QLPreviewPanel.sharedPreviewPanelExists(), let i = QLPreviewPanel.shared().currentPreviewItem else { return nil }
                nonisolated(unsafe) let x = i
                return await Task.detached { x.previewItemURL }.value // as Quick Look does
            }
            func card(_ u: URL?) -> Bool { u?.lastPathComponent.hasPrefix("Card") == true && u.flatMap { NSImage(contentsOf: $0) } != nil }
            desk.look.show(m, mac, [Entry(path: "Documents/Taxes", dir: true, mtime: .now)])
            await wait(3)
            check(await shown()?.lastPathComponent == "Taxes", "Quick Look opens a folder of this Mac")
            QLPreviewPanel.shared().orderOut(nil)
            await wait(1)
            desk.look.show(m, nas, [try await n.list(nas, "Photos").entries.first { $0.dir }!])
            let first = await shown()
            if let first { try? FileManager.default.copyItem(at: first, to: out.appending(path: "41-look-folder.png")) }
            check(card(first), "of another device's folder it says at once what is known")
            await until("and then what is in it") { let u = await shown(); return card(u) && u != first }
            QLPreviewPanel.shared().orderOut(nil)
            await wait(1)
            let two = try await n.list(nas, home).entries.filter { $0.ext == "jpg" }
            Opened.clear()
            desk.look.show(m, nas, two)
            QLPreviewPanel.shared().currentPreviewItemIndex = 1
            await until("of several it stays with the one that is looked at") { await shown()?.lastPathComponent == two[1].name && QLPreviewPanel.shared().currentPreviewItemIndex == 1 }
            QLPreviewPanel.shared().orderOut(nil)
            await wait(1)
            let missing = Entry(path: "Photos/not there.jpg", size: 5, mtime: .now, kind: "image")
            desk.look.show(m, nas, [missing])
            await until("of a file that can't be fetched it says so") { card(await shown()) }
            desk.look.follow(m, nas, [two[0]])
            await until("the next one is shown") { await shown()?.lastPathComponent == two[0].name }
            desk.look.follow(m, nas, [missing])
            await until("and back at the first it says so again") { card(await shown()) }
            QLPreviewPanel.shared().orderOut(nil)
            await wait(1)
            // as with an arrow key that is held down, and Space again and again
            Opened.clear()
            let folder = try await n.list(nas, "Photos").entries.first { $0.dir }!, taxes = Entry(path: "Documents/Taxes", dir: true, mtime: .now)
            desk.look.show(m, nas, [folder])
            for i in 0..<60 {
                let (d, e) = [(nas, folder), (mac, taxes), (nas, two[0]), (nas, missing), (nas, two[1])][i % 5]
                if i % 7 == 6 { desk.look.toggle(m, d, [e]) }
                if desk.look.on { desk.look.follow(m, d, [e]) } else { desk.look.show(m, d, [e]) }
                if i % 3 == 0 { _ = await shown() }
                try? await Task.sleep(for: .milliseconds(40))
            }
            for (what, d, e) in [("a folder of another device", nas, folder), ("a file that isn't there", nas, missing)] {
                desk.look.follow(m, d, [e])
                await until("after many quick ones \(what) is shown") { card(await shown()) }
            }
            for (what, d, e) in [("a folder of this Mac", mac, taxes), ("a photo", nas, two[1])] {
                desk.look.follow(m, d, [e])
                await until("after many quick ones \(what) is shown") { await shown()?.lastPathComponent == e.name }
            }
            QLPreviewPanel.shared().orderOut(nil)
            await wait(1)
            Opened.clear()
            for grid in [false, true] {
                await go(at, grid)
                Hands.click(w, Hands.spot(2, grid, w), count: 2)
                await until("a double click opens another device's photo, \(grid ? "icons" : "the list")") { let u = await shown(); return u?.lastPathComponent == "c.jpg" && u.flatMap { NSImage(contentsOf: $0) } != nil }
                QLPreviewPanel.shared().orderOut(nil)
                await wait(1)
            }

            try await links(m, desk, w, nas, mac)

            // a sheet can always be closed, and doesn't keep the app
            let gone = Entry(path: home + "/not there.txt", mtime: .now), make = NSPoint(x: 407, y: 32), cancel = NSPoint(x: 314, y: 32)
            func closes(_ what: String, _ f: (NSWindow) async -> Void) async {
                await until("\(what): the sheet opens") { w.attachedSheet != nil }
                await wait(1.5)
                guard let s = w.attachedSheet else { return }
                await f(s)
                for _ in 0..<10 where w.attachedSheet != nil { await wait(0.3) }
                check(desk.sheet == nil && w.attachedSheet !== s, "\(what): the sheet closes")
                (desk.sheet, m.trouble) = (nil, nil)
                for _ in 0..<10 where w.attachedSheet != nil { await wait(0.3) }
            }
            for (what, tries, pause) in [("Cancel", false, 0.0), ("Cancel after an error", true, 2.5), ("Cancel while the link is made", true, 0.0)] {
                desk.sheet = .share(nas, gone)
                await closes(what) { s in
                    if tries { Hands.press(s, make) }
                    if pause > 0 { await wait(pause) }
                    if pause > 0 { look = "error"; try? await shot("23-share", w) }
                    Hands.press(s, cancel)
                }
            }
            desk.sheet = .share(nas, gone)
            await closes("Cancel with a message waiting") { s in
                m.trouble = "Something else went wrong."
                await wait(1)
                Hands.press(s, cancel)
            }
            desk.sheet = .share(nas, gone)
            await closes("Escape") { key($0, "\u{1B}", 53) }
            for (what, s) in [("Copy To", Desk.Sheet.copy(nas, [gone])), ("Move", .move(nas, [gone])), ("Receive Files", .receive(nil))] {
                desk.sheet = s
                await closes(what) {
                    key($0, "\u{1B}", 53) // where one can search, the first only ends that
                    await wait(1)
                    if w.attachedSheet === $0 { key($0, "\u{1B}", 53) }
                }
            }
            for (what, s) in [("Info", Desk.Sheet.info(nas, gone)), ("Add Device", .addDevice)] {
                desk.sheet = s
                await closes(what) { key($0, "\r", 36) }
            }
            desk.sheet = .share(nas, gone)
            await wait(2)
            let before = end.asked
            NSApp.terminate(nil)
            await wait(1)
            check(end.asked == before + 1, "the app can be ended with a sheet open")
            desk.sheet = nil
            await wait(1)
            _ = try? await n.delete(nas, [home])
            try? FileManager.default.removeItem(at: tmp)
        }
    }
#endif
