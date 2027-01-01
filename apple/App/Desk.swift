import NetsplineKit
import SwiftUI

enum Tabs: Hashable { case files, links, transfers, devices, search, activity, ais, deleted, settings, device(String) }

/// A screen one can go to from anywhere.
enum Stop: Hashable { case folder(Spot), link(String, String), device(String), deleted, activity, ais, handed(String, AIShare), settings, recovery, backup, albums }

struct Wanted: Equatable {
    var tab: Tabs
    var stop: Stop?
    var sheet: Desk.Sheet?
    /// Paths in the folder it goes to, to point at.
    var show: [String] = []
}

/// What one window shows and does. An iPad can have several.
@MainActor @Observable final class Desk {
    enum Sheet: Identifiable, Equatable {
        case share(String, Entry), receive(Spot?), approve(AppState.Join), addDevice
        case move(String, [Entry]), copy(String, [Entry]), send([URL]), info(String, Entry), put(String, [Brought])
        var id: String {
            switch self {
            case .share(let d, let e): "share \(d) \(e.path)"
            case .receive: "receive"
            case .approve(let j): "approve \(j.id)"
            case .addDevice: "add"
            case .move: "move"
            case .copy: "copy"
            case .send: "send"
            case .info(let d, let e): "info \(d) \(e.path)"
            case .put(let d, _): "put \(d)"
            }
        }
    }

    /// That of the window in front.
    static weak var front: Desk?

    #if os(iOS)
        var tab = Tabs.files
        /// The way one went in each place.
        var paths: [Tabs: [Stop]] = [:]
        /// Whether the sidebar stands beside what is on screen. Held upright it only comes over it.
        var sidebar = false
        /// Whether the system shows the places as a sidebar just now, in either way.
        var atSide = false
    #else
        let trail = Trail()
        let look = Look()
        /// A search over all devices, in place of what is on screen.
        var query = ""
        var finding = false
        let id = UUID()
        /// What Copy and Paste of the Edit menu do in the folder on screen, where they can.
        struct Clip { var spot: Spot; var copy: (() -> Void)?; var paste: (([Brought]) -> Void)? }
        @ObservationIgnored var clip: Clip?
        var tab: Tabs {
            get { trail.here.tab }
            set { trail.visit(newValue) }
        }
    #endif
    /// What is chosen in the list, for the preview beside it.
    var picked = Picked()
    /// Taken by the place of the tab, once it is on screen.
    #if os(iOS)
        var next: [Stop]?
    #else
        var next: Stop?
    #endif
    var sheet: Sheet?
    /// What the folder that comes on screen points at.
    var jump: Jump?
    /// What is being fetched to be shown, and how much of it has come.
    private(set) var fetching: (id: String, done: Int64)?
    @ObservationIgnored private var work: Task<Void, Never>?
    #if os(iOS)
        @ObservationIgnored let show = Show()
    #endif

    #if os(iOS)
        func go(_ w: Wanted) {
            aim(w)
            (tab, next, sheet) = (w.tab, w.stop.map { [$0] }, w.sheet)
        }

        /// What only the sidebar has is a step from Files while there is a bar, with all that one
        /// went from there, and has its own place again when the sidebar is back.
        func settle() {
            if sidebar {
                guard tab == .files, let s = paths[.files]?.first, let t = s.place else { return }
                (tab, next) = (t, Array(paths[.files]!.dropFirst()))
                paths[.files] = []
            } else if let s = tab.stop {
                let was = tab
                (tab, next) = (.files, [s] + (paths[tab] ?? []))
                paths[was] = []
            }
        }

        /// Goes up to a folder, back along the way one came if it is on it.
        func up(_ s: Spot) {
            let way = paths[tab] ?? []
            if let i = way.lastIndex(of: .folder(s)) { paths[tab] = Array(way[...i]) } else if tab == .device(s.device), s.path.isEmpty { paths[tab] = [] } else { paths[tab] = way + [.folder(s)] }
        }
    #else
        init() {
            look.fetching = { [weak self] id, n in self?.fetching = id.map { ($0, n) } }
        }

