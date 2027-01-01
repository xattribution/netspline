#if os(iOS)
    import AVKit
    import NetsplineKit
    import QuickLook
    import SwiftUI
    import UIKit.UIGestureRecognizerSubclass

    /// What the system itself shows over the window: Quick Look, its player and its share sheet.
    @MainActor final class Show: NSObject, QLPreviewControllerDataSource, QLPreviewControllerDelegate, @preconcurrency AVPlayerViewControllerDelegate {
        fileprivate weak var under: UIViewController?
        private var model: Model?
        private var device = ""
        private var files: [Entry] = []
        private var watch: NSKeyValueObservation?
        private var coming: [Int: Task<Void, Never>] = [:]
        /// Asked for before they were here. Quick Look keeps what it got then until it is told.
        private var early: Set<Int> = []
        /// What stands for each file, once it is here.
        private var urls: [Int: URL] = [:]
        private(set) var film: Film?
        private var playing: Task<Void, Never>?

        /// Its view leaves the window while something covers it.
        private weak var window: UIWindow?
        private var root: UIViewController? {
            if let w = under?.view.window { window = w }
            return window?.rootViewController
        }

        private var top: UIViewController? {
            var v = root
            while let p = v?.presentedViewController, !p.isBeingDismissed { v = p }
            return v
        }

        /// Whether nothing covers the window.
        var free: Bool { root?.presentedViewController.map { $0 is UISearchController } ?? true }

        /// What it shows over the window.
        private weak var shown: UIViewController?
        private func put(_ c: UIViewController) {
            shown = c
            top?.present(c, animated: true)
        }

        /// Takes it away, as after signing out in another window.
        func close() {
            over()
            end()
            shown?.presentingViewController?.dismiss(animated: false)
        }

        fileprivate static let pad = UIDevice.current.userInterfaceIdiom == .pad
        /// Where the window was touched last, and where that was when something to share was asked for.
        private var touched: CGPoint?
        private var from: CGPoint?
        func mark() { from = touched }
        /// What is touched in a menu doesn't count: of a file with a menu it is the file.
        fileprivate func touch(_ t: UITouch) { if let v = t.view, let top, v.isDescendant(of: top.view) { touched = t.location(in: nil) } }

        /// Sometimes the system finds no room beside the places in the bar when the app starts, and
        /// puts the buttons of each page in a line below them. It looks again when the bar comes anew.
        func settleBar() {
            guard Self.pad, let root, root.traitCollection.horizontalSizeClass == .regular else { return }
            var all = [root]
            while let c = all.popLast() {
                if let t = c as? UITabBarController, t.sidebar.isHidden {
                    for hidden in [true, false] {
                        t.setTabBarHidden(hidden, animated: false)
                        t.view.layoutIfNeeded()
                    }
                }
                all += c.children
            }
        }

        // MARK: photos

        func album(_ model: Model, _ device: String, _ files: [Entry], _ first: Entry) {
            let n = UINavigationController()
            let a = Album(model, device, files, first, self) { }
            n.viewControllers = [a]
            n.overrideUserInterfaceStyle = .dark
            n.modalPresentationStyle = .overFullScreen // what is behind it shows while it is pulled down
            n.modalTransitionStyle = .crossDissolve
            n.modalPresentationCapturesStatusBarAppearance = true
            put(n)
        }

        // MARK: Quick Look

        /// Whether the system has something that shows it.
        static func can(_ u: URL) -> Bool { QLPreviewController.canPreview(u as NSURL) }

        /// The first file is here already, as `shown`; the ones beside it are fetched while one looks.
        func look(_ model: Model, _ device: String, _ files: [Entry], _ first: Entry, _ shown: URL) {
            end()
            (self.model, self.device, self.files) = (model, device, files)
            let c = QLPreviewController(), at = files.firstIndex(of: first) ?? 0
            urls = [at: shown]
            (c.dataSource, c.delegate) = (self, self)
            c.currentPreviewItemIndex = at
            watch = c.observe(\.currentPreviewItemIndex, options: [.initial, .new]) { [weak self] c, _ in
                Task { @MainActor in self?.around(c) }
            }
            // by itself it opens a picture without its bars, and nobody sees how to leave
            let n = Keyed(rootViewController: c)
            n.leave = { [weak self, weak n] in n?.dismiss(animated: true) { self?.end() } }
            n.modalPresentationStyle = .fullScreen
            if Self.pad { // a page is white in the dark too, and what is in the bar is white then
                let bar = UINavigationBarAppearance()
                bar.configureWithOpaqueBackground()
                (c.navigationItem.standardAppearance, c.navigationItem.scrollEdgeAppearance) = (bar, bar)
            }
            c.navigationItem.leftBarButtonItem = UIBarButtonItem(systemItem: .close, primaryAction: UIAction { [weak self, weak n] _ in n?.dismiss(animated: true) { self?.end() } })
            put(n)
        }

        private func around(_ c: QLPreviewController) {
            let i = c.currentPreviewItemIndex
            guard files.indices.contains(i) else { return } // it has none before it is on screen
            if early.contains(i), urls[i] != nil { again(c, i) }
            let most: Int64 = Net.free ? 40 << 20 : 2 << 20
            for n in [i, i + 1, i - 1] where files.indices.contains(n) && urls[n] == nil && coming[n] == nil && (n == i || files[n].size < most) {
                let e = files[n], d = device
                coming[n] = Task { [weak self, weak c] in
                    guard let calls = self?.model?.calls else { return }
                    let u = try? await Shown.file(calls, d, e)
                    guard !Task.isCancelled, let self else { return }
                    (urls[n], coming[n]) = (u, nil)
                    if let c, u != nil, c.currentPreviewItemIndex == n { again(c, n) }
                }
            }
        }

        private func again(_ c: QLPreviewController, _ i: Int) {
            // while it is still turning the page it doesn't listen
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.45) { [weak self] in
                guard c.currentPreviewItemIndex == i, self?.early.remove(i) != nil else { return }
                c.refreshCurrentPreviewItem()
            }
        }

        func numberOfPreviewItems(in _: QLPreviewController) -> Int { files.count }
        func previewController(_: QLPreviewController, previewItemAt i: Int) -> any QLPreviewItem {
            if urls[i] == nil { early.insert(i) }
            return Item(urls[i] ?? Shown.place(device, files[i]), files[i].name)
        }
        func previewController(_: QLPreviewController, editingModeFor _: any QLPreviewItem) -> QLPreviewItemEditingMode { .disabled }
        func previewControllerDidDismiss(_: QLPreviewController) { end() }

        private func end() {
            coming.values.forEach { $0.cancel() }
            (watch, coming, early, urls) = (nil, [:], [], [:])
        }

        /// Not the main thread's: Quick Look reads the address on another one.
        nonisolated private final class Item: NSObject, QLPreviewItem, Sendable {
            let previewItemURL: URL?
            let previewItemTitle: String?
            init(_ u: URL, _ t: String) { (previewItemURL, previewItemTitle) = (u, t) }
        }

        // MARK: films and music, while they come

        func film(_ model: Model, _ device: String, _ e: Entry, among: [Entry] = []) {
            let f = Film(model.calls, device, e), c = AVPlayerViewController()
            film = f
            (c.player, c.delegate) = (f.player, self)
            c.allowsPictureInPicturePlayback = true
            c.canStartPictureInPictureAutomaticallyFromInline = true
            try? AVAudioSession.sharedInstance().setCategory(.playback)
            put(c)
            playing?.cancel()
            playing = Task { [weak self, weak c] in
                do {
                    try await f.load(here: Opened.here(device, e), beside: among, from: Stopped.at(device, e))
                    guard !Task.isCancelled else { return f.stop() }
                    f.player.play()
                    if Kinds.sound(e), let c, let d = try? await model.calls.picture(device, e, .screen), let i = UIImage(data: d) { Self.over(c, Image(uiImage: i).resizable().scaledToFit()) } else if let s = f.silent, let c {
                        Self.over(c, Text("The sound is in \(s), which can’t be played here.").font(.callout).padding(.horizontal, 14).padding(.vertical, 8).background(.black.opacity(0.6), in: .capsule).foregroundStyle(.white).frame(maxHeight: .infinity, alignment: .top).padding(.top, 90))
                        try? await Task.sleep(for: .seconds(6))
                        c.contentOverlayView?.subviews.forEach { $0.removeFromSuperview() }
                    }
                } catch {
                    guard !Task.isCancelled, let self, let c else { return }
                    await hand(model, device, e, error, c)
                }
            }
        }

        /// What can't be played here is fetched for another app, with a way to stop.
        private func hand(_ model: Model, _ device: String, _ e: Entry, _ why: any Error, _ c: AVPlayerViewController) async {
            let away = why is NetsplineError || (why as? Film.No)?.final == true, p = Coming(why.localizedDescription + (away ? "" : " It’s being fetched for another app."), e.size)
            c.showsPlaybackControls = false
            Self.over(c, ComingView(coming: p, fetch: !away) { [weak self, weak c] in
                self?.playing?.cancel()
                c?.presentingViewController?.dismiss(animated: true)
            })
            guard !away else { return }
            do {
                let u = try await Opened.fetch(model.calls, device, e) { n in Task { @MainActor in p.done = n } }
                guard !Task.isCancelled else { return }
                c.presentingViewController?.dismiss(animated: true) { [weak self] in self?.share([u]) }
            } catch { p.words = error.localizedDescription }
        }

        @Observable fileprivate final class Coming {
            var words: String
            var done: Int64 = 0
            let size: Int64
            init(_ w: String, _ n: Int64) { (words, size) = (w, n) }
        }

        fileprivate struct ComingView: View {
            let coming: Coming
            let fetch: Bool
            let stop: () -> Void
            var body: some View {
                VStack(spacing: 18) {
                    Text(coming.words).multilineTextAlignment(.center)
                    if fetch { ProgressView(value: Double(min(coming.done, coming.size)), total: Double(max(coming.size, 1))).frame(maxWidth: 260).tint(.white) }
                    Button(fetch ? "Stop" : "Close", action: stop).buttonStyle(.glass)
                }
                .padding(32)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(.black)
                .environment(\.colorScheme, .dark)
            }
        }

        private static func over(_ c: AVPlayerViewController, _ v: some View) {
            guard let o = c.contentOverlayView else { return }
            o.subviews.forEach { $0.removeFromSuperview() }
            let h = UIHostingController(rootView: v)
            h.view.backgroundColor = .clear
            c.addChild(h)
            h.view.frame = o.bounds
            h.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
            o.addSubview(h.view)
            h.didMove(toParent: c)
        }

        // the film ends with its screen, unless it goes on in a small window
        private var floating = false
        func playerViewControllerWillStartPictureInPicture(_: AVPlayerViewController) { floating = true }
        func playerViewControllerDidStopPictureInPicture(_ c: AVPlayerViewController) {
            floating = false
            if c.presentingViewController == nil { over() }
        }
        func playerViewController(_ c: AVPlayerViewController, restoreUserInterfaceForPictureInPictureStopWithCompletionHandler done: @escaping (Bool) -> Void) {
            guard c.presentingViewController == nil, let top else { return done(true) }
            top.present(c, animated: true) { done(true) }
        }
        func playerViewController(_ c: AVPlayerViewController, willEndFullScreenPresentationWithAnimationCoordinator t: any UIViewControllerTransitionCoordinator) {
            t.animate(alongsideTransition: nil) { [weak self] x in if !x.isCancelled, self?.floating == false { self?.over() } }
        }
        private func over() {
            playing?.cancel()
            film?.stop()
            (film, playing) = (nil, nil)
        }

        #if DEBUG
            /// What is on screen, for See.
            var now: String? {
                guard let n = top as? UINavigationController else { return nil }
                if let a = n.viewControllers.first as? Album { return a.now }
                guard let c = n.viewControllers.first as? QLPreviewController, !urls.isEmpty else { return nil }
                return "quick look: \(urls[c.currentPreviewItemIndex]?.lastPathComponent ?? "nothing")"
            }
            func closeAll() async {
                over()
                end()
                guard let root, root.presentedViewController != nil else { return }
                await withCheckedContinuation { c in root.dismiss(animated: false) { c.resume() } }
                try? await Task.sleep(for: .milliseconds(300))
            }
        #endif

        // MARK: sharing

        func share(_ urls: [URL], at item: (any UIPopoverPresentationControllerSourceItem)? = nil) {
            guard let top else { return }
            #if DEBUG
                if let f = See.handed { return f(urls.first, "another app") }
            #endif
            let c = UIActivityViewController(activityItems: urls, applicationActivities: nil)
            if let p = c.popoverPresentationController { // an iPad wants to know from where
                if let item { p.sourceItem = item } else if let from, let window {
                    (p.sourceView, p.sourceRect) = (top.view, CGRect(origin: top.view.convert(from, from: window), size: .zero).insetBy(dx: -12, dy: -12))
                } else { (p.sourceView, p.sourceRect, p.permittedArrowDirections) = (top.view, CGRect(x: top.view.bounds.midX, y: top.view.bounds.midY, width: 1, height: 1), []) }
            }
            top.present(c, animated: true)
        }
    }

    /// Escape and Space close what Space has opened.
    private final class Keyed: UINavigationController {
        var leave: () -> Void = {}
        override var keyCommands: [UIKeyCommand]? {
            [UIKeyCommand.inputEscape, " "].map { k in
                let c = UIKeyCommand(input: k, modifierFlags: [], action: #selector(left))
                c.wantsPriorityOverSystemBehavior = true
                return c
            }
        }
        @objc private func left() { leave() }
    }

    /// Tells Show where its window is touched, and takes nothing from anyone.
    private final class Watch: UIView {
        private weak var show: Show?
        private lazy var touch = Touch(show)
        init(_ s: Show) {
            show = s
            super.init(frame: .zero)
        }
        @available(*, unavailable) required init?(coder _: NSCoder) { fatalError() }
        override func willMove(toWindow w: UIWindow?) {
            super.willMove(toWindow: w)
            guard let w, touch.view !== w else { return } // it stays while something covers the view
            touch.view?.removeGestureRecognizer(touch)
            w.addGestureRecognizer(touch)
        }

        private final class Touch: UIGestureRecognizer {
            private weak var show: Show?
            init(_ s: Show?) {
                show = s
                super.init(target: nil, action: nil)
                (cancelsTouchesInView, delaysTouchesEnded) = (false, false)
            }
            override func touchesBegan(_ touches: Set<UITouch>, with _: UIEvent) {
                if let t = touches.first { show?.touch(t) }
                state = .failed
            }
        }
    }

    /// Lets Show find the window it belongs to.
    struct Anchor: UIViewControllerRepresentable {
        let show: Show
        func makeUIViewController(context _: Context) -> UIViewController {
            let c = UIViewController()
            if Show.pad { c.view = Watch(show) }
            c.view.isUserInteractionEnabled = false
            show.under = c
            return c
        }
        func updateUIViewController(_: UIViewController, context _: Context) {}
    }
#endif
