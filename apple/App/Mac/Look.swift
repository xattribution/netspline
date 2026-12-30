#if os(macOS)
    import NetsplineKit
    import Quartz
    import SwiftUI
    import Synchronization
    import UniformTypeIdentifiers

    /// The Quick Look panel over what is chosen, as Finder has it: Space opens and closes it,
    /// and the arrow keys move in the list behind it.
    @MainActor final class Look: NSObject, QLPreviewPanelDataSource, @preconcurrency QLPreviewPanelDelegate {
        static private(set) var front: Look?
        private var model: Model?
        private var device = ""
        private var files: [Entry] = []
        private weak var window: NSWindow?
        private var coming: [String: Task<Void, Never>] = [:]
        /// What stands in for something that can't be shown itself, by device and path like what is coming.
        private var cards: [String: URL] = [:]
        /// What Quick Look gets for each file that is here now, likewise.
        private var shown: [String: URL] = [:]
        /// Films of other devices have a window of their own: the panel plays only what is here whole.
        let screen = Screen()
        /// Opened with a double click: what can't be shown goes to the app for it.
        private var opening = false
        /// What the panel gets. It asks on threads of its own.
        private let items = Mutex<[Item]>([])

        private var panel: Bool { Self.front === self && QLPreviewPanel.sharedPreviewPanelExists() && QLPreviewPanel.shared().isVisible }
        var on: Bool { panel || screen.on && screen.asLook }

        func toggle(_ model: Model, _ device: String, _ es: [Entry]) {
            if on { off() } else { show(model, device, es) }
        }

        private func off() {
            if panel { QLPreviewPanel.shared().orderOut(nil) }
            if screen.asLook { screen.close() }
        }

        func show(_ model: Model, _ device: String, _ es: [Entry], open: Bool = false) {
            guard !es.isEmpty else { return }
            opening = open && es.count == 1
            if es.count == 1, Film.plays(es[0]), open || model.own(device, es[0].path) == nil || !Film.own.contains(es[0].ext) {
                let e = es[0]
                if panel { QLPreviewPanel.shared().orderOut(nil) }
                (self.model, self.device, files) = (model, device, es)
                return screen.show(model, device, e, look: !open) { [weak self] why in
                    if open, (why as? Film.No)?.final == true || why is NetsplineError { model.trouble = why.localizedDescription } else { self?.hand(model, device, e, why.localizedDescription, open) }
                }
            }
            if screen.asLook { screen.close() }
            if !panel { window = NSApp.mainWindow }
            if (self.device, files) != (device, es) { drop(but: Set(es.map { device + "/" + $0.path })) }
            (self.model, self.device, files) = (model, device, es)
            Self.front = self
            for e in es where e.dir && model.own(device, e.path) == nil && cards[device + "/" + e.path] == nil { card(e, about(e, nil)) }
            present()
        }

        private func present() {
            fill()
            let p = QLPreviewPanel.shared()!
            if p.isVisible {
                (p.dataSource, p.delegate) = (self, self)
                p.reloadData()
            } else {
                p.updateController()
                p.makeKeyAndOrderFront(nil)
            }
            fetch(p.currentPreviewItemIndex)
        }

        /// What is chosen changed while the panel is open.
        func follow(_ model: Model, _ device: String, _ es: [Entry]) { if on, !es.isEmpty, (self.device, files) != (device, es) { show(model, device, es) } }

        func stop() {
            drop(but: [])
            if Self.front === self { Self.front = nil }
        }

        /// Forgets all others: what is still coming would hold up the one that is looked at now,
        /// and one that failed is tried again when someone comes back to it.
        private func drop(but keep: Set<String>) {
            for (id, t) in coming where !keep.contains(id) {
                t.cancel()
                coming[id] = nil
            }
            for (id, u) in cards where !keep.contains(id) {
                try? FileManager.default.removeItem(at: u)
                cards[id] = nil
            }
            for id in shown.keys where !keep.contains(id) { shown[id] = nil }
        }

        private func fetch(_ i: Int) {
            guard let model, files.indices.contains(i) else { return }
            let e = files[i], d = device, id = d + "/" + e.path
            guard Shown.calls(e) || model.own(d, e.path) == nil, shown[id] == nil, coming[id] == nil else { return }
            // one that failed stays, or it would be tried without end
            let opening = opening
            coming[id] = Task { [weak self] in
                if e.dir {
                    let h = try? await model.calls.holds(d, e.path)
                    guard !Task.isCancelled, let self, let h else { return } // the card says already what is known
                    card(e, about(e, h))
                    return again(e)
                }
                if Film.plays(e) { // among several: its picture, for it would have to be here whole
                    let p = await self?.early(model, d, e)
                    guard !Task.isCancelled, let self else { return }
                    if p == nil { card(e, about(e, nil)) }
                    return again(e)
                }
                let soon = Task { [weak self] in // a photo as large as the screen, until it is here itself
                    guard Kinds.photo(e), e.size > 1 << 20, Opened.here(d, e) == nil, await self?.early(model, d, e) != nil, !Task.isCancelled else { return }
                    self?.again(e)
                }
                let slow = Task { [weak self] in
                    try? await Task.sleep(for: .seconds(4))
                    guard !Task.isCancelled, let self, cards[id] == nil else { return }
                    card(e, "\(e.size.bytes)\nIt’s still coming from \(model.name(d)).")
                    again(e)
                }
                var why = "", u: URL?
                do { u = try await Shown.file(model.calls, d, e) } catch { why = error.localizedDescription }
                slow.cancel()
                soon.cancel()
                guard !Task.isCancelled, let self else { return }
                if let u {
                    // Quick Look shows only a symbol for what it doesn't know
                    if opening, Shown.way(e) == .itself, !Self.known(u) { return hand(model, d, e, "", true) }
                    (coming[id], cards[id], shown[id]) = (nil, nil, u)
                } else if why.isEmpty, Kinds.photo(e) { card(e, "This picture can’t be shown. The file may be damaged.") } else if why.isEmpty {
                    if opening { return hand(model, d, e, "", true) }
                    card(e, about(e, nil))
                } else { card(e, "It couldn’t be fetched from \(model.name(d)).\n\(why)") }
                #if DEBUG
                    ended.insert(id)
                #endif
                again(e)
            }
        }

        /// A picture of e as large as the screen, in place of it.
        private func early(_ model: Model, _ d: String, _ e: Entry) async -> URL? {
            guard Kinds.small(e), let b = try? await model.calls.picture(d, e, .screen), !Task.isCancelled else { return nil }
            let u = Opened.folder.appending(path: "Early " + UUID().uuidString + ".jpg")
            try? FileManager.default.createDirectory(at: Opened.folder, withIntermediateDirectories: true)
            guard (try? b.write(to: u)) != nil else { return nil }
            if let old = cards.updateValue(u, forKey: d + "/" + e.path) { try? FileManager.default.removeItem(at: old) }
            return u
        }

        /// Whether Quick Look has more than a symbol for it.
        private static func known(_ u: URL) -> Bool {
            guard let t = UTType(filenameExtension: u.pathExtension), !t.isDynamic else { return u.pathExtension.isEmpty }
            return [.image, .audiovisualContent, .text, .pdf, .rtfd, .font, .threeDContent, .presentation, .spreadsheet, .compositeContent, .vCard, .calendarEvent, .emailMessage].contains { t.conforms(to: $0) } || ["pages", "numbers", "key", "epub", "svg", "ics", "vcf", "eml", "webloc", "strings", "plist"].contains(u.pathExtension.lowercased())
        }

        /// Hands a file to the app the Mac has for it, as a copy nobody can change by mistake. A
        /// program or a script is never started.
        private func hand(_ model: Model, _ d: String, _ e: Entry, _ why: String, _ open: Bool) {
            if panel { QLPreviewPanel.shared().orderOut(nil) }
            let first = why.isEmpty ? "" : why + " "
            func say(_ s: String) { model.trouble = first + s }
            if !open {
                (coming[d + "/" + e.path], files) = (Task {}, [e])
                Self.front = self
                card(e, why)
                return present()
            }
            if Kinds.program(e) { return say("Netspline doesn’t start programs and scripts. Download it if you want to use it.") }
            let app = UTType(filenameExtension: e.ext).flatMap { NSWorkspace.shared.urlForApplication(toOpen: $0) }
            // Apple's players have the same decoders as this app
            let same = Film.plays(e) && ["com.apple.QuickTimePlayerX", "com.apple.Music", "com.apple.TV"].contains(app.flatMap { Bundle(url: $0)?.bundleIdentifier } ?? "")
            if same { return say("QuickTime Player can’t play it either. You can download it.") }
            guard let app, app != Bundle.main.bundleURL else { return say("This Mac has no app that opens \(e.ext.isEmpty ? "it" : e.ext.uppercased() + " files"). You can download it.") }
            work?.cancel()
            work = Task { [weak self] in
                self?.fetching?(d + "/" + e.path, 0)
                defer { self?.fetching?(nil, 0) }
                await model.run { m in
                    let u = try await Opened.fetch(m, d, e) { [weak self] n in Task { @MainActor [weak self] in self?.fetching?(d + "/" + e.path, n) } }
                    try Task.checkCancellation()
                    // what comes from elsewhere has the system's mark for that, and saving asks for another place
                    var v = URLResourceValues(), to = u
                    v.quarantineProperties = [kLSQuarantineTypeKey as String: kLSQuarantineTypeOtherDownload, kLSQuarantineAgentNameKey as String: "Netspline"]
                    try? to.setResourceValues(v)
                    try? FileManager.default.setAttributes([.posixPermissions: 0o444], ofItemAtPath: u.path)
                    #if DEBUG
                        if let f = See.handed { return f(u, app.lastPathComponent) }
                    #endif
                    _ = try await NSWorkspace.shared.open([u], withApplicationAt: app, configuration: NSWorkspace.OpenConfiguration())
                }
            }
        }
        #if DEBUG
            /// Those that will not become anything else.
            private var ended: Set<String> = []
            /// What is on screen, for See.
            var now: String? {
                guard panel, files.count == 1 else { return nil }
                let id = device + "/" + files[0].path
                if let u = shown[id] { return "quick look: \(u.lastPathComponent)" }
                guard let c = cards[id]?.lastPathComponent else { return nil }
                return c.hasPrefix("Early") ? "early picture" : ended.contains(id) ? "card" : "early card"
            }
            func closePanel() { if panel { QLPreviewPanel.shared().orderOut(nil) } }
        #endif
        private var work: Task<Void, Never>?
        /// Told how much of a file has come that goes to another app.
        var fetching: ((String?, Int64) -> Void)?
        func quit() { work?.cancel() }

        /// Shows e anew, if it is the one on screen.
        private func again(_ e: Entry) {
            fill()
            guard panel, let p = QLPreviewPanel.shared(), files.indices.contains(p.currentPreviewItemIndex), files[p.currentPreviewItemIndex] == e else { return }
            let i = p.currentPreviewItemIndex
            p.reloadData()
            if p.currentPreviewItemIndex != i { p.currentPreviewItemIndex = i }
        }

        private func fill() {
            let all = files.map { e in Item((Shown.calls(e) ? nil : model?.own(device, e.path)) ?? shown[device + "/" + e.path] ?? cards[device + "/" + e.path], e.name) }
            items.withLock { $0 = all }
        }

        private func about(_ e: Entry, _ h: (items: Int64, bytes: Int64)?) -> String {
            [h.map { "\(count(Int($0.items), "item")), \($0.bytes.bytes)" }, e.mtime > .distantPast ? "Changed \(e.mtime.plain)" : nil, model.map { "On \($0.name(device))" }].compactMap(\.self).joined(separator: "\n")
        }

        /// A picture with the symbol, the name and what is to say.
        private func card(_ e: Entry, _ words: String) {
            let r = ImageRenderer(content: Card(entry: e, words: words).environment(\.colorScheme, NSApp.effectiveAppearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? .dark : .light))
            r.scale = 2
            guard let i = r.nsImage, let t = i.tiffRepresentation, let png = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) else { return }
            let u = Opened.folder.appending(path: "Card " + UUID().uuidString + ".png") // the panel keeps what it had for an address
            try? FileManager.default.createDirectory(at: Opened.folder, withIntermediateDirectories: true)
            guard (try? png.write(to: u)) != nil else { return }
            if let old = cards.updateValue(u, forKey: device + "/" + e.path) { try? FileManager.default.removeItem(at: old) }
        }

        nonisolated func numberOfPreviewItems(in _: QLPreviewPanel!) -> Int { items.withLock { $0.count } }
        nonisolated func previewPanel(_: QLPreviewPanel!, previewItemAt i: Int) -> (any QLPreviewItem)! {
            Task { @MainActor in fetch(i) }
            return items.withLock { $0.indices.contains(i) ? $0[i] : Item(nil, "") }
        }
        func previewPanel(_: QLPreviewPanel!, handle e: NSEvent!) -> Bool {
            guard e.type == .keyDown, files.count == 1, [123, 124, 125, 126].contains(e.keyCode), let w = window else { return false }
            w.firstResponder?.keyDown(with: e)
            return true
        }

        /// Not the main thread's: Quick Look reads the address on another one.
        nonisolated final class Item: NSObject, QLPreviewItem, Sendable {
            let previewItemURL: URL?
            let previewItemTitle: String?
            init(_ u: URL?, _ t: String) { (previewItemURL, previewItemTitle) = (u, t) }
        }

        private struct Card: View {
            let entry: Entry
            let words: String
            var body: some View {
                VStack(spacing: 10) {
                    Image(systemName: entry.symbol).font(.system(size: 96)).foregroundStyle(entry.dir ? AnyShapeStyle(Color(.folder)) : AnyShapeStyle(.secondary))
                    Text(entry.name).font(.title2.weight(.semibold)).lineLimit(2).truncationMode(.middle)
                    Text(words).foregroundStyle(.secondary)
                }
                .multilineTextAlignment(.center)
                .padding(24)
                .frame(width: 520, height: 340)
                .background(Color(nsColor: .windowBackgroundColor))
            }
        }
    }

    /// The system's share menu, where the pointer is.
    enum Sharing {
        @MainActor static func show(_ urls: [URL]) {
            guard let v = NSApp.keyWindow?.contentView, let w = v.window else { return }
            let p = v.convert(w.mouseLocationOutsideOfEventStream, from: nil)
            NSSharingServicePicker(items: urls).show(relativeTo: NSRect(origin: p, size: CGSize(width: 1, height: 1)), of: v, preferredEdge: .minY)
        }
    }
#endif