        func go(_ w: Wanted) {
            aim(w)
            query = ""
            trail.visit(w.tab, w.stop)
            sheet = w.sheet
        }
    #endif

    /// The way out of a screen whose subject is gone.
    func leave(_ dismiss: DismissAction) {
        #if os(iOS)
            dismiss()
        #else
            trail.back()
        #endif
    }

    /// Opens a file. The others around it can be reached from there by swiping. What can't be
    /// shown here is handed to the system.
    func open(_ model: Model, _ device: String, _ e: Entry, among: [Entry] = []) {
        #if os(iOS)
            let all = among.contains(e) ? among : [e]
            if Kinds.photo(e) { return show.album(model, device, all.filter { Kinds.photo($0) || Kinds.film($0) }, e) }
            if Film.plays(e) { return show.film(model, device, e, among: among) }
            stop()
            work = Task {
                let id = device + "/" + e.path, calls = model.calls
                fetching = (id, 0)
                var shown: URL?
                let ok = await model.run { _ in
                    shown = try await Shown.file(calls, device, e) { n in Task { @MainActor in if self.fetching?.id == id { self.fetching = (id, n) } } }
                    try Task.checkCancellation()
                    // a model needs the system's viewer for them, which not every one has
                    if let u = shown, !Show.can(u), Shown.way(e) == .model { shown = try await Shown.file(calls, device, e, picture: true) }
                }
                if Task.isCancelled { return }
                fetching = nil
                guard ok else { return }
                if let shown, Show.can(shown) { return show.look(model, device, all.filter { !$0.dir && !Kinds.photo($0) && !Film.plays($0) }, e, shown) }
                export(model, device, [e])
            }
        #else
            // a film plays while it comes. Under Locations in Finder it would first have to come whole
            if Film.plays(e), model.device(device)?.this != true { return look.show(model, device, [e], open: true) }
            Task { // where there is a real file an app may change it; a copy is only for looking
                guard let u = await model.real(device, e) else { return look.show(model, device, [e], open: true) }
                // a program or a script isn't started from here, and what no app opens may still be shown
                if Kinds.program(e) { return NSWorkspace.shared.activateFileViewerSelecting([u]) }
                if NSWorkspace.shared.urlForApplication(toOpen: u) == nil || !NSWorkspace.shared.open(u) { look.show(model, device, [e], open: true) }
            }
        #endif
    }

    /// Fetches files and hands them to the system's share sheet.
    func export(_ model: Model, _ device: String, _ es: [Entry]) {
        #if os(iOS)
            show.mark()
        #endif
        get(model, device, es) { [weak self] urls in
            #if os(iOS)
                self?.show.share(urls)
            #else
                _ = self
                Sharing.show(urls)
            #endif
        }
    }

    func stop() {
        work?.cancel()
        fetching = nil
        #if os(macOS)
            look.quit()
        #endif
    }

    func get(_ model: Model, _ device: String, _ es: [Entry], then: @escaping ([URL]) -> Void) {
        stop()
        work = Task {
            let calls = model.calls
            var urls: [URL] = []
            for e in es {
                let id = device + "/" + e.path
                if Opened.here(device, e) == nil { fetching = (id, 0) }
                guard await model.run({ _ in
                    urls.append(try await Opened.fetch(calls, device, e) { n in Task { @MainActor in if self.fetching?.id == id { self.fetching = (id, n) } } })
                    try Task.checkCancellation()
                }) else { break }
            }
            if Task.isCancelled { return }
            fetching = nil
            if urls.count == es.count { then(urls) }
        }
    }
}

/// What is chosen in a list.
struct Picked: Equatable {
    var device = ""
    var entries: [Entry] = []
    /// The folder they are in, shown when nothing is chosen.
    var folder: Spot?
    /// How many things and bytes are in that folder itself, so that it is noticed when they change.
    var weight: Int64 = 0
}

