#if os(macOS)
    import Quartz
#else
    import QuickLook
#endif
import AVKit
import NetsplineKit
import SwiftUI
import UniformTypeIdentifiers

/// The preview beside the list: what is chosen, and what is to know about it.
struct Beside: View {
    let picked: Picked
    #if os(iOS)
        /// Shows it over the whole window.
        let full: (Entry) -> Void
    #endif
    @Environment(\.model) private var model

    var body: some View {
        Group {
            if picked.entries.count == 1 { one(picked.device, picked.entries[0]).id(Shape(picked)) } else if picked.entries.count > 1 {
                Several(entries: picked.entries)
            } else if let f = picked.folder {
                if f.path.isEmpty { Whole(device: f.device) } else { one(f.device, Entry(path: f.path, dir: true, mtime: .distantPast), picked.weight).id(f) }
            } else { Color.clear }
        }
        // what is in it never says how small the window's part may get: with a name that wraps at
        // one width and not at another, the split view never came to an end and the app did
        .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
    }

    /// One that was written anew on its device is another one to show.
    private struct Shape: Hashable {
        let device: String, path: String, mtime: Date, size: Int64
        init(_ p: Picked) { (device, path, mtime, size) = (p.device, p.entries[0].path, p.entries[0].mtime, p.entries[0].size) }
    }

    private func one(_ d: String, _ e: Entry, _ weight: Int64 = 0) -> some View {
        #if os(iOS)
            One(device: d, entry: e, weight: weight, full: full)
        #else
            One(device: d, entry: e, weight: weight)
        #endif
    }
}

#if os(macOS)
    extension View {
        /// Where there are files to look at. The last button of the toolbar shows and hides it.
        /// Each such place has its own: one for the window doesn't open when one goes from a
        /// place without files to one with them.
        func beside() -> some View { modifier(WithBeside()) }
    }

    private struct WithBeside: ViewModifier {
        @AppStorage("beside") private var on = true
        @Environment(\.desk) private var desk
        func body(content: Content) -> some View {
            content.inspector(isPresented: $on) {
                Beside(picked: desk.picked).inspectorColumnWidth(min: 220, ideal: 290, max: 520)
                    .toolbar {
                        Spacer()
                        Button("Preview", systemImage: "sidebar.trailing") { on.toggle() }
                    }
            }
        }
    }
#endif

/// All the folders of a device.
private struct Whole: View {
    let device: String
    @Environment(\.model) private var model
    var body: some View {
        if let d = model.device(device) {
            VStack(spacing: 8) {
                Image(systemName: d.symbol).font(.system(size: 44)).foregroundStyle(.secondary)
                Text(d.name).font(.headline)
                Text(model.standing(d)).foregroundStyle(.secondary)
                if let f = d.free, let t = d.total { Text("\(f.bytes) free of \(t.bytes)").foregroundStyle(.secondary) }
            }
            .multilineTextAlignment(.center)
            .padding(16)
        }
    }
}

private struct Several: View {
    let entries: [Entry]
    var body: some View {
        let files = entries.filter { !$0.dir }
        VStack(spacing: 8) {
            Image(systemName: "document.on.document").font(.system(size: 44)).foregroundStyle(.secondary)
            Text("\(entries.count) items").font(.headline)
            if !files.isEmpty { Text(files.reduce(0) { $0 + $1.size }.bytes).foregroundStyle(.secondary) }
        }
    }
}

