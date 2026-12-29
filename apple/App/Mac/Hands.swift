#if os(macOS) && DEBUG
    import AppKit
    import NetsplineKit
    import Quartz
    import SwiftUI
    import Synchronization
    import UniformTypeIdentifiers

    /// What a hand does with files in the real windows. Real drags need a permission that a Mac
    /// reached over SSH doesn't have, so where it is missing the views are told of them the way AppKit does it, with
    /// a pasteboard of the test's own. What another app would do with it isn't tried.
    @MainActor enum Hands {
        /// A drag as a view hears of it.
        final class Drag: NSObject, NSDraggingInfo {
            let draggingPasteboard: NSPasteboard
            let draggingLocation: NSPoint
            weak var draggingDestinationWindow: NSWindow?
            var draggingSource: Any? { nil }
            let draggingSequenceNumber = Int.random(in: 1...1_000_000)
            var draggingSourceOperationMask: NSDragOperation { [.copy, .move, .generic, .link] }
            var draggedImageLocation: NSPoint { draggingLocation }
            var draggedImage: NSImage? { nil }
            var draggingFormation = NSDraggingFormation.default
            var animatesToDestination = false
            var numberOfValidItemsForDrop = 1
            var springLoadingHighlight: NSSpringLoadingHighlight { .none }

            init(_ p: NSPasteboard, _ at: NSPoint, _ w: NSWindow) { (draggingPasteboard, draggingLocation, draggingDestinationWindow) = (p, at, w) }
            func slideDraggedImage(to _: NSPoint) {}
            func resetSpringLoading() {}
            func enumerateDraggingItems(options _: NSDraggingItemEnumerationOptions = [], for _: NSView?, classes: [AnyClass], searchOptions o: [NSPasteboard.ReadingOptionKey: Any] = [:], using f: (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void) {
                var stop = ObjCBool(false)
                for (i, x) in (draggingPasteboard.readObjects(forClasses: classes, options: o) ?? []).enumerated() where !stop.boolValue { f(Read(x), i, &stop) }
            }
        }

        nonisolated private final class Read: NSDraggingItem {
            nonisolated(unsafe) private let what: Any
            init(_ x: Any) {
                what = x
                super.init(pasteboardWriter: NSPasteboardItem())
            }
            override var item: Any { what }
        }

        static func views(_ v: NSView) -> [NSView] { [v] + v.subviews.flatMap(views) }

        /// The view AppKit tells, by its own search.
        static func taker(_ w: NSWindow, _ at: NSPoint, _ p: NSPasteboard) -> NSView? {
            let s = Selector(("_hitTest:dragTypes:"))
            guard let top = w.contentView?.superview, let m = class_getInstanceMethod(NSView.self, s) else { return nil }
            typealias Look = @convention(c) (NSView, Selector, UnsafeMutablePointer<NSPoint>, NSSet) -> NSView?
            var p2 = at
            return unsafeBitCast(top.method(for: s) ?? method_getImplementation(m), to: Look.self)(top, s, &p2, NSSet(array: p.types ?? []))
        }

        /// Carries what is on p over the window and lets go. False when it would snap back.
        static func drop(_ p: NSPasteboard, at: NSPoint, in w: NSWindow) async -> Bool {
            guard let v = taker(w, at, p) else { return false }
            let d = Drag(p, at, w)
            var op = v.draggingEntered(d)
            for _ in 0..<5 {
                try? await Task.sleep(for: .milliseconds(60))
                op = v.draggingUpdated(d)
            }
            guard op != [], v.prepareForDragOperation(d) else {
                v.draggingExited(d)
                return false
            }
            let ok = v.performDragOperation(d)
            v.concludeDragOperation(d)
            v.draggingEnded(d)
            return ok
        }

        /// Mouse events in the queue, for views that follow the mouse themselves.
        static func click(_ w: NSWindow, _ at: NSPoint, count: Int = 1, drag: NSSize? = nil) {
            func e(_ t: NSEvent.EventType, _ p: NSPoint, _ n: Int) -> NSEvent { NSEvent.mouseEvent(with: t, location: p, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: w.windowNumber, context: nil, eventNumber: 0, clickCount: n, pressure: 1)! }
            for n in 1...count {
                var all = [e(.leftMouseDown, at, n)]
                if let drag { for i in 1...6 { all.append(e(.leftMouseDragged, NSPoint(x: at.x + drag.width * Double(i) / 6, y: at.y + drag.height * Double(i) / 6), n)) } }
                all.append(e(.leftMouseUp, all.last!.locationInWindow, n))
                // a table wants its window to be the front app's, so it is told itself
                let t = table(w).flatMap { $0.convert($0.visibleRect, to: nil).contains(at) ? $0 : nil }
                all.dropFirst(t == nil ? 0 : 1).forEach { NSApp.postEvent($0, atStart: false) }
                t?.mouseDown(with: all[0])
            }
        }

        static func press(_ w: NSWindow, _ at: NSPoint) {
            for t in [NSEvent.EventType.leftMouseDown, .leftMouseUp] { w.sendEvent(NSEvent.mouseEvent(with: t, location: at, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: w.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)!) }
        }

        /// Presses a button by its name, as VoiceOver does. Needs the permission for Accessibility.
        static func press(named name: String) async -> Bool {
            await Task.detached {
                func value(_ e: AXUIElement, _ k: String) -> CFTypeRef? { var v: CFTypeRef?; AXUIElementCopyAttributeValue(e, k as CFString, &v); return v }
                func find(_ e: AXUIElement, _ depth: Int) -> AXUIElement? {
                    if value(e, kAXRoleAttribute) as? String == kAXButtonRole, [kAXTitleAttribute, kAXDescriptionAttribute].contains(where: { value(e, $0) as? String == name }) { return e }
                    guard depth < 40 else { return nil }
                    for c in value(e, kAXChildrenAttribute) as? [AXUIElement] ?? [] { if let f = find(c, depth + 1) { return f } }
                    return nil
                }
                guard let b = find(AXUIElementCreateApplication(getpid()), 0) else { return false }
                return AXUIElementPerformAction(b, kAXPressAction as CFString) == .success
            }.value
        }

        /// What a view would begin to drag, kept instead of dragged: the system would let go of
        /// it wherever the real pointer is.
        static var begun: [NSDraggingItem] = []
        /// Lets the system do it, for the real pointer.
        nonisolated(unsafe) static var real = false
        static func keepDrags() -> Bool {
            let s = Selector(("_beginDraggingSessionWithItems:fromWindow:windowLocation:clipRect:source:isDirectTouch:isResume:resumeLocation:modifierFlags:dragType:"))
            guard let m = NSClassFromString("NSCoreDragManager").flatMap({ class_getInstanceMethod($0, s) }) else { return false }
            typealias Begin = @convention(c) (AnyObject, Selector, NSArray, AnyObject?, CGPoint, CGRect, AnyObject?, Bool, Bool, CGPoint, UInt, AnyObject?) -> AnyObject?
            let was = unsafeBitCast(method_getImplementation(m), to: Begin.self)
            let f: @convention(block) (AnyObject, NSArray, AnyObject?, CGPoint, CGRect, AnyObject?, Bool, Bool, CGPoint, UInt, AnyObject?) -> AnyObject? = { me, i, w, at, clip, source, touch, resume, from, keys, kind in
                MainActor.assumeIsolated { begun = i as! [NSDraggingItem] }
                return real ? was(me, s, i, w, at, clip, source, touch, resume, from, keys, kind) : NSDraggingSession()
            }
            method_setImplementation(m, imp_implementationWithBlock(f))
            return true
        }

        // MARK: the real pointer

        /// Needs the permission for Accessibility, which GitHub's Macs give and others don't.
        static var may: Bool { CGPreflightPostEventAccess() }

        private static func post(_ all: [(CGEventType, NSPoint, Double)]) async {
            let h = NSScreen.screens[0].frame.height
            await withCheckedContinuation { c in
                Thread.detachNewThread { // the main thread is busy while something is dragged
                    for (t, p, pause) in all {
                        CGEvent(mouseEventSource: CGEventSource(stateID: .hidSystemState), mouseType: t, mouseCursorPosition: CGPoint(x: p.x, y: h - p.y), mouseButton: .left)?.post(tap: .cghidEventTap)
                        Thread.sleep(forTimeInterval: pause)
                    }
                    c.resume()
                }
            }
        }

        static func tap(_ p: NSPoint) async { await post([(.mouseMoved, p, 0.3), (.leftMouseDown, p, 0.1), (.leftMouseUp, p, 0.3)]) }

        static func carry(_ a: NSPoint, _ b: NSPoint, by c: NSPoint? = nil, first: NSPoint? = nil) async {
            func way(_ a: NSPoint, _ b: NSPoint) -> [(CGEventType, NSPoint, Double)] { (1...30).map { (.leftMouseDragged, NSPoint(x: a.x + (b.x - a.x) * Double($0) / 30, y: a.y + (b.y - a.y) * Double($0) / 30), 0.03) } }
            await post([(.mouseMoved, a, 0.5), (.leftMouseDown, a, 0.4)] + (first.map { [(.leftMouseDragged, $0, 0.05)] } ?? []) + (c.map { way(a, $0) + way($0, b) } ?? way(a, b)) + [(.leftMouseDragged, b, 0.8), (.leftMouseUp, b, 1)])
        }

        static func onDesktop(_ name: String) -> NSPoint? {
            let p = Process(), out = Pipe()
            (p.executableURL, p.arguments, p.standardOutput) = (URL(filePath: "/usr/bin/osascript"), ["-e", "tell application \"Finder\" to get desktop position of item \"\(name)\" of desktop"], out)
            guard (try? p.run()) != nil else { return nil }
            let s = String(decoding: out.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
            print("  Finder:", s.trimmingCharacters(in: .newlines))
            let n = s.split(separator: ",").compactMap { Double($0.trimmingCharacters(in: .whitespacesAndNewlines)) }
            return n.count == 2 ? NSPoint(x: n[0], y: NSScreen.screens[0].frame.height - n[1]) : nil
        }

        /// Ends the test when the main thread stands still.
        static func watch() {
            let beat = Mutex(Date.now)
            Task { while true { beat.withLock { $0 = .now }; try? await Task.sleep(for: .milliseconds(200)) } }
            Thread.detachNewThread {
                while true {
                    Thread.sleep(forTimeInterval: 1)
                    if Date.now.timeIntervalSince(beat.withLock { $0 }) > 15 { print("WRONG the app stands still"); exit(3) }
                }
            }
        }

        static func board(_ w: [any NSPasteboardWriting]) -> NSPasteboard {
            let p = NSPasteboard.withUniqueName()
            p.clearContents()
            p.writeObjects(w)
            return p
        }

        /// Finder's part of a drag: the first file that is promised, written into a folder.
        static func finder(_ i: NSDraggingItem, into dir: URL) async -> URL? {
            guard let p = i.item as? NSFilePromiseProvider, let d = p.delegate else { return nil }
            let to = dir.appending(path: d.filePromiseProvider(p, fileNameForType: p.fileType))
            let e: (any Error)? = await withCheckedContinuation { c in d.filePromiseProvider(p, writePromiseTo: to) { c.resume(returning: $0) } }
            if let e { print("  the promise wasn't kept:", e) }
            return e == nil ? to : nil
        }

        static func table(_ w: NSWindow) -> NSTableView? { views(w.contentView!.superview!).compactMap { $0 as? NSTableView }.first { $0.numberOfColumns > 2 } }

        /// The middle of an entry's name: a line of the table, or one of the icons in a window of 1180 by 760 without the preview.
        static func spot(_ n: Int, _ grid: Bool, _ w: NSWindow) -> NSPoint {
            guard !grid, let t = table(w) else { return NSPoint(x: 320 + 154 * Double(n), y: 614) }
            let r = t.convert(t.rect(ofRow: n), to: nil)
            return NSPoint(x: r.minX + 80, y: r.midY)
        }
    }

    /// Counts how often the app would have ended.
    final class Ending: Delegate {
        var asked = 0
        func applicationShouldTerminate(_: NSApplication) -> NSApplication.TerminateReply {
            asked += 1
            return .terminateCancel
        }
    }
#endif
