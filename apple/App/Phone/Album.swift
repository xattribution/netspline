#if os(iOS)
    import AVKit
    import NetsplineKit
    import Network
    import SwiftUI

    /// Photos and films of a folder on a dark screen: swipe to the next, pinch or tap twice to go
    /// close, tap for the bars, pull down to leave. A photo comes as large as the screen first.
    /// The file itself follows when someone goes close, or at once where data costs nothing.
    @MainActor final class Album: UIPageViewController, UIPageViewControllerDataSource, UIPageViewControllerDelegate, UIGestureRecognizerDelegate {
        fileprivate let model: Model
        fileprivate let device: String
        private let files: [Entry]
        fileprivate weak var show: Show?
        fileprivate private(set) var bars = true
        private let pull = UIPanGestureRecognizer()
        private let pad = UIDevice.current.userInterfaceIdiom == .pad
        /// In a wide window of an iPad the picture goes as far as the edge, with the name on glass
        /// over it and small pictures of the others at the foot.
        fileprivate private(set) var roomy = false
        private let name = Name()
        private let at = At()
        private var strip: UIHostingController<Strip>?
        private let ended: () -> Void

        init(_ model: Model, _ device: String, _ files: [Entry], _ first: Entry, _ show: Show, ended: @escaping () -> Void) {
            (self.model, self.device, self.files, self.show, self.ended) = (model, device, files, show, ended)
            super.init(transitionStyle: .scroll, navigationOrientation: .horizontal, options: [.interPageSpacing: 24])
            (dataSource, delegate) = (self, self)
            setViewControllers([Page(self, files.firstIndex(of: first) ?? 0, files.first { $0 == first } ?? first)], direction: .forward, animated: false)
        }

        @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }

        private var page: Page? { viewControllers?.first as? Page }
        #if DEBUG
            var now: String? { page?.now }
        #endif
        override var prefersStatusBarHidden: Bool { !bars }
        override var prefersHomeIndicatorAutoHidden: Bool { !bars }
        override var preferredStatusBarStyle: UIStatusBarStyle { .lightContent }

        override func viewDidLoad() {
            super.viewDidLoad()
            view.backgroundColor = .black
            navigationItem.leftBarButtonItem = UIBarButtonItem(systemItem: .close, primaryAction: UIAction { [weak self] _ in self?.leave() })
            navigationItem.rightBarButtonItem = UIBarButtonItem(image: UIImage(systemName: "square.and.arrow.up"), primaryAction: UIAction(title: "Share") { [weak self] _ in self?.share() })
            pull.addTarget(self, action: #selector(pulled))
            pull.delegate = self
            view.addGestureRecognizer(pull)
            for (key, step) in [(UIKeyCommand.inputLeftArrow, -1), (UIKeyCommand.inputRightArrow, 1), (UIKeyCommand.inputEscape, 0), (" ", 0)] {
                let k = UIKeyCommand(action: #selector(keyed), input: key, propertyList: step)
                k.wantsPriorityOverSystemBehavior = true
                addKeyCommand(k)
            }
            if pad, files.count > 1 { addStrip() }
            named()
        }

        private func addStrip() {
            let h = UIHostingController(rootView: Strip(files: files, device: device, model: model, at: at) { [weak self] i in self?.jump(to: i) })
            strip = h
            h.view.backgroundColor = .clear
            h.sizingOptions = .intrinsicContentSize
            h.safeAreaRegions = []
            addChild(h)
            h.view.translatesAutoresizingMaskIntoConstraints = false
            view.addSubview(h.view)
            NSLayoutConstraint.activate([
                h.view.centerXAnchor.constraint(equalTo: view.centerXAnchor),
                h.view.widthAnchor.constraint(lessThanOrEqualTo: view.widthAnchor, constant: -40),
                h.view.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -8),
            ])
            h.didMove(toParent: self)
        }

        override func viewWillLayoutSubviews() {
            super.viewWillLayoutSubviews()
            let now = pad && traitCollection.horizontalSizeClass == .regular
            strip?.view.isHidden = !now
            guard now != roomy else { return }
            roomy = now
            let bar = now ? UINavigationBarAppearance() : nil
            bar?.configureWithTransparentBackground()
            (navigationItem.standardAppearance, navigationItem.scrollEdgeAppearance, navigationItem.titleView) = (bar, bar, now ? name : nil)
            for s in view.subviews.compactMap({ $0 as? UIScrollView }) { s.topEdgeEffect.isHidden = now }
            named()
        }

        private func jump(to i: Int) {
            guard let p = page, p.index != i else { return }
            setViewControllers([Page(self, i, files[i])], direction: i > p.index ? .forward : .reverse, animated: false)
            named()
        }

        @objc private func keyed(_ k: UIKeyCommand) {
            guard let step = k.propertyList as? Int else { return }
            if step == 0 { return leave() }
            guard let i = page?.index, files.indices.contains(i + step) else { return }
            setViewControllers([Page(self, i + step, files[i + step])], direction: step > 0 ? .forward : .reverse, animated: !UIAccessibility.isReduceMotionEnabled)
            named()
        }

        private func named() {
            guard let p = page else { return }
            let when = p.entry.mtime > .distantPast ? p.entry.mtime.plain : nil
            (navigationItem.title, navigationItem.subtitle) = (p.entry.name, roomy ? nil : when)
            name.show(p.entry.name, when ?? "")
            at.index = p.index
        }

        func leave() { presentingViewController?.dismiss(animated: true, completion: ended) }

        private func share() {
            guard let p = page else { return }
            p.wait(true)
            Task {
                await model.run { m in
                    let u = try await Opened.fetch(m, self.device, p.entry) { n in Task { @MainActor in p.came(n) } }
                    self.show?.share([u], at: self.pad ? self.navigationItem.rightBarButtonItem : nil)
                }
                p.wait(false)
            }
        }

        func toggle(_ on: Bool? = nil) {
            bars = on ?? !bars
            UIView.animate(withDuration: 0.2) { [self] in
                navigationController?.setNavigationBarHidden(!bars, animated: true)
                strip?.view.alpha = bars ? 1 : 0
                setNeedsStatusBarAppearanceUpdate()
                setNeedsUpdateOfHomeIndicatorAutoHidden()
            }
        }

        // MARK: pages

        private func beside(_ c: UIViewController, _ step: Int) -> UIViewController? {
            guard let i = (c as? Page)?.index, files.indices.contains(i + step) else { return nil }
            return Page(self, i + step, files[i + step])
        }
        func pageViewController(_: UIPageViewController, viewControllerBefore c: UIViewController) -> UIViewController? { beside(c, -1) }
        func pageViewController(_: UIPageViewController, viewControllerAfter c: UIViewController) -> UIViewController? { beside(c, 1) }
        func pageViewController(_: UIPageViewController, didFinishAnimating _: Bool, previousViewControllers old: [UIViewController], transitionCompleted done: Bool) {
            guard done else { return }
            old.forEach { ($0 as? Page)?.left() }
            named()
        }

        // MARK: pulling it down

        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard g === pull, let p = page, !p.close else { return g !== pull }
            let v = pull.velocity(in: view)
            return v.y > 0 && v.y > abs(v.x) * 1.5
        }

        @objc private func pulled() {
            guard let v = page?.view, let nav = navigationController else { return }
            let d = max(pull.translation(in: view).y, 0), part = min(d / 400, 1)
            switch pull.state {
            case .changed:
                v.transform = CGAffineTransform(translationX: pull.translation(in: view).x / 2, y: d).scaledBy(x: 1 - part / 4, y: 1 - part / 4)
                (view.backgroundColor, nav.view.backgroundColor) = (.black.withAlphaComponent(1 - part), .clear)
            case .ended where d > 110 || pull.velocity(in: view).y > 900: leave()
            default: UIView.animate(withDuration: 0.25) { [self] in (v.transform, view.backgroundColor) = (.identity, .black) }
            }
        }
    }

    /// Which one is on screen.
    @MainActor @Observable private final class At { var index = 0 }

    private final class Name: UIView {
        private let glass = UIVisualEffectView(effect: UIGlassEffect()), title = UILabel(), when = UILabel()
        init() {
            super.init(frame: .zero)
            (title.font, when.font) = (.preferredFont(forTextStyle: .headline), .preferredFont(forTextStyle: .caption1))
            title.lineBreakMode = .byTruncatingMiddle
            let s = UIStackView(arrangedSubviews: [title, when])
            (s.axis, s.alignment) = (.vertical, .center)
            for l in [title, when] { l.textColor = .label }
            glass.cornerConfiguration = .capsule()
            glass.contentView.addSubview(s)
            addSubview(glass)
            for v in [glass, s] { v.translatesAutoresizingMaskIntoConstraints = false }
            NSLayoutConstraint.activate([
                glass.topAnchor.constraint(equalTo: topAnchor), glass.bottomAnchor.constraint(equalTo: bottomAnchor), glass.leadingAnchor.constraint(equalTo: leadingAnchor), glass.trailingAnchor.constraint(equalTo: trailingAnchor),
                s.topAnchor.constraint(equalTo: glass.contentView.topAnchor, constant: 4), s.bottomAnchor.constraint(equalTo: glass.contentView.bottomAnchor, constant: -4),
                s.leadingAnchor.constraint(equalTo: glass.contentView.leadingAnchor, constant: 18), s.trailingAnchor.constraint(equalTo: glass.contentView.trailingAnchor, constant: -18),
            ])
        }
        @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }
        func show(_ a: String, _ b: String) {
            (title.text, when.text, when.isHidden) = (a, b, b.isEmpty)
            invalidateIntrinsicContentSize()
        }
    }

    /// The small pictures at the foot. A tap goes to one.
    private struct Strip: View {
        let files: [Entry]
        let device: String
        let model: Model
        let at: At
        let go: (Int) -> Void
        private let side = 44.0

        var body: some View {
            ScrollViewReader { s in
                ScrollView(.horizontal) {
                    LazyHStack(spacing: 4) {
                        ForEach(files.indices, id: \.self) { i in
                            Button { go(i) } label: {
                                Picture(device: device, entry: files[i], large: true, radius: 6).frame(width: side, height: side)
                                    .overlay { if i == at.index { RoundedRectangle(cornerRadius: 6).strokeBorder(.white, lineWidth: 3) } }
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel(files[i].name)
                            .accessibilityAddTraits(i == at.index ? .isSelected : [])
                            .id(i)
                        }
                    }
                    .padding(6)
                }
                .scrollIndicators(.hidden)
                .onChange(of: at.index, initial: true) { s.scrollTo(at.index, anchor: .center) }
            }
            .frame(idealWidth: min(Double(files.count) * (side + 4) + 8, 900), maxWidth: min(Double(files.count) * (side + 4) + 8, 900))
            .frame(height: side + 12)
            .clipShape(.rect(cornerRadius: 14))
            .glassEffect(.regular, in: .rect(cornerRadius: 14))
            .environment(\.model, model)
            .environment(\.colorScheme, .dark)
        }
    }

    /// One photo, or the picture of a film with a button to play it.
    @MainActor private final class Page: UIViewController, UIScrollViewDelegate {
        let index: Int
        let entry: Entry
        private unowned let album: Album
        private let scroll = UIScrollView(), image = UIImageView(), turning = UIActivityIndicatorView(style: .large)
        private var say: UIHostingController<Notice>?
        private var work: Task<Void, Never>?
        private var whole: Task<Void, Never>?
        /// How many points the picture on screen has on its long side, and whether it is the file itself.
        private var side = 0.0, done = false

        /// Whether someone went close, so that a finger moves the picture.
        var close: Bool { scroll.zoomScale > scroll.minimumZoomScale * 1.01 }
        private var film: Bool { Film.plays(entry) }

        init(_ a: Album, _ i: Int, _ e: Entry) {
            (album, index, entry) = (a, i, e)
            super.init(nibName: nil, bundle: nil)
        }
        @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }

        override func viewDidLoad() {
            super.viewDidLoad()
            scroll.delegate = self
            (scroll.showsVerticalScrollIndicator, scroll.showsHorizontalScrollIndicator, scroll.contentInsetAdjustmentBehavior, scroll.decelerationRate) = (false, false, .never, .fast)
            image.preferredImageDynamicRange = .high
            (image.contentMode, image.isAccessibilityElement, image.accessibilityLabel, image.accessibilityTraits) = (.scaleAspectFit, true, entry.name, .image)
            turning.color = .white
            for v in [scroll, turning] as [UIView] {
                v.frame = view.bounds
                v.autoresizingMask = [.flexibleWidth, .flexibleHeight]
                view.addSubview(v)
            }
            scroll.addSubview(image)
            let one = UITapGestureRecognizer(target: self, action: #selector(tapped)), two = UITapGestureRecognizer(target: self, action: #selector(twice))
            two.numberOfTapsRequired = 2
            one.require(toFail: two)
            scroll.addGestureRecognizer(one)
            scroll.addGestureRecognizer(two)
            if film {
                var c = UIButton.Configuration.glass()
                (c.image, c.preferredSymbolConfigurationForImage, c.contentInsets) = (UIImage(systemName: "play.fill"), .init(pointSize: 30), .init(top: 18, leading: 20, bottom: 18, trailing: 16))
                let b = UIButton(configuration: c, primaryAction: UIAction { [weak self] _ in self?.play() })
                b.accessibilityLabel = "Play"
                b.translatesAutoresizingMaskIntoConstraints = false
                view.addSubview(b)
                NSLayoutConstraint.activate([b.centerXAnchor.constraint(equalTo: view.centerXAnchor), b.centerYAnchor.constraint(equalTo: view.centerYAnchor)])
            }
        }

        override func viewWillAppear(_ a: Bool) {
            super.viewWillAppear(a)
            if work == nil { work = Task { [weak self] in await self?.load() } }
        }
        override func viewDidAppear(_ a: Bool) {
            super.viewDidAppear(a)
            if !film, side > 0, !done, Net.free { sharpen() }
        }
        override func viewDidDisappear(_ a: Bool) {
            super.viewDidDisappear(a)
            guard presentedViewController == nil, album.presentedViewController == nil else { return }
            for t in [work, whole] { t?.cancel() }
            (work, whole) = (nil, nil)
        }

        /// Someone went on to another one.
        func left() { scroll.setZoomScale(scroll.minimumZoomScale, animated: false) }

        private func play() { album.show?.film(album.model, album.device, entry) }

        // MARK: the picture

        private func load() async {
            let calls = album.model.calls, d = album.device
            if image.image == nil, let s = try? await Pictures.shared.data(calls, d, entry), let i = UIImage(data: s), side == 0 { put(i) }
            if image.image == nil { turning.startAnimating() }
            defer { turning.stopAnimating() }
            if film { return await poster() }
            // what is small, moves or is here already comes as it is
            if Opened.here(d, entry) != nil || entry.size < 700 << 10 || Kinds.moving.contains(entry.ext) && entry.size < 30 << 20 {
                if await original() { return }
            }
            var away: String?
            if side < Double(Shot.screen) / 2 {
                do { if let b = try await calls.picture(d, entry, .screen), let i = await Self.read(b, Shot.screen) { put(i) } } catch { away = error.localizedDescription }
            }
            guard !Task.isCancelled else { return }
            // an older device made none of that size
            if side < 1000, away == nil, await original() { return }
            if side > 0 {
                if view.window != nil, !done, Net.free { sharpen() }
                return
            }
            if !Task.isCancelled { tell(away ?? "This picture can’t be shown. The file may be damaged.") }
        }

        private func poster() async {
            guard Kinds.small(entry), let b = try? await album.model.calls.picture(album.device, entry, .screen), let i = await Self.read(b, Shot.screen) else {
                if side == 0 { put(UIImage(systemName: entry.symbol, withConfiguration: UIImage.SymbolConfiguration(pointSize: 90))!.withTintColor(.gray, renderingMode: .alwaysOriginal), own: false) }
                return
            }
            put(i)
        }

        @concurrent nonisolated private static func read(_ d: Data, _ most: Int = Shot.most) async -> UIImage? { Shot.read(d, most: most) }
        @concurrent nonisolated private static func open(_ u: URL, moving: Bool) async -> UIImage? {
            guard let d = try? Data(contentsOf: u, options: .mappedIfSafe) else { return nil }
            return (moving ? Shot.moving(d) : nil) ?? Shot.read(d)
        }

        /// The file itself. False when the system can't read it.
        private func original() async -> Bool {
            guard let u = try? await Opened.fetch(album.model.calls, album.device, entry), let i = await Self.open(u, moving: Kinds.moving.contains(entry.ext)), !Task.isCancelled else { return false }
            done = true
            put(i)
            return true
        }

        private func sharpen() {
            guard whole == nil, !done, entry.size < 300 << 20 else { return }
            whole = Task { [weak self] in
                guard let self else { return }
                if await original() || Task.isCancelled { return }
                // a camera the system doesn't know: the device can still make it large
                if close, let b = try? await album.model.calls.picture(album.device, entry, .whole), let i = await Self.read(b), !Task.isCancelled {
                    done = true
                    put(i)
                }
                whole = nil
            }
        }

        /// Shows i in place of what is there, without moving it.
        private func put(_ i: UIImage, own: Bool = true) {
            let had = image.image?.size, near = had == nil ? 1 : scroll.zoomScale / scroll.minimumZoomScale, at = scroll.contentOffset
            guard own || had == nil else { return }
            side = own ? max(i.size.width * i.scale, i.size.height * i.scale) : 0
            image.image = i
            fit()
            guard near > 1.01 else { return }
            scroll.zoomScale = scroll.minimumZoomScale * near
            scroll.contentOffset = at
        }

        override func viewDidLayoutSubviews() {
            super.viewDidLayoutSubviews()
            (scroll.topEdgeEffect.isHidden, scroll.bottomEdgeEffect.isHidden) = (album.roomy, album.roomy)
            if laid != view.bounds.size { fit() }
        }
        private var laid = CGSize.zero

        private func fit() {
            guard let i = image.image, view.bounds.width > 0 else { return }
            laid = view.bounds.size
            let k = min(laid.width / i.size.width, laid.height / i.size.height)
            // its size on screen is the picture's own size here, so that sharper ones change nothing
            (scroll.minimumZoomScale, scroll.maximumZoomScale) = (1, 1)
            scroll.zoomScale = 1
            image.frame = CGRect(x: 0, y: 0, width: i.size.width * k, height: i.size.height * k)
            if film, side == 0 { image.frame.size = i.size }
            scroll.contentSize = image.frame.size
            let real = max(entry.size > 0 ? 6 : 3, max(laid.width / image.frame.width, laid.height / image.frame.height))
            scroll.maximumZoomScale = film ? 1 : min(real, 40)
            center()
        }

        private func center() {
            let f = image.frame.size, b = scroll.bounds.size
            scroll.contentInset = UIEdgeInsets(top: max((b.height - f.height) / 2, 0), left: max((b.width - f.width) / 2, 0), bottom: 0, right: 0)
        }

        func viewForZooming(in _: UIScrollView) -> UIView? { film ? nil : image }
        func scrollViewDidZoom(_: UIScrollView) { center() }
        func scrollViewDidEndZooming(_: UIScrollView, with _: UIView?, atScale s: CGFloat) {
            if s > 1.3 { sharpen() }
            if s > 1.01, album.bars { album.toggle(false) }
        }

        @objc private func tapped() { album.toggle() }
        @objc private func twice(_ g: UITapGestureRecognizer) {
            guard !film, side > 0 else { return }
            let still = UIAccessibility.isReduceMotionEnabled
            if close { return scroll.setZoomScale(1, animated: !still) }
            // as far as fills the screen, and never less than makes a difference
            let k = min(max(laid.width / image.frame.width, laid.height / image.frame.height, 2.5), scroll.maximumZoomScale), p = g.location(in: image)
            scroll.zoom(to: CGRect(x: p.x - laid.width / k / 2, y: p.y - laid.height / k / 2, width: laid.width / k, height: laid.height / k), animated: !still)
            sharpen()
        }

        #if DEBUG
            var now: String? { say.map { "says: " + $0.rootView.words } ?? (side == 0 ? nil : done ? "photo, the file, \(Int(side))" : side > 1000 ? "photo, \(Int(side))" : "early photo \(Int(side))") }
        #endif

        // MARK: words

        func wait(_ on: Bool) { on ? turning.startAnimating() : turning.stopAnimating() }
        func came(_ n: Int64) { turning.accessibilityValue = "\(n.bytes) of \(entry.size.bytes)" }

        private func tell(_ words: String) {
            guard say == nil else { return }
            let h = UIHostingController(rootView: Notice(entry: entry, words: words) { [weak self] in
                guard let self else { return }
                turning.startAnimating()
                Task {
                    await self.album.model.run { m in self.album.show?.share([try await Opened.fetch(m, self.album.device, self.entry)]) }
                    self.turning.stopAnimating()
                }
            })
            say = h
            h.view.backgroundColor = .clear
            addChild(h)
            h.view.frame = view.bounds
            h.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
            view.insertSubview(h.view, belowSubview: turning)
            h.didMove(toParent: self)
        }
    }

    private struct Notice: View {
        let entry: Entry
        let words: String
        let open: () -> Void
        var body: some View {
            VStack(spacing: 14) {
                Image(systemName: entry.symbol).font(.system(size: 64)).foregroundStyle(.secondary).accessibilityHidden(true)
                Text(words).multilineTextAlignment(.center)
                Button("Open With…", action: open).buttonStyle(.glass)
            }
            .padding(32)
            .environment(\.colorScheme, .dark)
        }
    }

    enum Net {
        private static let watch: NWPathMonitor = {
            let m = NWPathMonitor()
            m.start(queue: DispatchQueue(label: "com.netspline.path"))
            return m
        }()
        /// Whether fetching more than one needs costs nobody anything.
        static var free: Bool { let p = watch.currentPath; return p.status == .satisfied && !p.isExpensive && !p.isConstrained && !ProcessInfo.processInfo.isLowPowerModeEnabled }
    }
#endif