private struct One: View {
    let device: String
    let entry: Entry
    /// Another one when what the folder holds has to be added up again.
    let weight: Int64
    #if os(iOS)
        let full: (Entry) -> Void
    #endif
    @Environment(\.model) private var model
    @State private var file: URL?
    @State private var image: Image?
    @State private var film: Film?
    #if os(iOS)
        @State private var cover: UIImage?
    #endif
    @State private var holds: (items: Int64, bytes: Int64)?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Group {
                if let image {
                    image.resizable().scaledToFit().clipShape(.rect(cornerRadius: 10))
                    #if os(iOS)
                        .onTapGesture { full(entry) }
                        .accessibilityHidden(true) // the button does that, and the name follows
                    #endif
                } else if let film {
                    #if os(iOS)
                        Player(player: film.player, cover: cover).aspectRatio(16 / 9, contentMode: .fit).clipShape(.rect(cornerRadius: 10))
                    #else
                        Player(player: film.player).clipShape(.rect(cornerRadius: 10))
                    #endif
                } else if let file { Preview(url: file).clipShape(.rect(cornerRadius: 10)) } else {
                    Picture(device: device, entry: entry, large: true).aspectRatio(4 / 3, contentMode: .fit)
                }
            }
            .frame(maxWidth: .infinity)
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(entry.name).font(.headline).lineLimit(3).truncationMode(.middle).textSelection(.enabled)
                    Text(entry.dir ? holds.map { count(Int($0.items), "item") + ", " + $0.bytes.bytes } ?? " " : "\(entry.word), \(entry.size.bytes)").foregroundStyle(.secondary)
                    if entry.mtime > .distantPast { Text("Changed \(entry.mtime.plain)").foregroundStyle(.secondary) }
                }
                .font(.callout)
                #if os(iOS)
                    Spacer(minLength: 0)
                    if !entry.dir {
                        Button("Full Screen", systemImage: "arrow.up.left.and.arrow.down.right") {
                            film?.player.pause()
                            full(entry)
                        }
                        .labelStyle(.iconOnly).buttonStyle(.glass).buttonBorderShape(.circle)
                    }
                #endif
            }
            .fixedSize(horizontal: false, vertical: true)
            if file == nil || image != nil { Spacer(minLength: 0) }
        }
        .padding(16)
        .task(id: weight) {
            if entry.dir { return holds = try? await model.calls.holds(device, entry.path) }
            try? await Task.sleep(for: .milliseconds(200)) // not for everything one passes with the arrow keys
            guard !Task.isCancelled else { return }
            #if os(macOS)
                let own = Shown.calls(entry) ? nil : model.own(device, entry.path), plays = own == nil || !Film.own.contains(entry.ext)
            #else
                let own = Opened.here(device, entry), plays = true
            #endif
            if Film.plays(entry), plays {
                #if os(iOS)
                    if Kinds.sound(entry), let d = try? await Pictures.shared.data(model.calls, device, entry) { cover = UIImage(data: d) }
                #endif
                let f = Film(model.calls, device, entry)
                do { try await f.load(here: own) } catch { return f.stop() } // its picture stays
                if Task.isCancelled { return f.stop() }
                return film = f
            }
            if Kinds.photo(entry), own == nil, entry.size > 400 << 10, !Kinds.moving.contains(entry.ext), let d = try? await model.calls.picture(device, entry, .screen), let i = Self.read(d) { return image = i }
            #if os(macOS)
                if let own { file = own }
            #endif
            if file == nil, entry.size < 60 << 20 { file = try? await shown() }
            if Kinds.photo(entry), let file { image = await Self.small(file) }
        }
        .onDisappear { film?.stop() }
    }

    /// What stands for it, where the system has something that shows that.
    private func shown() async throws -> URL? {
        let u = try await Shown.file(model.calls, device, entry)
        #if os(iOS)
            if let u, !Show.can(u) { return nil }
        #endif
        return u
    }

    /// The picture, unless it is hardly larger than the small one.
    private static func read(_ d: Data) -> Image? {
        #if os(macOS)
            guard let i = NSImage(data: d), i.size.width > 400 || i.size.height > 400 else { return nil }
            return Image(nsImage: i)
        #else
            guard let i = UIImage(data: d), i.size.width > 400 || i.size.height > 400 else { return nil }
            return Image(uiImage: i)
        #endif
    }

    /// As large as it can get here, and turned as the camera was.
    @concurrent private static func small(_ u: URL) async -> Image? {
        let o = [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true, kCGImageSourceThumbnailMaxPixelSize: 1600] as CFDictionary
        guard let s = CGImageSourceCreateWithURL(u as CFURL, nil), CGImageSourceGetCount(s) == 1, let i = CGImageSourceCreateThumbnailAtIndex(s, 0, o) else { return nil } // more than one moves
        return Image(decorative: i, scale: 1)
    }
}

extension Entry {
    /// JPEG image, Folder, and so on, in the system's words.
    var word: String { dir ? "Folder" : (UTType(filenameExtension: ext)?.localizedDescription ?? (ext.isEmpty ? "Document" : ext.uppercased() + " file")).capped }
}

