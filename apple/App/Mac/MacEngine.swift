#if os(macOS)
    import AppKit
    import NetsplineKit
    import Quartz
    import ServiceManagement
    import SwiftUI

    /// The Mac: the program is a process of its own in the app's bundle, with the folders and
    /// the drive in Finder.
    @MainActor final class Engine {
        let calls: Netspline?
        let problem = ""
        let notices = Notices()
        /// Set by the menu bar item, which is there when no window is.
        var open: OpenWindowAction?
        let location = FinderLocation()
        private let program: Program

        init() {
            // the tests of the drive as a folder ask for that one
            let plain = ProcessInfo.processInfo.environment["NETSPLINE_FOLDER_DRIVE"] != nil
            program = Program(Program.bundled, location: plain ? nil : location) { what, on in
                guard what == "autostart" else { throw NetsplineError("Not known here") }
                if let on { try Login.set(on) }
                return Login.on
            }
            calls = Netspline(program)
        }

        var active: Bool { NSApp.isActive }

        func scene(_: ScenePhase, _: Model) {}
        func hold() {}
        func release() {}
        func sending(_: Model) {}
        func heard(_ model: Model) { notices.look(model) }
        func stop() { program.stop() }

        /// What nothing tells of by itself: files that came through a link, and what AIs ask.
        func watch(_ model: Model) {
            notices.start(model)
            Task {
                while true {
                    try? await Task.sleep(for: .seconds(60))
                    guard model.state?.phase == .ready else { continue }
                    await model.readReceives()
                    await model.readAsks()
                    notices.look(model)
                }
            }
        }

        /// Brings a window to the front, or a new one where none is.
        func show() {
            NSApp.setActivationPolicy(.regular)
            NSApp.activate()
            if let w = NSApp.windows.first(where: { $0.identifier?.rawValue.hasPrefix("main") == true && ($0.isVisible || $0.isMiniaturized) }) {
                w.isMiniaturized ? w.deminiaturize(nil) : w.makeKeyAndOrderFront(nil)
            } else { open?(id: "main") }
        }
    }

    nonisolated enum Login {
        static var on: Bool { SMAppService.mainApp.status == .enabled }
        static func set(_ on: Bool) throws {
            if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() }
        }
    }

    class Delegate: NSObject, NSApplicationDelegate, NSMenuItemValidation {
        var model: Model?
        private var sheets: (any NSObjectProtocol)?

        /// A sheet doesn't keep the app from ending.
        func applicationWillFinishLaunching(_: Notification) {
            FirstStep.watch()
            sheets = NotificationCenter.default.addObserver(forName: NSWindow.willBeginSheetNotification, object: nil, queue: .main) { n in
                let w = n.object as? NSWindow
                DispatchQueue.main.async { w?.sheets.forEach { $0.preventsApplicationTerminationWhenModal = false } }
            }
        }

        /// Started with the Mac: only the menu bar item, until someone wants a window.
        func applicationDidFinishLaunching(_: Notification) {
            let e = NSAppleEventManager.shared().currentAppleEvent
            let login = e?.eventID == kAEOpenApplication && e?.paramDescriptor(forKeyword: keyAEPropData)?.enumCodeValue == keyAELaunchedAsLogInItem
            guard login || CommandLine.arguments.contains("--hidden") else { return }
            NSApp.setActivationPolicy(.accessory)
            for w in NSApp.windows where w.identifier?.rawValue.hasPrefix("main") == true { w.close() }
        }

        func applicationShouldTerminateAfterLastWindowClosed(_: NSApplication) -> Bool { false }
        func applicationShouldHandleReopen(_: NSApplication, hasVisibleWindows: Bool) -> Bool {
            if !hasVisibleWindows { model?.engine.show() }
            return hasVisibleWindows
        }
        func applicationDidBecomeActive(_: Notification) { model?.engine.notices.seen() }
        func applicationShouldTerminate(_ app: NSApplication) -> NSApplication.TerminateReply {
            guard let l = model?.engine.location, l.on else { return .terminateNow }
            Task {
                await l.pause()
                app.reply(toApplicationShouldTerminate: true)
            }
            return .terminateLater
        }
        func applicationWillTerminate(_: Notification) { model?.engine.stop() }

        // What isn't meant for a field that is being typed in comes here.
        @objc(copy:) func copyFiles(_: Any?) { Clipboard.now?.copy?() }
        @objc(paste:) func pasteFiles(_: Any?) { Clipboard.now?.paste?(Clipboard.read(Clipboard.board)) }
        func validateMenuItem(_ i: NSMenuItem) -> Bool {
            switch i.action {
            case #selector(copyFiles): Clipboard.now?.copy != nil
            case #selector(pasteFiles): Clipboard.now?.paste != nil && Clipboard.has()
            default: true
            }
        }

        // the system looks along the responders for whoever fills the Quick Look panel
        nonisolated override func acceptsPreviewPanelControl(_: QLPreviewPanel!) -> Bool { MainActor.assumeIsolated { Look.front != nil } }
        nonisolated override func beginPreviewPanelControl(_ panel: QLPreviewPanel!) {
            let p = panel!
            MainActor.assumeIsolated { (p.dataSource, p.delegate) = (Look.front, Look.front) }
        }
        nonisolated override func endPreviewPanelControl(_: QLPreviewPanel!) { MainActor.assumeIsolated { Look.front?.stop() } }
    }
#endif
