import NetsplineKit
import SwiftUI

struct Root: View {
    @Environment(\.model) private var model
    /// The folder a window was opened for.
    var start: Spot?
    @State private var desk: Desk
    #if os(macOS)
        @Environment(\.appearsActive) private var active
    #endif

    init(start: Spot? = nil, desk: Desk? = nil) {
        self.start = start
        _desk = State(initialValue: desk ?? Desk())
    }

    /// Of several windows only one says what went wrong and goes where a notification leads.
    private var front: Bool { Desk.front == nil || Desk.front === desk }

    var body: some View {
        @Bindable var model = model
        Group {
            if !model.problem.isEmpty {
                ContentUnavailableView("Netspline didn’t start", systemImage: "exclamationmark.triangle", description: Text(model.problem))
            } else if let s = model.state {
                if s.phase == .ready { Main() } else { Welcome(state: s) }
            } else {
                Color.clear
            }
        }
        .environment(\.desk, desk)
        #if os(iOS)
            .modifier(Windowed(desk: desk, start: start))
        #endif
        #if DEBUG && os(iOS)
            .onAppear { // a task of the view's would end when something covers it
                guard let o = ProcessInfo.processInfo.environment["SEE"], !See.begun else { return }
                See.begun = true
                Task {
                    await See.run(model, desk, URL(filePath: o))
                    exit(0)
                }
            }
        #endif
        .onAppear { Desk.front = desk }
        #if os(macOS)
            .onChange(of: active) { if active { Desk.front = desk } }
            .onAppear { if let start, desk.trail.before.isEmpty { desk.trail.begin(start) } }
        #endif
        .alert(model.trouble ?? "", isPresented: Binding { model.trouble != nil && front } set: { if !$0 { model.trouble = nil } }) {}
        .onChange(of: model.wanted, initial: true) {
            guard front, let w = model.wanted, model.state?.phase == .ready else { return }
            desk.go(w)
            model.wanted = nil
        }
    }
}

#if os(iOS)
/// The places. The system decides how they look: a bar at the foot of an iPhone, that or a
/// sidebar on an iPad. Mac/Main.swift is the Mac's.
struct Main: View {
    @Environment(\.model) private var model
    @Environment(\.desk) private var desk
    @Environment(\.horizontalSizeClass) private var width
    @Environment(\.colorScheme) private var scheme
    /// Whether the places that only the sidebar has are there.
    @State private var all = false
    /// An open iPhone Duo is wide too, but its bar stands at the side and there is no sidebar.
    private var wide: Bool { width == .regular && UIDevice.current.userInterfaceIdiom == .pad }

