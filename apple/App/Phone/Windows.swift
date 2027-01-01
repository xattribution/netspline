#if os(iOS)
    import SwiftUI

    /// What a window of an iPad needs because there can be several: it comes back where it was, it
    /// can be opened with a folder let go at the edge of the screen, and it knows when it is in front.
    struct Windowed: ViewModifier {
        let desk: Desk
        let start: Spot?
        @SceneStorage("here") private var here = ""
        @State private var begun = false

        private struct Here: Codable { var tab: String; var way: [Spot] }
        private static let places: [(String, Tabs)] = [("files", .files), ("links", .links), ("transfers", .transfers), ("devices", .devices), ("search", .search), ("activity", .activity), ("ais", .ais), ("deleted", .deleted), ("settings", .settings)]

        func body(content: Content) -> some View {
            if onPad {
                content
                    .background { InFront(desk: desk) }
                    .onAppear { begin() }
                    .onChange(of: now) { if begun { here = now } }
                    .onContinueUserActivity(folderActivity) { a in
                        guard let d = a.userInfo?["device"] as? String, let p = a.userInfo?["path"] as? String else { return }
                        desk.go(Wanted(tab: .files, stop: .folder(Spot(device: d, path: p))))
                    }
            } else { content }
        }

        private func begin() {
            guard !begun else { return }
            begun = true
            guard desk.next == nil else { return }
            if let h = try? JSONDecoder().decode(Here.self, from: Data(here.utf8)), let t = Self.places.first(where: { $0.0 == h.tab })?.1 {
                (desk.tab, desk.paths[t]) = (t, h.way.map(Stop.folder))
            } else if let start, !start.device.isEmpty { desk.paths[.files] = [.folder(start)] }
        }

        /// The place and the folders one went through. A device of the sidebar is a folder of Files here,
        /// because it can be away the next time.
        private var now: String {
            var way: [Spot] = []
            for s in desk.paths[desk.tab] ?? [] { if case .folder(let x) = s { way.append(x) } else { break } }
            var tab = Self.places.first { $0.1 == desk.tab }?.0
            if case .device(let d) = desk.tab { (tab, way) = ("files", [Spot(device: d, path: "")] + way) }
            let e = JSONEncoder()
            e.outputFormatting = .sortedKeys
            return (try? e.encode(Here(tab: tab ?? "files", way: way))).map { String(decoding: $0, as: UTF8.self) } ?? ""
        }
    }

    extension Desk {
        /// Said when nobody is signed in any more. SwiftUI would tell a window that is covered only once it is seen again.
        static let left = Notification.Name("left")
        /// After signing out, in whichever window: nothing of that account is left here.
        func startOver() {
            show.close()
            stop()
            (tab, paths, next, jump, sheet, picked) = (.files, [:], nil, nil, nil, Picked())
        }
    }

    private struct InFront: UIViewRepresentable {
        let desk: Desk
        func makeUIView(context _: Context) -> Look { Look(desk) }
        func updateUIView(_: Look, context _: Context) {}

        final class Look: UIView {
            private weak var desk: Desk?
            init(_ d: Desk) {
                desk = d
                super.init(frame: .zero)
                isUserInteractionEnabled = false
                NotificationCenter.default.addObserver(self, selector: #selector(came), name: UIWindow.didBecomeKeyNotification, object: nil)
                NotificationCenter.default.addObserver(self, selector: #selector(left), name: Desk.left, object: nil)
                for n in [UIScene.didEnterBackgroundNotification, UIScene.didDisconnectNotification] { NotificationCenter.default.addObserver(self, selector: #selector(went), name: n, object: nil) }
            }
            @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }
            override func didMoveToWindow() {
                super.didMoveToWindow()
                if window?.isKeyWindow == true { Desk.front = desk }
            }
            @objc private func left() { desk?.startOver() }
            @objc private func came(_ n: Notification) { if let w = window, n.object as? UIWindow === w { Desk.front = desk } }
            @objc private func went(_ n: Notification) { if let s = window?.windowScene, n.object as? UIScene === s, Desk.front === desk { Desk.front = nil } }
        }
    }
#endif