#if os(iOS)
extension Tabs {
    /// How one gets there from Files.
    var stop: Stop? {
        switch self {
        case .activity: .activity
        case .ais: .ais
        case .deleted: .deleted
        case .settings: .settings
        case .device(let id): .folder(Spot(device: id, path: ""))
        default: nil
        }
    }
}

extension Stop {
    /// The place in the sidebar that is the same.
    var place: Tabs? {
        switch self {
        case .activity: .activity
        case .ais: .ais
        case .deleted: .deleted
        case .settings: .settings
        case .folder(let s) where s.path.isEmpty: .device(s.device)
        default: nil
        }
    }
}
#endif

/// Goes to a screen from wherever one is.
struct Go: Equatable {
    var id = UUID()
    var way: @MainActor (Stop) -> Void = { _ in }
    func callAsFunction(_ s: Stop) { way(s) }
    static func == (a: Go, b: Go) -> Bool { a.id == b.id }
}

extension EnvironmentValues {
    @Entry var go = Go()
    /// A window of an iPad with room for more than an iPhone shows.
    @Entry var wide = false
}

#if os(iOS)
/// One of the places, with the way one went from it.
struct Place<Root: View>: View {
    let tab: Tabs
    @ViewBuilder let root: Root
    @State private var id = UUID()
    @Environment(\.desk) private var desk
    @Environment(\.wide) private var wide
    @Environment(\.tabBarPlacement) private var bar
    /// Something stands at the side of it.
    @State private var inset = false

    private var path: [Stop] {
        get { desk.paths[tab] ?? [] }
        nonmutating set { if newValue != path { desk.paths[tab] = newValue } } // the stack says it again each time it is drawn, and all of them are drawn for a new one
    }

    var body: some View {
        NavigationStack(path: Binding { path } set: { path = $0 }) {
            root.navigationDestination(for: Stop.self) { StopView(stop: $0) }
        }
        // That of the sidebar is only for the sidebar. As a tint it would color the switches too.
        .tint(nil as Color?).accentColor(desk.atSide ? Color("AccentColor") : nil)
        .environment(\.go, Go(id: id) { path.append($0) })
        .focusedSceneValue(\.back, path.isEmpty ? nil : Back(depth: path.count) { path.removeLast() })
        .onChange(of: desk.next, initial: true) { take() }
        .onChange(of: desk.tab) { take() }
        .onGeometryChange(for: Bool.self) { $0.safeAreaInsets.leading + $0.frame(in: .global).minX > 150 } action: { inset = $0 }
        .onChange(of: [wide && bar == .sidebar, inset, desk.tab == tab, bar == .topBar], initial: true) { _, now in
            // The system may name neither for a while. The search is left alone, because its field
            // loses the keys when places come or go.
            if now[2], tab != .search, now[0] || now[3] { (desk.atSide, desk.sidebar) = (now[0], now[0] && now[1]) }
        }
    }

    private func take() {
        guard desk.tab == tab, let n = desk.next else { return }
        desk.next = nil
        guard n.count > 1 else {
            path = n
            return desk.settle()
        }
        Task { // several at once leave the screen empty while an iPad is being turned
            for i in n.indices where i == 0 || path == Array(n[..<i]) {
                var t = Transaction()
                t.disablesAnimations = true
                withTransaction(t) { path = Array(n[...i]) }
                try? await Task.sleep(for: .milliseconds(100))
            }
            desk.settle()
        }
    }
}

#endif

struct StopView: View {
    let stop: Stop
    var body: some View {
        switch stop {
        case .folder(let s): FolderView(spot: s)
        case .link(let d, let id): LinkPage(device: d, id: id)
        case .device(let id): DevicePage(id: id)
        case .deleted: DeletedPage()
        case .activity: ActivityPage()
        case .ais: AIsPage()
        case .handed(let d, let s): HandedPage(server: d, share: s)
        case .settings:
            #if os(iOS)
                SettingsPage()
            #endif
        case .recovery: RecoveryPage()
        case .backup:
            #if os(iOS)
                BackupPage()
            #endif
        case .albums:
            #if os(iOS)
                AlbumsPage()
            #endif
        }
    }
}