    var body: some View {
        @Bindable var desk = desk
        TabView(selection: $desk.tab) {
            Tab("Files", systemImage: "folder", value: Tabs.files) { Place(tab: .files) { FilesPlace() } }
                .badge(wide ? 0 : model.asks.count)
            Tab("Links", systemImage: "link", value: Tabs.links) { Place(tab: .links) { LinksPlace() } }
            Tab("Transfers", systemImage: "arrow.up.arrow.down", value: Tabs.transfers) { Place(tab: .transfers) { TransfersPlace() } }
                .badge(model.moving)
            Tab("Devices", systemImage: "laptopcomputer.and.iphone", value: Tabs.devices) { Place(tab: .devices) { DevicesPlace() } }
                .badge(model.state?.joins.count ?? 0)
            if all { // in a bar the menu of Files leads to them, and one that was chosen would stay in it
                Tab("Activity", systemImage: "clock", value: Tabs.activity) { Place(tab: .activity) { ActivityPage() } }.tabPlacement(.sidebarOnly)
                Tab("AIs", systemImage: "sparkles", value: Tabs.ais) { Place(tab: .ais) { AIsPage() } }.badge(model.asks.count).tabPlacement(.sidebarOnly)
                Tab("Recently Deleted", systemImage: "trash", value: Tabs.deleted) { Place(tab: .deleted) { DeletedPage() } }.tabPlacement(.sidebarOnly)
                Tab("Settings", systemImage: "gear", value: Tabs.settings) { Place(tab: .settings) { SettingsPage() } }.tabPlacement(.sidebarOnly)
            }
            // After the four above. With them after it the app hung as soon as the field had the keys,
            // because the system put the tabs in order again and again.
            Tab(value: Tabs.search, role: .search) { Place(tab: .search) { SearchPlace() } }
            if all {
                TabSection("Locations") {
                    ForEach(model.others) { d in
                        Tab(d.name, systemImage: d.symbol, value: Tabs.device(d.id)) { Place(tab: .device(d.id)) { FolderView(spot: Spot(device: d.id, path: "")) } }
                            .tabPlacement(.sidebarOnly)
                            .dropDestination(for: Brought.self) { desk.put($0, on: d.id, model) }
                            .springLoadingBehavior(.enabled)
                    }
                }
                .tabPlacement(.sidebarOnly)
            }
        }
        .tabViewStyle(.sidebarAdaptable)
        .tabBarMinimizeBehavior(.onScrollDown)
        .tint(desk.atSide && scheme == .dark ? Color(.main) : nil as Color?) // white on what is chosen in the sidebar can be read then
        .background(Anchor(show: desk.show))
            .sheet(item: $desk.sheet) { SheetView(sheet: $0).closed { desk.sheet = nil } }
            .focusedSceneValue(\.desk, desk)
            .environment(\.wide, wide)
            .onChange(of: wide) {
                if !wide { (desk.atSide, desk.sidebar) = (false, false) }
                desk.settle()
            }
            .onChange(of: desk.atSide, initial: true) {
                if desk.atSide { return all = true }
                desk.settle()
                Task { // the one on screen can't go before another one is there
                    try? await Task.sleep(for: .milliseconds(300))
                    all = desk.atSide
                }
            }
            .onChange(of: desk.sidebar) { desk.settle() }
            .task {
                try? await Task.sleep(for: .milliseconds(500))
                desk.show.settleBar()
                if onPad { UIMenuSystem.main.setNeedsRebuild() } // else the first key of all is the system's, and Command-comma opens its own Settings
            }
            .onChange(of: desk.tab) { desk.settle() }
    }
}

#endif

struct SheetView: View {
    let sheet: Desk.Sheet
    var body: some View {
        switch sheet {
        case .share(let d, let e): ShareSheet(device: d, entry: e)
        case .receive(let s): ReceiveSheet(start: s)
        case .approve(let j): ApproveSheet(join: j)
        case .addDevice: AddDeviceSheet()
        case .move(let d, let es): MoveSheet(device: d, entries: es)
        case .copy(let d, let es): CopySheet(device: d, entries: es)
        case .send(let u): SendSheet(files: u)
        case .info(let d, let e): InfoSheet(device: d, entry: e)
        case .put(let d, let all):
            #if os(iOS)
                PutSheet(device: d, what: all)
            #endif
        }
    }
}

extension Device {
    var symbol: String { kindSymbol(kind.rawValue, name) }
    var word: String { kindWord(kind.rawValue, name) }
}

extension Model {
    /// How a device is reached, or since when it isn't.
    func standing(_ d: Device) -> String {
        if d.link == .this { return "This device" }
        guard d.online, d.link != .offline else {
            guard let t = d.lastSeen, t.timeIntervalSince1970 > 0 else { return "Offline" }
            return "Offline since \(t.plain)"
        }
        let w = state?.way(d) ?? ""
        return w.isEmpty ? "On" : w
    }
}

nonisolated func kindSymbol(_ k: String, _ name: String = "") -> String {
    if Device.pad(k, name) { return "ipad" }
    return switch k {
    case "mac": "macbook"
    case "nas": "xserve"
    case "android": "smartphone"
    case "ios": "iphone"
    case "web": "globe"
    default: "desktopcomputer"
    }
}

nonisolated func kindWord(_ k: String, _ name: String = "") -> String {
    if Device.pad(k, name) { return "iPad" }
    return switch k {
    case "windows": "Windows PC"
    case "linux": "Linux computer"
    case "mac": "Mac"
    case "nas": "NAS"
    case "android": "Android phone"
    case "ios": "iPhone or iPad"
    case "web": "Browser"
    default: "Device"
    }
}
