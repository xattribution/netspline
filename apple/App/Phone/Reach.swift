#if os(iOS)
    import NetsplineKit
    import SwiftUI
    import UIKit.UIGestureRecognizerSubclass
    import UniformTypeIdentifiers

    let onPad = UIDevice.current.userInterfaceIdiom == .pad

    /// What pointer, keyboard and several fingers do with the files of a screen on an iPad. SwiftUI
    /// drags several things at once only from iPadOS 27 on, and doesn't say whether a tap was a
    /// click, so UIKit does both here. The rows and icons say with `hand` where they are.
    @MainActor @Observable final class Hands {
        /// A folder on screen, for what is chosen in it.
        struct Folder {
            var spot: Spot
            var entries: [Entry]
            var writable: Bool
            /// A click and the keys choose here. In a narrow window everything is as on an iPhone.
            var clicks: Bool
            var chosen: Binding<Set<String>>
            var choosing: Binding<Bool>
            var open: (Entry) -> Void
            var look: ([Entry]) -> Void
            var find: (() -> Void)?
        }

        /// What a drag is over: something here, or "" for the folder on screen.
        fileprivate(set) var over: String?
        /// To be brought on screen.
        fileprivate(set) var goal: String?
        @ObservationIgnored fileprivate let marks = NSHashTable<Seat>.weakObjects()
        @ObservationIgnored fileprivate var folder: Folder?
        @ObservationIgnored fileprivate var model: Model?
        @ObservationIgnored fileprivate var undo: UndoManager?
        @ObservationIgnored fileprivate var go = Go()
        /// The last touch, as nothing in SwiftUI tells of it.
        @ObservationIgnored fileprivate var touch = (pointer: false, keys: UIKeyModifierFlags(), taps: 0, at: Date.distantPast)
        /// Something touches the list, or is dragged from it. A drag ends when the keys go elsewhere.
        @ObservationIgnored fileprivate var down = false
        /// Where Shift begins, and where the arrows are.
        @ObservationIgnored private var first: String?
        @ObservationIgnored private var last: String?

        // MARK: choosing

        /// A click is `clicked`'s to deal with. The list has its own idea of it.
        var clicking: Bool { touch.pointer && Date.now.timeIntervalSince(touch.at) < 1 && folder?.clicks == true && folder?.choosing.wrappedValue == false }

        /// Whether it was a click, which `clicked` has dealt with. Otherwise e is to be opened.
        func click(_ e: Entry) -> Bool { clicking }

        /// It chooses, and two of them open. The list isn't asked, because with Command or Shift it
        /// says so only sometimes.
        fileprivate func clicked(_ e: Entry) {
            guard let f = folder, clicking else { return }
            if touch.keys.contains(.command) {
                if f.chosen.wrappedValue.remove(e.id) == nil { f.chosen.wrappedValue.insert(e.id) }
                (first, last) = (e.id, e.id)
            } else if touch.keys.contains(.shift) { reach(e.id) } else {
                choose(e.id)
                if touch.taps == 2 { f.open(e) }
            }
        }

        fileprivate func meant(_ e: Entry) -> [Entry] {
            guard let f = folder, f.chosen.wrappedValue.contains(e.id) else { return [e] }
            return f.entries.filter { f.chosen.wrappedValue.contains($0.id) }
        }

        private func choose(_ id: String) {
            folder?.chosen.wrappedValue = [id]
            (first, last) = (id, id)
        }

        /// From where it began to there.
        private func reach(_ id: String) {
            guard let f = folder, let to = f.entries.firstIndex(where: { $0.id == id }) else { return }
            let from = first.flatMap { a in f.entries.firstIndex { $0.id == a } } ?? to
            f.chosen.wrappedValue = Set(f.entries[min(from, to)...max(from, to)].map(\.id))
            (first, last) = (f.entries[from].id, id)
        }

        /// The list chooses by itself too.
        fileprivate func follow() {
            guard let c = folder?.chosen.wrappedValue else { return }
            if c.count == 1 { (first, last) = (c.first, c.first) } else if let l = last, !c.contains(l) { (first, last) = (nil, nil) }
        }

        fileprivate func move(_ key: String, more: Bool) {
            guard let f = folder, !f.entries.isEmpty else { return }
            let es = f.entries, wide = columns
            guard let i = last.flatMap({ l in es.firstIndex { $0.id == l } }) else {
                choose([UIKeyCommand.inputUpArrow, UIKeyCommand.inputLeftArrow].contains(key) ? es[es.count - 1].id : es[0].id)
                return goal = last
            }
            var n: Int
            switch key {
            case UIKeyCommand.inputLeftArrow: n = wide > 1 ? i - 1 : i
            case UIKeyCommand.inputRightArrow: n = wide > 1 ? i + 1 : i
            case UIKeyCommand.inputUpArrow: n = i - wide
            default:
                n = i + wide
                if n >= es.count, i / wide < (es.count - 1) / wide { n = es.count - 1 }
            }
            guard es.indices.contains(n), n != i else { return }
            more ? reach(es[n].id) : choose(es[n].id)
            goal = es[n].id
        }

        /// How many stand side by side.
        private var columns: Int {
            let all = marks.allObjects.filter { $0.window != nil && !$0.row }.map { Int($0.convert($0.bounds, to: nil).minY.rounded()) }
            return max(1, Dictionary(grouping: all) { $0 }.values.map(\.count).max() ?? 1)
        }

        fileprivate func mark(_ p: CGPoint, _ v: UIView, _ fits: (Seat) -> Bool = { _ in true }) -> Seat? {
            marks.allObjects.first { $0.window != nil && fits($0) && $0.place(v).contains(p) }
        }

        // MARK: what is carried

        /// All that are chosen when it is one of them.
        fileprivate func carried(_ m: Seat) -> [Carried] {
            guard let c = m.what else { return [] }
            guard let f = folder, f.chosen.wrappedValue.contains(c.id) else { return [c] }
            return meant(c.entry).map { Carried(device: c.device, entry: $0) }
        }

        /// Whether it goes there, and as what.
        fileprivate func way(_ cs: [Carried]?, _ s: Spot) -> UIDropOperation {
            guard let cs, !cs.isEmpty else { return .copy }
            let fits = cs.filter { c in
                let from = Spot(device: c.device, path: c.entry.path)
                return c.device != s.device || from.above != s && !s.within(from)
            }
            return fits.isEmpty ? .cancel : fits.allSatisfy { $0.device == s.device } ? .move : .copy
        }

        fileprivate func take(_ ps: [NSItemProvider], into s: Spot) {
            guard let model else { return }
            Task { await model.receive(ps, into: s) }
        }

        // MARK: copy and paste

        fileprivate var picked: [Entry] { folder.map { f in f.entries.filter { f.chosen.wrappedValue.contains($0.id) } } ?? [] }

        /// Whether all that are chosen are files, for the viewer.
        fileprivate var looks: Bool { let es = picked; return !es.isEmpty && es.allSatisfy { !$0.dir } }

        fileprivate func copy() {
            guard let f = folder, let model else { return }
            UIPasteboard.general.setItemProviders(picked.map { NSItemProvider.carrying(Carried(device: f.spot.device, entry: $0), model.calls) }, localOnly: false, expirationDate: nil)
        }

        static var pastes: Bool { UIPasteboard.general.contains(pasteboardTypes: [UTType.entry.identifier, UTType.item.identifier, UTType.folder.identifier]) }

        func paste() {
            guard let f = folder, let model else { return }
            let ps = UIPasteboard.general.itemProviders, s = f.spot
            Task {
                var all: [Brought] = []
                for p in ps { await model.run { _ in if let b = try await p.brought() { all.append(b) } } }
                model.paste(all, into: s)
            }
        }
    }

    extension EnvironmentValues { @Entry var hands: Hands? }

    extension View {
        /// The files in it can be chosen, dragged and dropped on with everything an iPad has.
        /// Into a folder, also what is let go beside them.
        @ViewBuilder func hands(_ h: Hands, _ f: Hands.Folder? = nil) -> some View {
            if onPad {
                ScrollViewReader { s in
                    background { Reach(hands: h, folder: f) }
                        .environment(\.hands, h)
                        .onChange(of: h.goal) { if let g = h.goal { s.scrollTo(g) } }
                        .overlay { if h.over == "" { RoundedRectangle(cornerRadius: 12).strokeBorder(.tint, lineWidth: 3).padding(4).allowsHitTesting(false) } }
                }
            } else { self }
        }

        /// One of them. row: all of a line of a list is meant, however far this reaches.
        @ViewBuilder func hand(_ device: String, _ e: Entry, row: Bool = false) -> some View { if onPad { modifier(Hand(what: Carried(device: device, entry: e), row: row)) } else { self } }
    }

    private struct Hand: ViewModifier {
        let what: Carried
        let row: Bool
        @Environment(\.hands) private var hands

        func body(content: Content) -> some View {
            content
                .background { if let hands { SeatView(hands: hands, what: what, row: row) } }
                .overlay { if hands?.over == what.device + "/" + what.id { RoundedRectangle(cornerRadius: 12).fill(.tint.opacity(0.3)).padding(row ? -8 : -4).allowsHitTesting(false) } }
        }
    }

    private struct SeatView: UIViewRepresentable {
        let hands: Hands
        let what: Carried
        let row: Bool
        func makeUIView(context _: Context) -> Seat { Seat() }
        func updateUIView(_ v: Seat, context _: Context) {
            (v.what, v.row) = (what, row)
            hands.marks.add(v)
        }
    }

    /// Where one of them is.
    private final class Seat: UIView {
        var what: Carried?
        var row = false
        var spot: Spot? { what.flatMap { $0.entry.dir ? Spot(device: $0.device, path: $0.entry.path) : nil } }
        var key: String { what.map { $0.device + "/" + $0.id } ?? "" }
        /// The view to show while it is dragged, which only a line has for itself.
        var line: UIView? {
            guard row else { return nil }
            var v = superview
            while let x = v, !(x is UICollectionViewCell) { v = x.superview }
            return v
        }
        func place(_ v: UIView) -> CGRect { let x = line ?? self; return x.convert(x.bounds, to: v) }
        override func point(inside _: CGPoint, with _: UIEvent?) -> Bool { false }
    }

    private struct Reach: UIViewRepresentable {
        let hands: Hands
        let folder: Hands.Folder?
        @Environment(\.model) private var model
        @Environment(\.undoManager) private var undo
        @Environment(\.go) private var go

        func makeUIView(context _: Context) -> HandsView { HandsView(hands) }
        func updateUIView(_ v: HandsView, context _: Context) {
            (hands.folder, hands.model, hands.undo, hands.go) = (folder, model, undo, go)
            hands.follow()
            v.look()
        }
    }

    /// Stands behind a list. It finds the list, gives it what UIKit has for hands, and takes the
    /// keys while nobody types.
    private final class HandsView: UIView, UIDragInteractionDelegate, UIDropInteractionDelegate, UICollectionViewDragDelegate, UIGestureRecognizerDelegate {
        private let hands: Hands
        private weak var scroll: UIScrollView?
        private weak var page: UIView?
        private lazy var drag = {
            let d = UIDragInteraction(delegate: self)
            d.isEnabled = true
            return d
        }()
        private lazy var drop = UIDropInteraction(delegate: self)
        private lazy var watch = Watch(hands, { [weak self] in self?.touching() }) { [weak self] p in if let p { self?.touched(p) } else { self?.held() } }
        private lazy var band = {
            let g = UIPanGestureRecognizer(target: self, action: #selector(banded))
            g.delegate = self
            g.allowedTouchTypes = [UITouch.TouchType.indirectPointer.rawValue as NSNumber]
            return g
        }()
        private lazy var two = {
            let g = UIPanGestureRecognizer(target: self, action: #selector(swept))
            (g.minimumNumberOfTouches, g.maximumNumberOfTouches, g.delegate) = (2, 2, self)
            g.allowedTouchTypes = [UITouch.TouchType.direct.rawValue as NSNumber]
            return g
        }()
        private var opening: (key: String, task: Task<Void, Never>)?

        init(_ h: Hands) {
            hands = h
            super.init(frame: .zero)
            for n in [UIWindow.didBecomeKeyNotification, UITextField.textDidEndEditingNotification, UIResponder.keyboardDidHideNotification] {
                NotificationCenter.default.addObserver(self, selector: #selector(again), name: n, object: nil)
            }
            NotificationCenter.default.addObserver(self, selector: #selector(focused), name: UIFocusSystem.didUpdateNotification, object: nil)
        }
        @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if window != nil {
                look()
                again()
            } else { opening?.task.cancel() }
        }

        /// The list is another one when it changes to icons, and comes a moment after this.
        func look() {
            found()
            Task { [weak self] in
                try? await Task.sleep(for: .milliseconds(150))
                self?.found()
            }
        }

        private func found() {
            guard window != nil else { return }
            var r: UIResponder? = self
            while let x = r, !(x is UIViewController) { r = x.next }
            if let v = (r as? UIViewController)?.view, v !== page {
                page?.removeInteraction(drop)
                v.addInteraction(drop)
                page = v
            }
            let mine = convert(bounds, to: nil)
            guard mine.width > 0, mine.height > 0 else { return }
            func look(_ v: UIView) -> UIScrollView? {
                if v.isHidden { return nil }
                if let s = v as? UIScrollView, case let both = s.convert(s.bounds, to: nil).intersection(mine), both.width > mine.width * 0.8, both.height > mine.height * 0.6 { return s }
                for s in v.subviews { if let f = look(s) { return f } }
                return nil
            }
            if isFirstResponder, !keys { resignFirstResponder() }
            var v = superview, found: UIScrollView?
            while let x = v, found == nil {
                found = look(x)
                if x === page { break }
                v = x.superview
            }
            if let l = found as? UICollectionView, l.allowsFocus == keys, hands.folder != nil { l.allowsFocus = !keys }
            if let l = found as? UICollectionView, l === scroll, l.dragDelegate !== self || l.dropDelegate != nil { // SwiftUI sets its own again
                (l.dragDelegate, l.dropDelegate) = (self, nil)
            }
            guard let found, found !== scroll else { return }
            if let old = scroll {
                old.removeInteraction(drag)
                old.removeGestureRecognizer(band)
                old.removeGestureRecognizer(watch)
                old.removeGestureRecognizer(two)
            }
            scroll = found
            if let l = found as? UICollectionView {
                (l.dragDelegate, l.dropDelegate, l.dragInteractionEnabled) = (self, nil, true)
            } else { found.addInteraction(drag) }
            found.addGestureRecognizer(watch)
            if hands.folder != nil {
                if !(found is UICollectionView) { // a list has this by itself
                    found.addGestureRecognizer(two)
                    found.addGestureRecognizer(band)
                    found.panGestureRecognizer.require(toFail: band)
                    found.panGestureRecognizer.maximumNumberOfTouches = 1
                }
            }
        }

        /// Whether there is nothing at p.
        private func free(_ p: CGPoint) -> Bool { scroll.map { hands.mark(p, $0) == nil } ?? false }

        // MARK: the pointer

        private func touched(_ p: CGPoint) {
            take(typing: hands.touch.pointer)
            guard hands.clicking, let f = hands.folder, let scroll else { return }
            if let e = hands.mark(p, scroll)?.what?.entry { return hands.clicked(e) }
            if hands.touch.keys.isDisjoint(with: [.command, .shift]), !f.chosen.wrappedValue.isEmpty { f.chosen.wrappedValue = [] }
        }

        private var under: (from: CGPoint, before: Set<String>, places: [String: CGRect], frame: UIView)?

        /// Draws a frame around what is to be chosen. A list has this by itself.
        @objc private func banded(_ g: UIPanGestureRecognizer) {
            guard let f = hands.folder, let scroll else { return }
            let p = g.location(in: scroll)
            switch g.state {
            case .began:
                let v = UIView(), t = g.translation(in: scroll)
                v.backgroundColor = .label.withAlphaComponent(0.1)
                (v.layer.borderWidth, v.isUserInteractionEnabled) = (1, false)
                v.layer.borderColor = UIColor.label.withAlphaComponent(0.25).resolvedColor(with: traitCollection).cgColor
                scroll.addSubview(v)
                under = (CGPoint(x: p.x - t.x, y: p.y - t.y), g.modifierFlags.isDisjoint(with: [.command, .shift]) ? [] : f.chosen.wrappedValue, [:], v)
                fallthrough
            case .changed:
                guard var u = under else { return }
                for m in hands.marks.allObjects where m.window != nil { if let w = m.what { u.places[w.id] = m.place(scroll) } } // those that scroll away are still meant
                under = u
                let r = CGRect(x: min(u.from.x, p.x), y: min(u.from.y, p.y), width: abs(p.x - u.from.x), height: abs(p.y - u.from.y))
                u.frame.frame = r
                let new = u.before.union(u.places.filter { $0.value.intersects(r) }.keys)
                if new != f.chosen.wrappedValue { f.chosen.wrappedValue = new }
            default:
                under?.frame.removeFromSuperview()
                under = nil
            }
        }

        override func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard g === band, let scroll else { return true }
            let p = band.location(in: scroll), t = band.translation(in: scroll)
            return hands.folder?.clicks == true && free(CGPoint(x: p.x - t.x, y: p.y - t.y))
        }

        // MARK: two fingers

        private var sweep: (from: Int, before: Set<String>)?

        @objc private func swept(_ g: UIPanGestureRecognizer) {
            guard let f = hands.folder, let scroll else { return }
            let i = hands.mark(g.location(in: scroll), scroll)?.what.flatMap { w in f.entries.firstIndex { $0.id == w.id } }
            switch g.state {
            case .began, .changed:
                guard let i else { return }
                if sweep == nil {
                    sweep = (i, f.choosing.wrappedValue ? f.chosen.wrappedValue : [])
                    f.choosing.wrappedValue = true
                }
                guard let s = sweep else { return }
                f.chosen.wrappedValue = s.before.union(f.entries[min(s.from, i)...max(s.from, i)].map(\.id))
            default: sweep = nil
            }
        }

        // MARK: keys

        override var canBecomeFirstResponder: Bool { keys }
        /// With a menu the system shows its keyboard for what has the keys. There is nothing to type here.
        private let none = UIView()
        override var inputView: UIView? { none }
        // where the focus is, there the keys go
        override var canBecomeFocused: Bool { keys }
        private var keys: Bool { hands.folder?.clicks == true }
        override var focusEffect: UIFocusEffect? { get { nil } set {} }

        /// Whether the keys are for what is on screen here, and not for something over it.
        private var mine: Bool {
            guard let w = window, w.isKeyWindow else { return false }
            return w.rootViewController?.presentedViewController == nil && !menu(w)
        }

        /// Whether a menu of something is open. It has the arrows then.
        private func menu(_ w: UIWindow) -> Bool { (w.windowScene?.windows ?? []).contains { $0.subviews.contains { String(describing: type(of: $0)).contains("ContextMenuContainer") } } }

        /// A finger or a right click can begin a menu. The system shows its keyboard with one when
        /// something here has the keys, so they are given back when it is over.
        private func touching() { if isFirstResponder, !hands.touch.pointer { resignFirstResponder() } }

        /// A menu or a drag begins. One with the pointer is a drag, and that ends when the keys go elsewhere.
        private func held() {
            guard keys else { return }
            if hands.touch.pointer {
                Task { [weak self] in // when no drag comes of it
                    try? await Task.sleep(for: .seconds(2))
                    guard let self, !dragging else { return }
                    hands.down = false
                }
                return
            }
            hands.down = false
            resignFirstResponder()
            taking?.cancel()
            taking = Task { [weak self] in
                repeat { try? await Task.sleep(for: .milliseconds(500)) } while !Task.isCancelled && self?.window.map { self?.menu($0) == true } == true
                if !Task.isCancelled { self?.again() }
            }
        }

        private var taking: Task<Void, Never>?
        /// When what had them is gone, which takes a viewer or a sheet a moment.
        @objc private func again() {
            guard !seeking else { return }
            taking?.cancel()
            taking = Task { [weak self] in
                for _ in 0..<12 {
                    try? await Task.sleep(for: .milliseconds(300))
                    guard !Task.isCancelled, let self else { return }
                    if isFirstResponder { break }
                    take()
                }
                while true { // a list that is read again after a drag can lose them later, and then nobody has them
                    try? await Task.sleep(for: .seconds(1))
                    guard !Task.isCancelled, let self, window != nil else { return }
                    take(idle: true)
                }
            }
        }

        /// A line that was clicked gets the focus, and with it the keys.
        @objc private func focused(_ n: Notification) {
            guard keys, mine, !hands.down, let scroll, let c = n.userInfo?[UIFocusSystem.focusUpdateContextUserInfoKey] as? UIFocusUpdateContext, let v = c.nextFocusedItem as? UIView, v !== self, v.isDescendant(of: scroll) else { return }
            Task { [weak self] in
                guard let self else { return }
                UIFocusSystem.focusSystem(for: self)?.requestFocusUpdate(to: self)
                becomeFirstResponder()
            }
        }

        /// Not from a field someone types in, unless they click a file.
        private func take(typing: Bool = false, idle: Bool = false) {
            func holds(_ v: UIView) -> UIView? {
                if v.isFirstResponder { return v }
                for x in v.subviews { if let f = holds(x) { return f } }
                return nil
            }
            guard keys, mine, !hands.down, !isFirstResponder, let window else { return }
            if typing { seeking = false } else if seeking || holds(window) is any UITextInput { return }
            if idle, let v = holds(window), !(v is HandsView) { return }
            becomeFirstResponder()
        }

        override var keyCommands: [UIKeyCommand]? {
            guard mine, let f = hands.folder else { return nil }
            var all: [(String, UIKeyModifierFlags)] = []
            for k in [UIKeyCommand.inputUpArrow, UIKeyCommand.inputDownArrow, UIKeyCommand.inputLeftArrow, UIKeyCommand.inputRightArrow] { all += [(k, UIKeyModifierFlags()), (k, UIKeyModifierFlags.shift)] }
            if hands.looks { all.append((" ", UIKeyModifierFlags())) }
            if hands.picked.count == 1 { all += [("\r", UIKeyModifierFlags()), (UIKeyCommand.inputDownArrow, UIKeyModifierFlags.command)] }
            if !f.chosen.wrappedValue.isEmpty || f.choosing.wrappedValue { all.append((UIKeyCommand.inputEscape, [])) }
            return all.map { k, m in
                let c = UIKeyCommand(input: k, modifierFlags: m, action: #selector(keyed))
                c.wantsPriorityOverSystemBehavior = true
                return c
            }
        }

        @objc private func keyed(_ c: UIKeyCommand) {
            guard let f = hands.folder, let k = c.input else { return }
            switch k {
            case UIKeyCommand.inputEscape: (f.choosing.wrappedValue, f.chosen.wrappedValue) = (false, [])
            case " ": f.look(hands.picked)
            case "\r": if let e = hands.picked.first { f.open(e) }
            case UIKeyCommand.inputDownArrow where c.modifierFlags.contains(.command): if let e = hands.picked.first { f.open(e) }
            default: hands.move(k, more: c.modifierFlags.contains(.shift))
            }
        }

        override func canPerformAction(_ a: Selector, withSender s: Any?) -> Bool {
            switch a {
            case #selector(copy(_:)): mine && !hands.picked.isEmpty
            case #selector(selectAll(_:)): mine && hands.folder?.entries.isEmpty == false
            case #selector(paste(_:)): mine && hands.folder?.writable == true && Hands.pastes
            case #selector(find(_:)): mine && hands.folder?.find != nil
            case #selector(keyed): true
            default: false
            }
        }
        /// The field of the folder is about to open, and nothing here takes the keys from it.
        private var seeking = false
        override func find(_: Any?) {
            taking?.cancel()
            seeking = true
            hands.folder?.find?()
            taking = Task { [weak self] in // a field that is only a symbol in the bar doesn't always open for SwiftUI, nor get the keys
                for _ in 0..<8 {
                    try? await Task.sleep(for: .milliseconds(400))
                    guard !Task.isCancelled, let self, let s = search else { break }
                    if s.searchBar.searchTextField.isFirstResponder { continue } // it may lose them again while it opens
                    s.isActive = true
                    s.searchBar.searchTextField.becomeFirstResponder()
                }
                self?.seeking = false
            }
        }

        private var search: UISearchController? {
            var r: UIResponder? = self
            while let x = r {
                if let s = (x as? UIViewController)?.navigationItem.searchController ?? (x as? UINavigationController)?.topViewController?.navigationItem.searchController { return s }
                r = x.next
            }
            return nil
        }
        override func copy(_: Any?) { hands.copy() }
        override func paste(_: Any?) { hands.paste() }
        override func selectAll(_: Any?) { if let f = hands.folder { f.chosen.wrappedValue = Set(f.entries.map(\.id)) } }

        // MARK: dragging away

        private func items(_ s: any UIDragSession) -> [UIDragItem] {
            guard let scroll, let model = hands.model, let m = hands.mark(s.location(in: scroll), scroll, { $0.what != nil }) else { return [] }
            let had = Set(s.items.compactMap { ($0.localObject as? Carried)?.id })
            return hands.carried(m).filter { !had.contains($0.id) }.map { item($0, model) }
        }

        private func item(_ c: Carried, _ model: Model) -> UIDragItem {
            let i = UIDragItem(itemProvider: .carrying(c, model.calls))
            i.localObject = c
            return i
        }

        func dragInteraction(_: UIDragInteraction, itemsForBeginning s: any UIDragSession) -> [UIDragItem] { items(s) }
        func dragInteraction(_: UIDragInteraction, itemsForAddingTo s: any UIDragSession, withTouchAt _: CGPoint) -> [UIDragItem] { items(s) }

        // a list has a way of its own to drag, which keeps any other from beginning
        func collectionView(_: UICollectionView, itemsForBeginning s: any UIDragSession, at i: IndexPath) -> [UIDragItem] {
            // it asks for each that is chosen
            if let f = hands.folder, let model = hands.model, i.section == 0, f.entries.indices.contains(i.item) { return [item(Carried(device: f.spot.device, entry: f.entries[i.item]), model)] }
            return items(s)
        }
        func collectionView(_: UICollectionView, itemsForAddingTo s: any UIDragSession, at _: IndexPath, point _: CGPoint) -> [UIDragItem] { items(s) }
        func collectionView(_: UICollectionView, dragPreviewParametersForItemAt i: IndexPath) -> UIDragPreviewParameters? { (scroll as? UICollectionView)?.cellForItem(at: i).map { shape(of: $0) } }

        /// Without the part of a line that is below the sidebar.
        private func shape(of l: UIView) -> UIDragPreviewParameters {
            let p = UIDragPreviewParameters(), left = max(4, superview.map { l.convert($0.safeAreaLayoutGuide.layoutFrame, from: $0).minX } ?? 0)
            p.backgroundColor = .systemBackground
            p.visiblePath = UIBezierPath(roundedRect: CGRect(x: left, y: 0, width: l.bounds.width - left - 4, height: l.bounds.height), cornerRadius: 12)
            return p
        }

        func dragInteraction(_: UIDragInteraction, previewForLifting i: UIDragItem, session _: any UIDragSession) -> UITargetedDragPreview? {
            guard let scroll, let c = i.localObject as? Carried, let m = hands.marks.allObjects.first(where: { $0.window != nil && $0.what?.id == c.id && $0.what?.device == c.device }) else { return nil }
            let p = UIDragPreviewParameters(), r = m.place(scroll)
            p.backgroundColor = .systemBackground
            if let l = m.line { return UITargetedDragPreview(view: l, parameters: shape(of: l)) }
            guard let v = scroll.resizableSnapshotView(from: r, afterScreenUpdates: false, withCapInsets: .zero) else { return nil }
            p.visiblePath = UIBezierPath(roundedRect: v.bounds, cornerRadius: 12)
            return UITargetedDragPreview(view: v, parameters: p, target: UIDragPreviewTarget(container: scroll, center: CGPoint(x: r.midX, y: r.midY)))
        }

        func dragInteraction(_: UIDragInteraction, session _: any UIDragSession, didEndWith _: UIDropOperation) { ended() }
        func collectionView(_: UICollectionView, dragSessionDidEnd _: any UIDragSession) { ended() }

        func dragInteraction(_: UIDragInteraction, sessionWillBegin _: any UIDragSession) { dragging = true }
        func collectionView(_: UICollectionView, dragSessionWillBegin _: any UIDragSession) { dragging = true }

        private var dragging = false
        private func ended() {
            (dragging, hands.down) = (false, false)
            taking?.cancel()
            taking = Task { [weak self] in // the list is read again after a drag, and the keys can be gone then
                try? await Task.sleep(for: .milliseconds(700))
                guard !Task.isCancelled, let self else { return }
                if isFirstResponder { resignFirstResponder() }
                again()
                try? await Task.sleep(for: .seconds(1)) // the focus may have gone to the sidebar meanwhile
                guard mine, keys, isFirstResponder, !hands.down, let f = UIFocusSystem.focusSystem(for: self), let i = f.focusedItem, i !== self else { return }
                f.requestFocusUpdate(to: self)
            }
        }

        // MARK: and here

        /// The folder it would go to, what is lit then, and as what it goes.
        private func aim(_ s: any UIDropSession) -> (Spot, String, UIDropOperation)? {
            guard let page else { return nil }
            let cs = s.localDragSession.map { $0.items.compactMap { $0.localObject as? Carried } }
            if let m = hands.mark(s.location(in: page), page, { $0.spot != nil }), let t = m.spot, case let w = hands.way(cs, t), w != .cancel { return (t, m.key, w) }
            guard let f = hands.folder, f.writable, case let w = hands.way(cs, f.spot), w != .cancel else { return nil }
            return (f.spot, "", w)
        }

        func dropInteraction(_: UIDropInteraction, canHandle s: any UIDropSession) -> Bool { s.hasItemsConforming(toTypeIdentifiers: [UTType.entry.identifier, UTType.item.identifier, UTType.folder.identifier]) }

        func dropInteraction(_: UIDropInteraction, sessionDidUpdate s: any UIDropSession) -> UIDropProposal {
            let a = aim(s)
            if hands.over != a?.1 { hands.over = a?.1 }
            wait(a.flatMap { $0.1.isEmpty ? nil : ($0.0, $0.1) })
            return UIDropProposal(operation: a?.2 ?? .cancel)
        }

        /// A folder opens when one stays over it.
        private func wait(_ a: (Spot, String)?) {
            guard opening?.key != a?.1 else { return }
            opening?.task.cancel()
            opening = a.map { s, k in
                (k, Task { [weak self] in
                    try? await Task.sleep(for: .seconds(1.5))
                    guard !Task.isCancelled, let self else { return }
                    hands.over = nil
                    hands.go(.folder(s))
                })
            }
        }

        private func left() {
            wait(nil)
            if hands.over != nil { hands.over = nil }
        }
        func dropInteraction(_: UIDropInteraction, sessionDidExit _: any UIDropSession) { left() }
        func dropInteraction(_: UIDropInteraction, sessionDidEnd _: any UIDropSession) { left() }

        func dropInteraction(_: UIDropInteraction, performDrop s: any UIDropSession) {
            guard let (to, _, _) = aim(s), let model = hands.model else { return left() }
            let cs = s.localDragSession.map { $0.items.compactMap { $0.localObject as? Carried } } ?? []
            if cs.isEmpty { hands.take(s.items.map(\.itemProvider), into: to) } else { model.put(cs.map(Brought.entry), into: to, undo: hands.undo) }
            hands.folder?.chosen.wrappedValue = []
            left()
        }
    }

    /// Knows what touched the list last, and takes nothing from anyone.
    private final class Watch: UIGestureRecognizer, UIGestureRecognizerDelegate {
        private weak var hands: Hands?
        /// Where it ended, or nil when something else has taken it over.
        private let done: (CGPoint?) -> Void
        private let begins: () -> Void
        private var from = CGPoint.zero

        init(_ h: Hands, _ begins: @escaping () -> Void, _ f: @escaping (CGPoint?) -> Void) {
            (hands, self.begins, done) = (h, begins, f)
            super.init(target: nil, action: nil)
            (cancelsTouchesInView, delaysTouchesEnded, delegate) = (false, false, self)
        }
        func gestureRecognizer(_: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith _: UIGestureRecognizer) -> Bool { true }

        override func touchesBegan(_ ts: Set<UITouch>, with e: UIEvent) {
            guard let t = ts.first else { return }
            from = t.location(in: view)
            hands?.touch = (t.type == .indirectPointer && !e.buttonMask.contains(.secondary), e.modifierFlags, t.tapCount, .now)
            hands?.down = true
            begins()
        }
        override func touchesEnded(_ ts: Set<UITouch>, with _: UIEvent) {
            hands?.touch.at = .now
            hands?.down = false
            if let p = ts.first?.location(in: view), hypot(p.x - from.x, p.y - from.y) < 8 { done(p) }
            state = .failed
        }
        override func touchesCancelled(_: Set<UITouch>, with _: UIEvent) { state = .failed }
        /// However it ended.
        override func reset() {
            super.reset()
            if hands?.down == true { done(nil) }
        }
    }

    // MARK: files on their way

    /// Opens a folder in a window of its own when it is let go at the edge of the screen.
    nonisolated let folderActivity = "com.netspline.app.folder"

    nonisolated extension NSItemProvider {
        /// A file or folder for another app, fetched when it is let go there, and for Netspline
        /// itself only what it is.
        static func carrying(_ c: Carried, _ calls: Netspline) -> NSItemProvider {
            let p = NSItemProvider(), e = c.entry
            func file(_ t: UTType, _ f: @escaping @Sendable () async throws -> URL) {
                p.registerFileRepresentation(forTypeIdentifier: t.identifier, visibility: .all) { done in
                    let done = Done(done)
                    let work = Task { do { done.f(try await f(), false, nil) } catch { done.f(nil, false, error) } }
                    let n = Progress(totalUnitCount: 1)
                    n.cancellationHandler = { work.cancel() }
                    return n
                }
            }
            if e.dir {
                p.suggestedName = e.name
                file(.folder) { try await Opened.tree(calls, c.device, e) }
                file(.zip) { try await Opened.fetch(calls, c.device, e) }
                let a = NSUserActivity(activityType: folderActivity)
                (a.title, a.userInfo) = (e.name, ["device": c.device, "path": e.path])
                p.registerObject(a, visibility: .all)
            } else {
                let t = UTType(filenameExtension: e.ext) ?? .data
                p.suggestedName = t.preferredFilenameExtension == e.ext ? (e.name as NSString).deletingPathExtension : e.name // the type's own ending is put behind it
                file(t) { try await Opened.fetch(calls, c.device, e) }
            }
            p.registerDataRepresentation(forTypeIdentifier: UTType.entry.identifier, visibility: .ownProcess) { done in
                done(try? JSONEncoder().encode(c), nil)
                return nil
            }
            return p
        }

        /// The system hands it over on one thread and takes it on any.
        private struct Done: @unchecked Sendable {
            let f: (URL?, Bool, (any Error)?) -> Void
            init(_ f: @escaping (URL?, Bool, (any Error)?) -> Void) { self.f = f }
        }

        private static func name(_ said: String?, of u: URL) -> String {
            guard let s = said?.replacing("/", with: ":"), !s.isEmpty else { return u.lastPathComponent }
            return u.pathExtension.isEmpty || (s as NSString).pathExtension.lowercased() == u.pathExtension.lowercased() ? s : s + "." + u.pathExtension
        }

        /// What it holds: something of ours, or a copy of a file in a folder of its own.
        nonisolated(nonsending) func brought() async throws -> Brought? {
            if hasItemConformingToTypeIdentifier(UTType.entry.identifier) {
                let d: Data? = await withCheckedContinuation { c in _ = loadDataRepresentation(forTypeIdentifier: UTType.entry.identifier) { d, _ in c.resume(returning: d) } }
                if let d, let c = try? JSONDecoder().decode(Carried.self, from: d) { return .entry(c) }
            }
            guard let t = registeredTypeIdentifiers.first(where: { i in UTType(i).map { !$0.conforms(to: .livePhoto) && ($0.conforms(to: .item) || $0.conforms(to: .folder)) } ?? false }) else { return nil }
            // what was copied in another app comes as a file called by a number
            var said = suggestedName
            if said == nil, hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
                let u: URL? = await withCheckedContinuation { c in _ = loadObject(ofClass: URL.self) { u, _ in c.resume(returning: u) } }
                said = u?.lastPathComponent
            }
            let name = said
            return try await withCheckedThrowingContinuation { c in
                _ = loadFileRepresentation(forTypeIdentifier: t) { u, bad in // it is gone when this ends
                    guard let u else { return c.resume(throwing: bad ?? NetsplineError("The file didn’t come")) }
                    c.resume(with: Result { .file(try u.kept(Self.name(name, of: u))) })
                }
            }
        }
    }

    nonisolated extension URL {
        /// A copy that stays until it is deleted, in a folder of its own.
        func kept(_ name: String? = nil) throws -> URL {
            let dir = Self.brought.appending(path: UUID().uuidString)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            let to = dir.appending(path: name ?? lastPathComponent)
            try FileManager.default.copyItem(at: self, to: to)
            return to
        }
        private static let brought = URL.temporaryDirectory.appending(path: "Brought")
        /// Deletes such a copy, and nothing else.
        func drop() {
            let dir = deletingLastPathComponent()
            if dir.deletingLastPathComponent().standardizedFileURL.path == Self.brought.standardizedFileURL.path { try? FileManager.default.removeItem(at: dir) }
        }
    }

    extension Model {
        /// Files of another app, each sent as soon as it is here.
        func receive(_ ps: [NSItemProvider], into s: Spot) async {
            let coming = ps.map { p in Task { try await p.brought() } } // all have to be asked for at once
            for c in coming {
                await run { _ in
                    guard case .file(let u)? = try await c.value else { return }
                    await self.send([u], to: s)
                }
            }
        }
    }

    extension Opened {
        /// A folder as a folder, with all that is in it.
        nonisolated static func tree(_ calls: Netspline, _ device: String, _ e: Entry) async throws -> URL {
            let top = URL.temporaryDirectory.appending(path: "Brought").appending(path: UUID().uuidString).appending(path: e.name, directoryHint: .isDirectory)
            try await fill(calls, device, e.path, top)
            return top
        }

        nonisolated private static func fill(_ calls: Netspline, _ device: String, _ path: String, _ to: URL) async throws {
            try FileManager.default.createDirectory(at: to, withIntermediateDirectories: true)
            for e in try await calls.list(device, path).entries {
                try Task.checkCancellation()
                let at = to.appending(path: e.name)
                if e.dir { try await fill(calls, device, e.path, at) } else { try await calls.fetch(device, e.path, folder: false, to: at, progress: nil) }
            }
        }
    }

    /// The same for what SwiftUI takes itself, which is what is let go in the sidebar.
    nonisolated extension Brought: Transferable {
        static var transferRepresentation: some TransferRepresentation {
            DataRepresentation(importedContentType: .entry) { .entry(try JSONDecoder().decode(Carried.self, from: $0)) }
            FileRepresentation(importedContentType: .folder) { .file(try $0.file.kept()) }
            FileRepresentation(importedContentType: .item) { .file(try $0.file.kept()) }
        }
    }

    extension Desk {
        /// Something let go on a device of the sidebar. All a device has is in its folders, so with
        /// more than one of them the person says which.
        func put(_ all: [Brought], on device: String, _ model: Model) {
            guard !all.isEmpty else { return }
            if let l = model.tops[device]?.entries.filter(\.dir), l.count == 1 { model.put(all, into: Spot(device: device, path: l[0].path), undo: nil) } else { sheet = .put(device, all) }
        }
    }

    struct PutSheet: View {
        let device: String
        let what: [Brought]
        @Environment(\.model) private var model
        @Environment(\.undoManager) private var undo

        var body: some View {
            let es = what.compactMap { if case .entry(let c) = $0 { c } else { nil } }, moves = !es.isEmpty && es.allSatisfy { $0.device == device }
            ChooseSheet(choice: Choice(title: moves ? "Move" : "Copy To", action: moves ? "Move" : "Copy", only: device, bad: { s in
                es.contains { c in c.device == s.device && (Spot(device: c.device, path: c.entry.path).above == s || s.within(Spot(device: c.device, path: c.entry.path))) }
            }) { model.put(what, into: $0, undo: undo) })
        }
    }
#endif
