#if os(macOS)
    import NetsplineKit
    import SwiftUI
    import Synchronization
    import UniformTypeIdentifiers

    extension UTType { nonisolated static let entry = UTType(exportedAs: "com.netspline.entry") }

    /// A file or folder of a device on its way with the pointer. Finder and other apps get
    /// it as a file, which is fetched once it is let go there.
    nonisolated struct Carried: Codable, Transferable, Identifiable, Hashable {
        var device: String
        var entry: Entry
        /// The file itself, where this Mac has it.
        var here: URL?
        var id: String { entry.id }

        private static let kept = Mutex<Netspline?>(nil)
        /// Set once, at the start. What is carried is asked for on any thread.
        static var calls: Netspline? {
            get { kept.withLock { $0 } }
            set { kept.withLock { $0 = newValue } }
        }

        /// Finder takes the first of these, so what only Netspline itself reads comes last.
        static var transferRepresentation: some TransferRepresentation {
            file(.folder) { $0.entry.dir }
            file(.data) { !$0.entry.dir } // with a type of its own c.jpg would become c.jpg.jpeg
            file(.jpeg) { ["jpg", "jpeg"].contains($0.entry.ext) }
            file(.png) { $0.entry.ext == "png" }
            file(.heic) { $0.entry.ext == "heic" }
            file(.pdf) { $0.entry.ext == "pdf" }
            file(.mpeg4Movie) { $0.entry.ext == "mp4" }
            file(.quickTimeMovie) { $0.entry.ext == "mov" }
            CodableRepresentation(contentType: .entry).visibility(.ownProcess)
        }

        private static func file(_ t: UTType, _ fits: @escaping @Sendable (Carried) -> Bool) -> some TransferRepresentation<Carried> {
            FileRepresentation(exportedContentType: t) { SentTransferredFile(try await $0.file()) }
                .exportingCondition(fits)
                .suggestedFileName { $0.entry.name }
        }

        private func file() async throws -> URL {
            if let here { return here }
            guard let calls = Self.calls else { throw NetsplineError("Netspline isn’t running") }
            return try await Opened.whole(calls, device, entry)
        }
    }

    /// What is let go over a folder: files from Finder, or some of another folder here.
    nonisolated enum Brought: Sendable { case file(URL), entry(Carried) }

    extension View {
        /// Takes what is let go over it.
        /// With row, a table in it says what its line n does with it, or nil when that line takes nothing.
        func taking(_ on: Bool = true, over: Binding<Bool>, row: ((Int) -> (([Brought]) -> Void)?)? = nil, _ f: @escaping ([Brought]) -> Void) -> some View { background(Taking(on: on, over: over, row: row, take: f)) }
    }

    /// SwiftUI's own dropDestination and onDrop read what is carried as soon as it is over them,
    /// and the window stands still until a file of another device was fetched for that. This
    /// one looks at the types first, and reads only what Netspline put there itself.
    private struct Taking: NSViewRepresentable {
        let on: Bool
        @Binding var over: Bool
        let row: ((Int) -> (([Brought]) -> Void)?)?
        let take: ([Brought]) -> Void

        func makeNSView(context _: Context) -> Area { Area() }
        func updateNSView(_ v: Area, context _: Context) {
            on ? v.registerForDraggedTypes([.init(UTType.entry.identifier), .fileURL]) : v.unregisterDraggedTypes()
            v.over = { if over != $0 { over = $0 } }
            (v.row, v.take) = (row, take)
        }

        final class Area: NSView {
            var over: (Bool) -> Void = { _ in }
            var row: ((Int) -> (([Brought]) -> Void)?)?
            var take: ([Brought]) -> Void = { _ in }
            private weak var lit: NSTableRowView?
            /// The row's own way of showing it makes its text hard to read.
            private let glow: NSView = {
                let v = NSView()
                v.wantsLayer = true
                v.layer?.cornerRadius = 5
                v.autoresizingMask = [.width, .height]
                return v
            }()
            override func hitTest(_: NSPoint) -> NSView? { nil } // clicks are for what is before it

            /// The line under the pointer that takes something itself, in all of its width.
            private func line(_ d: any NSDraggingInfo) -> (NSTableRowView?, ([Brought]) -> Void)? {
                guard let row, let top = window?.contentView else { return nil }
                func tables(_ v: NSView) -> [NSTableView] { (v as? NSTableView).map { [$0] } ?? v.subviews.flatMap(tables) }
                for t in tables(top) where !t.isHiddenOrHasHiddenAncestor && t.numberOfColumns > 1 {
                    let p = t.convert(d.draggingLocation, from: nil)
                    guard t.visibleRect.contains(p) else { continue }
                    let n = t.row(at: p)
                    return n < 0 ? nil : row(n).map { (t.rowView(atRow: n, makeIfNecessary: false), $0) }
                }
                return nil
            }

            private func light(_ v: NSTableRowView?) {
                guard v !== lit else { return }
                glow.removeFromSuperview()
                lit = v
                guard let v else { return }
                effectiveAppearance.performAsCurrentDrawingAppearance { glow.layer?.backgroundColor = NSColor.controlAccentColor.withAlphaComponent(0.25).cgColor }
                glow.frame = v.bounds.insetBy(dx: 10, dy: 0)
                v.addSubview(glow, positioned: .below, relativeTo: nil)
            }

            override func draggingEntered(_ d: any NSDraggingInfo) -> NSDragOperation { draggingUpdated(d) }
            override func draggingUpdated(_ d: any NSDraggingInfo) -> NSDragOperation {
                let l = line(d)
                light(l?.0)
                over(l == nil)
                let can = d.draggingSourceOperationMask
                return [.copy, .move, .generic].first { can.contains($0) } ?? []
            }
            private func left() {
                light(nil)
                over(false)
            }
            override func draggingExited(_: (any NSDraggingInfo)?) { left() }
            override func draggingEnded(_: any NSDraggingInfo) { left() }
            override func performDragOperation(_ d: any NSDraggingInfo) -> Bool {
                let to = line(d)?.1 ?? take
                left()
                let all = Clipboard.read(d.draggingPasteboard)
                guard !all.isEmpty else { return false }
                to(all)
                return true
            }
        }
    }

    /// On macOS 27 a list drags the row that is under the pointer when it notices the drag, and
    /// not the one that was pressed: with a quick hand that is another file. So the first step
    /// away from where the button went down is told as a small one that stays in its row.
    @MainActor enum FirstStep {
        private static var pressed: NSPoint?

        static func watch() {
            NSEvent.addLocalMonitorForEvents(matching: [.leftMouseDown, .leftMouseDragged, .leftMouseUp]) { e in
                MainActor.assumeIsolated { hear(e) }
                return e
            }
        }

        private static func hear(_ e: NSEvent) {
            let at = e.locationInWindow
            switch e.type {
            case .leftMouseDown: pressed = onRow(e.window, at) ? at : nil
            case .leftMouseDragged:
                guard let p = pressed, hypot(at.x - p.x, at.y - p.y) >= 3 else { return }
                pressed = nil
                guard abs(at.y - p.y) >= 1, let small = NSEvent.mouseEvent(with: .leftMouseDragged, location: NSPoint(x: p.x + (at.x < p.x ? -4 : 4), y: p.y), modifierFlags: e.modifierFlags, timestamp: e.timestamp, windowNumber: e.windowNumber, context: nil, eventNumber: e.eventNumber, clickCount: e.clickCount, pressure: e.pressure) else { return }
                NSApp.sendEvent(small)
            default: pressed = nil
            }
        }

        private static func onRow(_ w: NSWindow?, _ p: NSPoint) -> Bool {
            var v = w?.contentView?.superview?.hitTest(p)
            while let x = v {
                if let t = x as? NSTableView { return t.row(at: t.convert(p, from: nil)) >= 0 }
                v = x.superview
            }
            return false
        }
    }

    // MARK: copy and paste

    /// What a window has for the Edit menu. The menu asks along the responders, where a field
    /// that is being typed in comes first, and the app's delegate last.
    @MainActor enum Clipboard {
        /// More than this isn't fetched only because it was copied.
        private static let most: Int64 = 200 << 20

        /// Another one only for tests.
        static var board = NSPasteboard.general

        static var now: Desk.Clip? {
            if let k = NSApp.keyWindow, k.identifier?.rawValue.hasPrefix("main") != true { return nil } // the settings, or Quick Look
            return Desk.front.flatMap { $0.sheet == nil ? $0.clip : nil }
        }

        static func copy(_ model: Model, _ device: String, _ es: [Entry]) {
            let p = board
            func write(_ urls: [URL?]) -> Int {
                p.clearContents()
                p.writeObjects(zip(es, urls).map { e, u in
                    let i = NSPasteboardItem()
                    if let u { i.setString(u.absoluteString, forType: .fileURL) }
                    if let d = try? JSONEncoder().encode(Carried(device: device, entry: e)) { i.setData(d, forType: .init(UTType.entry.identifier)) }
                    i.setString(e.name, forType: .string)
                    return i
                })
                return p.changeCount
            }
            let first = es.map { model.own(device, $0.path) ?? Opened.here(device, $0) }, mark = write(first)
            guard first.contains(nil) else { return }
            Task { // Finder needs a file that is there
                var urls: [URL?] = []
                let small = es.reduce(0) { $0 + $1.size } <= most
                for (e, u) in zip(es, first) {
                    if let u { urls.append(u) } else if let u = await model.real(device, e) { urls.append(u) } else { urls.append(small && !e.dir ? try? await Opened.fetch(model.calls, device, e) : nil) }
                }
                if p.changeCount == mark, urls != first { _ = write(urls) }
            }
        }

        static func has() -> Bool { board.availableType(from: [.init(UTType.entry.identifier), .fileURL]) != nil }

        static func read(_ p: NSPasteboard) -> [Brought] {
            (p.pasteboardItems ?? []).compactMap { i in
                if let d = i.data(forType: .init(UTType.entry.identifier)), let c = try? JSONDecoder().decode(Carried.self, from: d) { return .entry(c) }
                return i.string(forType: .fileURL).flatMap { URL(string: $0) }.map { .file(($0 as NSURL).filePathURL ?? $0) }
            }
        }
    }

    extension Model {
        /// As Finder does it: within a device things are moved, to another one they are copied.
        func put(_ all: [Brought], into s: Spot, undo: UndoManager?) {
            let urls = all.compactMap { if case .file(let u) = $0 { u } else { nil } }
            let es = all.compactMap { if case .entry(let c) = $0 { c } else { nil } }.filter { $0.device != s.device || Spot(device: $0.device, path: $0.entry.path).above != s && !s.within(Spot(device: $0.device, path: $0.entry.path)) }
            if !urls.isEmpty { Task { await send(urls, to: s) } }
            guard !es.isEmpty else { return }
            act { n in
                var moved: [(String, String)] = []
                for c in es {
                    let to = s.into(c.entry.name).path
                    if c.device == s.device {
                        try await n.move(c.device, from: c.entry.path, to: to)
                        moved.append((c.entry.path, to))
                    } else { try await n.copy(from: c.device, c.entry.path, to: s.device, to) }
                }
                guard !moved.isEmpty else { return }
                undo?.registerUndo(withTarget: self) { m in m.act { n in for (a, b) in moved { try await n.move(s.device, from: b, to: a) } } }
                undo?.setActionName("Move")
            }
        }

        /// What was copied is copied, also within a device. A name that is taken gets a number.
        func paste(_ all: [Brought], into s: Spot) {
            let urls = all.compactMap { if case .file(let u) = $0 { u } else { nil } }
            Task {
                for case .entry(let c) in all {
                    await run { n in
                        let name = c.entry.name as NSString, ext = c.entry.dir ? "" : name.pathExtension, stem = ext.isEmpty ? c.entry.name : name.deletingPathExtension
                        for i in 1...100 {
                            do {
                                try await n.copy(from: c.device, c.entry.path, to: s.device, s.into(i == 1 ? c.entry.name : "\(stem) \(i)" + (ext.isEmpty ? "" : ".\(ext)")).path)
                                return
                            } catch let e as NetsplineError where e.exists && i < 100 {}
                        }
                    }
                }
                await send(urls, to: s)
            }
        }

        /// To this Mac's Downloads folder, with another name where there is one already.
        func download(_ desk: Desk, _ device: String, _ es: [Entry]) {
            Task {
                for e in es {
                    await run { n in
                        let got = try await Opened.whole(n, device, e), to = try URL(for: .downloadsDirectory, in: .userDomainMask).free(e.name)
                        try await Task.detached { try FileManager.default.copyItem(at: got, to: to) }.value
                        DistributedNotificationCenter.default().post(name: .init("com.apple.DownloadFileFinished"), object: to.path) // its stack in the Dock jumps
                    }
                }
            }
        }
    }

    nonisolated extension URL {
        /// name in this folder, or "name 2" and so on.
        func free(_ name: String) -> URL {
            let n = name as NSString
            var u = appending(path: name), i = 2
            while FileManager.default.fileExists(atPath: u.path) {
                u = appending(path: n.deletingPathExtension + " \(i)" + (n.pathExtension.isEmpty ? "" : "." + n.pathExtension))
                i += 1
            }
            return u
        }
    }

    extension Opened {
        /// A file, or a folder as a folder again: it comes as a zip.
        nonisolated static func whole(_ calls: Netspline, _ device: String, _ e: Entry) async throws -> URL {
            let got = try await fetch(calls, device, e)
            guard e.dir else { return got }
            let into = got.deletingLastPathComponent().appending(path: UUID().uuidString)
            if (try? got.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? 0 <= 22 { // a zip with nothing in it, which ditto refuses
                try FileManager.default.createDirectory(at: into.appending(path: e.name), withIntermediateDirectories: true)
                try? FileManager.default.removeItem(at: got)
                return into.appending(path: e.name)
            }
            try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, any Error>) in
                let p = Process()
                (p.executableURL, p.arguments) = (URL(filePath: "/usr/bin/ditto"), ["-xk", got.path, into.path])
                p.terminationHandler = { $0.terminationStatus == 0 ? c.resume() : c.resume(throwing: NetsplineError("\(e.name) couldn’t be unpacked")) }
                do { try p.run() } catch { c.resume(throwing: error) }
            }
            try? FileManager.default.removeItem(at: got)
            let inner = into.appending(path: e.name)
            return FileManager.default.fileExists(atPath: inner.path) ? inner : into
        }
    }
#endif
