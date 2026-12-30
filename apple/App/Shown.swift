import AVFoundation
import ImageIO
import NetsplineKit
import SwiftUI
import UniformTypeIdentifiers

/// How the system comes to show a file: as it is, or as something else that says the same.
nonisolated enum Shown {
    enum Way: Equatable {
        /// The file itself.
        case itself
        /// Text of a kind the system doesn't know as text.
        case text
        /// What stands in it, on a page the device makes.
        case page
        /// A picture the device makes of it.
        case picture
        /// A drawing, on a page it can load nothing from.
        case drawing
        /// A typeface, on a page with its letters.
        case letters
        /// A model for the system's own viewer of those.
        case model
    }

    /// Measured with a sample of every kind: ci/view, docs/DESIGN.md section 10.
    static func way(_ e: Entry) -> Way {
        if Kinds.archive(e) || Kinds.books.subtracting(kept).contains(e.ext) { return .page }
        if ["html", "htm", "xhtml", "shtml", "mht", "mhtml"].contains(e.ext) { return .text } // as a page it could call home
        if e.ext == "svg" { return .drawing } // and so could this
        if e.ext == "3mf" || ["gcode", "bgcode"].contains(e.ext) && e.kind == "3d" { return .picture }
        #if os(iOS)
            if ["stl", "obj"].contains(e.ext) { return .model }
            if ["ttf", "otf"].contains(e.ext) { return .letters }
        #endif
        if e.kind == "code" || Kinds.texts.contains(e.ext), UTType(filenameExtension: e.ext)?.conforms(to: .text) != true { return .text }
        return .itself
    }

    #if os(iOS)
        private static let kept: Set<String> = []
    #else
        private static let kept: Set<String> = ["odt"] // the Mac reads these; of a book it only shows the front
    #endif

    /// Something for Quick Look that stands for e, or nil when nothing here can show it. picture:
    /// only the picture the device makes of it.
    @concurrent static func file(_ calls: Netspline, _ device: String, _ e: Entry, picture: Bool = false, progress: (@Sendable (Int64) -> Void)? = nil) async throws -> URL? {
        let way = picture ? .picture : way(e)
        let at = Opened.file(device, e), beside = at.deletingLastPathComponent()
        func made(_ ext: String) throws -> URL {
            try FileManager.default.createDirectory(at: beside, withIntermediateDirectories: true)
            return beside.appending(path: "Shown." + ext)
        }
        func there(_ u: URL) -> Bool { FileManager.default.fileExists(atPath: u.path) }
        switch way {
        case .page:
            let to = try made("html")
            if there(to) { return to }
            if try await calls.page(device, e.path, to: to) { return to }
            if Kinds.archive(e) || way == .page && !Kinds.books.contains(e.ext) { return nil }
        case .picture:
            let to = try made("jpg")
            if there(to) { return to }
            guard let d = try await calls.picture(device, e, .whole) else { return nil }
            try d.write(to: to, options: .atomic)
            return to
        default: break
        }
        let u = try await Opened.fetch(calls, device, e, progress: progress)
        switch way {
        case .text: return try reads(u, e) ? text(u, try made("txt")) : nil
        case .drawing: return try drawing(u, try made("html"))
        case .letters: return try letters(u, e, try made("html")) ?? u
        case .model:
            #if os(iOS)
                let to = try made("usdz")
                if there(to) || Model3D.write(u, to: to) { return to }
                guard let d = try? await calls.picture(device, e, .whole) else { return nil }
                let p = try made("jpg")
                try d.write(to: p, options: .atomic)
                return p
            #else
                return u
            #endif
        default: break
        }
        if e.ext.isEmpty || UTType(filenameExtension: e.ext)?.isDynamic != false, e.kind != "image" { // a kind nobody knows: is it text?
            if try reads(u, e) { return try text(u, try made("txt")) }
        }
        // a camera or a kind the system doesn't know, and pictures in motion that Quick Look stumbles over
        if Kinds.photo(e) {
            #if os(macOS)
                if e.ext == "avif", let to = try? made("png"), there(to) || Shot.moves(u, to) { return to }
            #endif
            if !Shot.opens(u) {
                let to = try made("jpg")
                if there(to) { return to }
                if let d = try? await calls.picture(device, e, .whole) {
                    try d.write(to: to, options: .atomic)
                    return to
                }
                return nil
            }
        }
        return u
    }

    /// Whether it is text, whatever its name says.
    private static func reads(_ u: URL, _ e: Entry) throws -> Bool {
        let h = try FileHandle(forReadingFrom: u)
        defer { try? h.close() }
        let first = try h.read(upToCount: 8192) ?? Data()
        return e.size == 0 || Words.look(like: first, cut: e.size > 8192)
    }

    /// The same bytes under a name that says they are text.
    private static func text(_ u: URL, _ to: URL) throws -> URL {
        if !FileManager.default.fileExists(atPath: to.path) { try FileManager.default.linkItem(at: u, to: to) }
        return to
    }

    /// Quick Look follows the addresses in a drawing: whoever made it would learn that it was
    /// looked at, and from where. As a picture on a page it follows none and runs nothing.
    private static func drawing(_ u: URL, _ to: URL) throws -> URL? {
        guard let d = try? Data(contentsOf: u), d.count < 30 << 20 else { return nil }
        let page = """
        <!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><meta name="viewport" content="width=device-width, initial-scale=1"><style>
        body{margin:0;min-height:100vh;display:grid;place-items:center;background:#fff}img{max-width:100vw;max-height:100vh}</style><img alt="" src="data:image/svg+xml;base64,\(d.base64EncodedString())">
        """
        try Data(page.utf8).write(to: to, options: .atomic)
        return to
    }

    /// What Quick Look would let load something from elsewhere, so that it isn't given the file
    /// itself, also when it lies on this Mac.
    static func calls(_ e: Entry) -> Bool { way(e) == .drawing || ["html", "htm", "xhtml", "shtml", "mht", "mhtml"].contains(e.ext) }

    /// Where the file will be until it is there. The one itself may lie there from before, and
    /// mustn't be shown in the meantime when it could load something.
    static func place(_ device: String, _ e: Entry) -> URL {
        let u = Opened.file(device, e)
        return calls(e) ? u.deletingLastPathComponent().appending(path: way(e) == .drawing ? "Shown.html" : "Shown.txt") : u
    }

    /// A page with the letters of a typeface. Only its own bytes are in it, nothing it could load.
    private static func letters(_ u: URL, _ e: Entry, _ to: URL) throws -> URL? {
        guard e.size < 30 << 20, let d = try? Data(contentsOf: u), let ds = CTFontManagerCreateFontDescriptorsFromData(d as CFData) as? [CTFontDescriptor], let f = ds.first else { return nil }
        let name = (CTFontDescriptorCopyAttribute(f, kCTFontDisplayNameAttribute) as? String ?? e.name).replacing("&", with: "&amp;").replacing("<", with: "&lt;")
        let page = """
        <!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; font-src data:; style-src 'unsafe-inline'"><meta name="viewport" content="width=device-width, initial-scale=1"><style>
        :root{color-scheme:light dark}@font-face{font-family:it;src:url(data:font/\(e.ext);base64,\(d.base64EncodedString()))}body{font:17px -apple-system;padding:20px;overflow-wrap:anywhere}.i{font-family:it;line-height:1.3;margin:.5em 0}</style>
        <p>\(name)</p><p class="i" style="font-size:44px">AaBbCc 123</p><p class="i" style="font-size:26px">ABCDEFGHIJKLMNOPQRSTUVWXYZ abcdefghijklmnopqrstuvwxyz ÄÖÜßéñç 0123456789 .,:;!?&amp;@€$%()</p>
        <p class="i" style="font-size:18px">The quick brown fox jumps over the lazy dog.</p><p class="i" style="font-size:32px">The quick brown fox jumps over the lazy dog.</p><p class="i" style="font-size:56px">The quick brown fox jumps over the lazy dog.</p>
        """
        try Data(page.utf8).write(to: to, options: .atomic)
        return to
    }
}

