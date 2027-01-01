#if os(iOS)
    import NetsplineKit
    import SwiftUI
    import UniformTypeIdentifiers

    /// The menu bar of an iPad. What can't be done right now is gray. Copy, Paste and Select All are
    /// the system's, and ask the folder on screen (Reach.swift) or the field one types in.
    struct FileCommands: Commands {
        @FocusedValue(\.folder) private var folder
        @FocusedValue(\.desk) private var desk
        @FocusedValue(\.back) private var back
        @Environment(\.openWindow) private var window
        @Environment(\.supportsMultipleWindows) private var windows
        @AppStorage("grid") private var grid = false
        @AppStorage("sort") private var sort = FolderView.Sort.name
        @AppStorage("turned") private var turned = false
        @AppStorage("beside") private var beside = true

        var body: some Commands {
            CommandGroup(after: .newItem) {
                if windows { Button("New Window") { window(id: "main", value: Spot.anywhere) }.keyboardShortcut("n") }
                item("New Folder", folder?.newFolder).keyboardShortcut("n", modifiers: [.shift, .command])
                item("Upload Files…", folder?.upload).keyboardShortcut("u")
                Divider()
                item("Open", folder?.open).keyboardShortcut("o")
                item("Open in New Window", windows ? folder?.window.map { s in { window(id: "main", value: s) } } : nil).keyboardShortcut("o", modifiers: [.option, .command])
                item("Get Info", folder?.info).keyboardShortcut("i")
                Divider()
                item("Share…", folder?.share)
                item("Share Link…", folder?.link).keyboardShortcut("l", modifiers: [.shift, .command])
                item("Receive Files…", desk.map { d in { d.sheet = .receive(nil) } }).keyboardShortcut("r", modifiers: [.shift, .command])
                item("Add Device…", desk.map { d in { d.sheet = .addDevice } })
                Divider()
                item("Rename", folder?.rename)
                item("Copy To…", folder?.copy)
                item("Move…", folder?.move)
                item("Delete", folder?.delete).keyboardShortcut(.delete)
            }
            CommandGroup(after: .textEditing) {
                item("Find", folder?.find ?? desk.map { d in { d.tab = .search } }).keyboardShortcut("f")
                item("Find on All Devices", desk.map { d in { d.tab = .search } }).keyboardShortcut("f", modifiers: [.shift, .command])
            }
            CommandGroup(before: .sidebar) {
                Group {
                    Picker("View", selection: $grid) {
                        Text("as Icons").tag(true).keyboardShortcut("1", modifiers: [.option, .command])
                        Text("as List").tag(false).keyboardShortcut("2", modifiers: [.option, .command])
                    }
                    .pickerStyle(.inline).labelsHidden()
                    Picker("Sort By", selection: Binding { sort } set: { (sort, turned) = ($0, false) }) { ForEach(FolderView.Sort.allCases, id: \.self) { Text($0.rawValue) } }.pickerStyle(.menu)
                }
                .disabled(folder == nil)
                item(beside ? "Hide Preview" : "Show Preview", folder?.preview).keyboardShortcut("p", modifiers: [.shift, .command])
                Divider()
            }
            CommandMenu("Go") {
                item("Back", back?.way).keyboardShortcut("[")
                item("Enclosing Folder", folder?.above).keyboardShortcut(.upArrow)
                Divider()
                ForEach([("Files", Tabs.files, "1"), ("Links", .links, "2"), ("Transfers", .transfers, "3"), ("Devices", .devices, "4")], id: \.0) { t in
                    item(t.0, desk.map { d in { d.tab = t.1 } }).keyboardShortcut(KeyEquivalent(t.2.first!))
                }
            }
            CommandGroup(replacing: .appSettings) {
                // never gray, also not for the moment in which another place comes: the system would open its own Settings then
                Button("Settings…") {
                    guard let d = desk ?? Desk.front, d.sheet == nil, d.show.free else { return }
                    if d.sidebar { d.tab = .settings } else { d.go(Wanted(tab: .files, stop: .settings)) }
                }
                .keyboardShortcut(",")
            }
        }

        /// Nothing happens behind a sheet, a question or a file that covers the window.
        private func item(_ title: String, _ f: (() -> Void)?) -> some View { Button(title) { if (desk ?? Desk.front)?.show.free != false { f?() } }.disabled(f == nil || desk?.sheet != nil) }
    }

    extension Spot {
        /// For a window that begins at Files. A window for something that has one already only comes to the front, so each is another.
        static var anywhere: Spot { Spot(device: "", path: UUID().uuidString) }
    }

    extension FolderActions {
        /// With what an iPad's menus have besides.
        func with(_ v: FolderView) -> FolderActions {
            var a = self
            let es = v.picked, d = v.spot.device, desk = v.desk, model = v.model, one = es.count == 1 ? es[0] : nil, top = v.spot.path.isEmpty
            if top { (a.rename, a.delete) = (nil, nil) } // a folder the device shares isn't renamed or deleted from here
            if let one {
                a.info = { if v.wide { v.told = one.id } else { desk.sheet = .info(d, one) } }
                if one.dir { a.window = Spot(device: d, path: one.path) }
            }
            if !es.isEmpty {
                a.share = { desk.export(model, d, es) }
                if !top { a.copy = { desk.sheet = .copy(d, es) } }
                if !top, v.writable { a.move = { desk.sheet = .move(d, es) } }
            }
            a.above = desk.above(v.spot)
            if v.wide, v.width >= 700 { a.preview = { withAnimation { v.beside.toggle() } } }
            return a
        }
    }

    extension Desk {
        /// The way to the folder around this one, and from what a device shares back to the place it was reached from.
        func above(_ s: Spot) -> (() -> Void)? {
            if !s.path.isEmpty { return { self.up(s.above) } }
            return paths[tab]?.isEmpty == false ? { self.paths[self.tab]?.removeLast() } : nil
        }
    }

    extension FolderView {
        /// What Hands may do here.
        var reachable: Hands.Folder { Hands.Folder(spot: spot, entries: entries, writable: writable, clicks: wide, chosen: $chosen, choosing: $choosing, open: open, look: { es in desk.open(model, spot.device, es[0], among: es.count > 1 ? es : entries) }, find: wide ? { seeking = true } : nil) }

        /// Whether this is the folder on screen. Those on the way to it are there too, and one that was left stays
        /// for a while, and the menu bar would mean them.
        var inFront: Bool {
            guard let last = desk.paths[desk.tab]?.last else { return desk.tab == .device(spot.device) && spot.path.isEmpty }
            return last == .folder(spot)
        }

        /// The menu of the room beside the files.
        @ViewBuilder var roomMenu: some View {
            Button("New Folder", systemImage: "folder.badge.plus") { newFolder() }.disabled(!writable)
            Button("Paste", systemImage: "document.on.clipboard") { hands.paste() }.disabled(!writable || !Hands.pastes)
            Button("Receive Files Here", systemImage: "tray.and.arrow.down") { desk.sheet = .receive(spot) }.disabled(!writable)
        }
    }

    extension View {
        /// The system's effect under a pointer.
        @ViewBuilder func pressable(_ radius: Double = 12) -> some View { if onPad { contentShape(.hoverEffect, .rect(cornerRadius: radius)).hoverEffect() } else { self } }

        /// An iPhone drags one file at a time and takes some for the whole folder. An iPad has `hands` for both.
        @ViewBuilder func carried(_ p: @escaping () -> NSItemProvider) -> some View { if onPad { self } else { onDrag(p) } }
        @ViewBuilder func takesFiles(_ f: @escaping ([URL]) -> Void) -> some View { if onPad { self } else { dropDestination(for: URL.self) { u, _ in f(u) } } }
    }
#endif
