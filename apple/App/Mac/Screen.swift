#if os(macOS)
    import AVKit
    import NetsplineKit
    import SwiftUI

    /// The window for films and sounds of other devices, which play while they come.
    @MainActor final class Screen: NSObject, NSWindowDelegate {
        private(set) var window: NSWindow?
        private(set) var film: Film?
        private var view: Seen?
        private var work: Task<Void, Never>?
        private(set) var what = ""
        /// Opened with Space, like Quick Look: Space closes it, and up and down move in the list.
        private(set) var asLook = false
        private weak var under: NSWindow?
        /// It can't be played here.
        var failed: ((any Error) -> Void)?

        var on: Bool { window?.isVisible == true }

        func show(_ model: Model, _ device: String, _ e: Entry, look: Bool, failed: @escaping (any Error) -> Void) {
            let id = device + "/" + e.path
            if on, what == id { return window!.makeKeyAndOrderFront(nil) }
            end()
            if !on { under = NSApp.mainWindow }
            (what, asLook, self.failed) = (id, look, failed)
            let w = window ?? make()
            window = w
            w.title = e.name
            let f = Film(model.calls, device, e), v = Seen()
            (film, view) = (f, v)
            (v.player, v.controlsStyle, v.allowsPictureInPicturePlayback, v.showsFullScreenToggleButton, v.owner) = (f.player, .floating, true, true, self)
            v.videoFrameAnalysisTypes = []
            v.appearance = NSAppearance(named: .darkAqua)
            w.contentView = v
            w.makeKeyAndOrderFront(nil)
            w.makeFirstResponder(v)
            v.over(ProgressView().controlSize(.large))
            work = Task { [weak self, weak v] in
                do {
                    let around = Kinds.film(e) ? (try? await model.calls.list(device, (e.path as NSString).deletingLastPathComponent).entries) ?? [] : []
                    try await f.load(here: model.own(device, e.path) ?? Opened.here(device, e), beside: around, from: Stopped.at(device, e))
                    guard !Task.isCancelled, let self, let v else { return f.stop() }
                    v.over(nil as EmptyView?)
                    f.player.play()
                    if let s = f.player.currentItem?.presentationSize, s.width > 0 { fit(s) } else if let d = try? await model.calls.picture(device, e, .screen), let i = NSImage(data: d) { v.over(Image(nsImage: i).resizable().scaledToFit().padding(.bottom, 60)) }
                    if let s = f.silent {
                        v.over(Text("The sound is in \(s), which can’t be played here.").padding(.horizontal, 14).padding(.vertical, 8).background(.black.opacity(0.6), in: .capsule).frame(maxHeight: .infinity, alignment: .top).padding(.top, 44))
                        try? await Task.sleep(for: .seconds(6))
                        v.over(nil as EmptyView?)
                    }
                } catch {
                    guard !Task.isCancelled, let self else { return }
                    let f = self.failed
                    close()
                    f?(error)
                }
            }
        }

        private func make() -> NSWindow {
            let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 960, height: 540), styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView], backing: .buffered, defer: false)
            (w.isReleasedWhenClosed, w.titlebarAppearsTransparent, w.backgroundColor, w.delegate) = (false, true, .black, self)
            w.appearance = NSAppearance(named: .darkAqua)
            w.collectionBehavior = [.fullScreenPrimary]
            w.identifier = NSUserInterfaceItemIdentifier("film")
            w.minSize = NSSize(width: 320, height: 200)
            w.center()
            w.setFrameAutosaveName("film")
            return w
        }

        /// As large as the film, if the screen has room for it.
        private func fit(_ s: CGSize) {
            guard let w = window, !w.styleMask.contains(.fullScreen), let room = (w.screen ?? .main)?.visibleFrame else { return }
            let k = min(room.width * 0.8 / s.width, room.height * 0.8 / s.height, max(1, 480 / max(s.width, s.height)))
            let size = CGSize(width: s.width * k, height: s.height * k), at = CGPoint(x: w.frame.midX - size.width / 2, y: w.frame.midY - size.height / 2)
            w.contentAspectRatio = s
            var f = NSRect(origin: at, size: size)
            f.origin.x = min(max(f.minX, room.minX), room.maxX - f.width)
            f.origin.y = min(max(f.minY, room.minY), room.maxY - f.height)
            w.setFrame(f, display: true, animate: false)
        }

        func close() { window?.close() }

        private func end() {
            work?.cancel()
            film?.stop()
            view?.player = nil
            (work, film, view, what) = (nil, nil, nil, "")
        }

        func windowWillClose(_: Notification) {
            end()
            window?.contentView = nil
            window = nil
            under?.makeKeyAndOrderFront(nil)
        }

        /// The player, with the keys of Quick Look where it stands for that.
        fileprivate final class Seen: AVPlayerView {
            weak var owner: Screen?
            private var top: NSView?

            func over(_ v: (some View)?) {
                top?.removeFromSuperview()
                top = nil
                guard let v, let o = contentOverlayView else { return }
                let h = NSHostingView(rootView: v.frame(maxWidth: .infinity, maxHeight: .infinity).foregroundStyle(.white))
                h.frame = o.bounds
                h.autoresizingMask = [.width, .height]
                o.addSubview(h)
                top = h
            }

            override func keyDown(with e: NSEvent) {
                switch e.keyCode {
                case 53 where window?.styleMask.contains(.fullScreen) != true: owner?.close()
                case 49 where owner?.asLook == true: owner?.close()
                case 125 where owner?.asLook == true, 126 where owner?.asLook == true: owner?.under?.firstResponder?.keyDown(with: e)
                default: super.keyDown(with: e)
                }
            }
        }
    }
#endif