/// Pictures for viewers: as large as the screen first, and the file itself when that shows more.
nonisolated enum Shot {
    /// About the size `screen` has: internal/picture.
    static let screen = 2048
    /// A picture of more points than this isn't sharper on any screen, and takes the memory of an app.
    static let most = 8192

    #if os(iOS)
        typealias Kind = UIImage
        /// Decoded, turned as the camera was, with its brightness where the screen has more of it.
        static func read(_ d: Data, most: Int = most) -> UIImage? { source(CGImageSourceCreateWithData(d as CFData, nil)).flatMap { s in size(s).flatMap { full in
            var c = UIImageReader.Configuration()
            (c.prefersHighDynamicRange, c.preparesImagesForDisplay) = (true, true)
            let k = Double(most) / max(full.width, full.height)
            if k < 1 { c.preferredThumbnailSize = CGSize(width: full.width * k, height: full.height * k) }
            return UIImageReader(configuration: c).image(data: d) ?? thumb(s, most).map { UIImage(cgImage: $0) }
        } } }
        /// One that moves, or nil.
        static func moving(_ d: Data) -> UIImage? {
            guard let s = source(CGImageSourceCreateWithData(d as CFData, nil)), case let n = CGImageSourceGetCount(s), n > 1, n < 2000, let full = size(s) else { return nil }
            // no more than 200 MB of them
            let side = min(max(full.width, full.height), sqrt(200e6 / 4 / Double(n)) * 1.3)
            var all: [UIImage] = [], times = 0.0
            for i in 0..<n {
                guard let c = thumb(s, max(Int(side), 64), i) else { continue }
                all.append(UIImage(cgImage: c))
                times += wait(s, i)
            }
            return all.count > 1 ? UIImage.animatedImage(with: all, duration: times) : nil
        }
        private static func wait(_ s: CGImageSource, _ i: Int) -> Double {
            let p = CGImageSourceCopyPropertiesAtIndex(s, i, nil) as? [CFString: Any] ?? [:]
            for (k, a, b) in [(kCGImagePropertyGIFDictionary, kCGImagePropertyGIFUnclampedDelayTime, kCGImagePropertyGIFDelayTime), (kCGImagePropertyPNGDictionary, kCGImagePropertyAPNGUnclampedDelayTime, kCGImagePropertyAPNGDelayTime), (kCGImagePropertyWebPDictionary, kCGImagePropertyWebPUnclampedDelayTime, kCGImagePropertyWebPDelayTime)] {
                guard let d = p[k] as? [CFString: Any], let t = d[a] as? Double ?? d[b] as? Double else { continue }
                return t < 0.011 ? 0.1 : t // as browsers do it
            }
            return 0.1
        }
    #endif

    /// Whether the system can read it, and not only recognize it.
    static func opens(_ u: URL) -> Bool { source(CGImageSourceCreateWithURL(u as CFURL, nil)).flatMap { s in size(s).flatMap { _ in thumb(s, 160) } } != nil }

    /// An AVIF in motion as a PNG in motion. False when it doesn't move, or is too much for that.
    static func moves(_ u: URL, _ to: URL) -> Bool {
        guard let s = source(CGImageSourceCreateWithURL(u as CFURL, nil)), case let n = CGImageSourceGetCount(s), n > 1, n < 200, let d = CGImageDestinationCreateWithURL(to as CFURL, UTType.png.identifier as CFString, n, nil) else { return false }
        CGImageDestinationSetProperties(d, [kCGImagePropertyPNGDictionary: [kCGImagePropertyAPNGLoopCount: 0]] as CFDictionary)
        for i in 0..<n {
            guard let c = thumb(s, 1600, i) else { return false }
            CGImageDestinationAddImage(d, c, [kCGImagePropertyPNGDictionary: [kCGImagePropertyAPNGDelayTime: 0.1]] as CFDictionary)
        }
        return CGImageDestinationFinalize(d)
    }

    private static func source(_ s: CGImageSource?) -> CGImageSource? { s.flatMap { CGImageSourceGetCount($0) > 0 ? $0 : nil } }
    static func size(_ s: CGImageSource) -> CGSize? {
        let p = CGImageSourceCopyPropertiesAtIndex(s, 0, nil) as? [CFString: Any]
        guard let w = p?[kCGImagePropertyPixelWidth] as? Double, let h = p?[kCGImagePropertyPixelHeight] as? Double, w > 0, h > 0, w * h < 1e9 else { return nil } // with more of them the system works for minutes
        return CGSize(width: w, height: h)
    }
    static func thumb(_ s: CGImageSource, _ most: Int, _ i: Int = 0) -> CGImage? {
        CGImageSourceCreateThumbnailAtIndex(s, i, [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true, kCGImageSourceShouldCacheImmediately: true, kCGImageSourceThumbnailMaxPixelSize: most] as CFDictionary)
    }
}

/// Where someone stopped in long films, for the next time.
nonisolated enum Stopped {
    private static let key = "stopped"
    private static func mark(_ device: String, _ e: Entry) -> String { String("\(device)/\(e.path)/\(e.size)".hashed, radix: 36) }

    static func at(_ device: String, _ e: Entry) -> Double? { (UserDefaults.standard.dictionary(forKey: key)?[mark(device, e)] as? [Double])?.first }
    /// Not for short ones, and not at the beginning or the end.
    static func keep(_ device: String, _ e: Entry, _ at: Double, of all: Double) {
        guard at.isFinite, all.isFinite, all > 120, at > 1 else { return }
        var d = UserDefaults.standard.dictionary(forKey: key) as? [String: [Double]] ?? [:]
        d[mark(device, e)] = at > 20 && at < all - max(20, all * 0.03) ? [at, Date.now.timeIntervalSince1970] : nil
        if d.count > 200 { for (k, _) in d.sorted(by: { ($0.value.last ?? 0) < ($1.value.last ?? 0) }).prefix(d.count - 150) { d[k] = nil } }
        UserDefaults.standard.set(d, forKey: key)
    }
}