#if os(macOS)
    private struct Preview: NSViewRepresentable {
        let url: URL
        func makeNSView(context _: Context) -> QLPreviewView {
            let v = QLPreviewView(frame: .zero, style: .compact)!
            v.autostarts = false
            return v
        }
        func updateNSView(_ v: QLPreviewView, context _: Context) { if (v.previewItem as? NSURL) as URL? != url { v.previewItem = url as NSURL } }
        static func dismantleNSView(_ v: QLPreviewView, coordinator _: ()) { v.previewItem = nil } // close() ends the app when it hasn't begun to show anything yet
    }

    private struct Player: NSViewRepresentable {
        let player: AVPlayer
        func makeNSView(context _: Context) -> AVPlayerView {
            let v = AVPlayerView()
            (v.player, v.controlsStyle) = (player, .inline)
            return v
        }
        func updateNSView(_: AVPlayerView, context _: Context) {}
    }
#else
    /// The system's view of a document, which one can page through and select in.
    private struct Preview: UIViewControllerRepresentable {
        let url: URL
        final class Source: NSObject, QLPreviewControllerDataSource {
            var url: NSURL
            init(_ u: URL) { url = u as NSURL }
            func numberOfPreviewItems(in _: QLPreviewController) -> Int { 1 }
            func previewController(_: QLPreviewController, previewItemAt _: Int) -> any QLPreviewItem { url }
        }
        func makeCoordinator() -> Source { Source(url) }
        /// The system shows the page of a text document as large as on paper, also where only half
        /// of it has room. So it gets the width of a page, and what it shows is made smaller.
        final class Holder: UIViewController {
            private(set) var look = QLPreviewController()
            var page = 0.0
            /// How far down the window it was when it was made.
            private var top: Double?
            private var anew: Task<Void, Never>?
            override func viewDidLoad() {
                super.viewDidLoad()
                view.clipsToBounds = true
                add()
            }
            private func add() {
                addChild(look)
                view.addSubview(look.view)
                look.didMove(toParent: self)
            }
            /// The system blurs what scrolls below a bar, in a process of its own that doesn't notice
            /// when the bar is another one. After the iPad was turned the first lines stayed
            /// blurred, so what shows them is made again.
            private func settle() {
                guard view.window != nil, case let now = view.convert(CGPoint.zero, to: nil).y, now != top else { return }
                anew?.cancel()
                guard top != nil else { return top = now }
                anew = Task { [weak self] in
                    try? await Task.sleep(for: .milliseconds(400))
                    guard !Task.isCancelled, let self, view.window != nil else { return }
                    top = view.convert(CGPoint.zero, to: nil).y
                    let old = look
                    look = QLPreviewController()
                    look.dataSource = old.dataSource
                    old.willMove(toParent: nil)
                    old.view.removeFromSuperview()
                    old.removeFromParent()
                    add()
                    view.setNeedsLayout()
                }
            }
            override func viewDidLayoutSubviews() {
                super.viewDidLayoutSubviews()
                settle()
                let b = view.bounds, k = min(1, b.width / max(page, 1))
                guard k > 0 else { return }
                look.view.transform = CGAffineTransform(scaleX: k, y: k)
                (look.view.bounds.size, look.view.center) = (CGSize(width: b.width / k, height: b.height / k), CGPoint(x: b.midX, y: b.midY))
            }
        }
        func makeUIViewController(context c: Context) -> Holder {
            let h = Holder()
            h.look.dataSource = c.coordinator
            if ["doc", "docx", "rtf", "odt", "pages"].contains(url.pathExtension.lowercased()) { h.page = 660 }
            return h
        }
        func updateUIViewController(_ h: Holder, context c: Context) {
            guard c.coordinator.url as URL != url else { return }
            c.coordinator.url = url as NSURL
            h.look.reloadData()
        }
    }

    private struct Player: UIViewControllerRepresentable {
        let player: AVPlayer
        /// What a sound shows.
        var cover: UIImage?
        func makeUIViewController(context _: Context) -> AVPlayerViewController {
            let v = AVPlayerViewController()
            v.player = player
            if let cover, let o = v.contentOverlayView {
                let i = UIImageView(image: cover)
                (i.contentMode, i.backgroundColor, i.frame, i.autoresizingMask) = (.scaleAspectFit, .black, o.bounds, [.flexibleWidth, .flexibleHeight])
                o.addSubview(i)
            }
            try? AVAudioSession.sharedInstance().setCategory(.playback)
            return v
        }
        func updateUIViewController(_: AVPlayerViewController, context _: Context) {}
    }
#endif
