import ImageIO
import NetsplineKit
import SwiftUI
import UniformTypeIdentifiers

/// A symbol, a name and what is to say about it.
struct Row<Trailing: View>: View {
    let symbol: String
    var color: Color?
    let title: String
    var note = ""
    var gray = false
    @ViewBuilder var trailing: Trailing
    @ScaledMetric private var side = 32.0
    @Environment(\.dynamicTypeSize) private var type

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: symbol).font(.title3).foregroundStyle(color.map(AnyShapeStyle.init) ?? AnyShapeStyle(.secondary)).frame(width: side).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).foregroundStyle(gray ? .secondary : .primary)
                if !note.isEmpty { Text(note).font(.subheadline).foregroundStyle(.secondary) }
                if type.isAccessibilitySize { trailing.padding(.top, 4) }
            }
            Spacer(minLength: 0)
            if !type.isAccessibilitySize { trailing }
        }
        .accessibilityElement(children: .combine)
    }
}

extension Row where Trailing == EmptyView {
    init(_ symbol: String, _ title: String, _ note: String = "", color: Color? = nil, gray: Bool = false) { self.init(symbol: symbol, color: color, title: title, note: note, gray: gray) { EmptyView() } }
}

extension View {
    /// A button that is a whole row of a list.
    @ViewBuilder func lineButton() -> some View {
        #if os(iOS)
            tint(.primary)
        #else
            buttonStyle(.line)
        #endif
    }
}

/// Details in sections: a list on a phone, a form on the Mac.
struct Details<C: View>: View {
    @ViewBuilder let content: C
    var body: some View {
        #if os(iOS)
            List { content }.readable()
        #else
            Form { content }.formStyle(.grouped)
        #endif
    }
}

extension View {
    /// Names and their values stay near each other in a wide window.
    func readable() -> some View { modifier(Readable()) }

    /// A switch of a few words, over a list.
    func switchWidth() -> some View { modifier(SwitchWidth()) }

    #if os(iOS)
        /// A title in the bar where the page below it stands in the middle.
        func barTitle(_ wide: Bool) -> some View { navigationBarTitleDisplayMode(wide ? .inline : .automatic) }
    #endif
}

private struct Readable: ViewModifier {
    @Environment(\.wide) private var wide
    @State private var room = Room(side: 0, width: 0)
    private nonisolated struct Room: Equatable { var side: Double; var width: Double }
    func body(content: Content) -> some View {
        let margin = max(20, (room.width - 700) / 2)
        // the list goes on below the sidebar, and its margin counts from there
        content.contentMargins(.leading, wide ? room.side + margin : nil, for: .scrollContent).contentMargins(.trailing, wide ? margin : nil, for: .scrollContent)
            .onGeometryChange(for: Room.self) { Room(side: $0.safeAreaInsets.leading, width: $0.size.width) } action: { room = $0 }
    }
}

private struct SwitchWidth: ViewModifier {
    @Environment(\.wide) private var wide
    func body(content: Content) -> some View { content.frame(maxWidth: wide ? 400 : nil).frame(maxWidth: wide ? .infinity : nil) }
}

/// A line that leads to another screen, all of it.
struct Lead<L: View>: View {
    let stop: Stop
    @ViewBuilder let label: L
    @Environment(\.go) private var go

    init(_ stop: Stop, @ViewBuilder label: () -> L) { (self.stop, self.label) = (stop, label()) }

    var body: some View {
        #if os(iOS)
            NavigationLink(value: stop) { label }
        #else
            Button { go(stop) } label: { label }.buttonStyle(.line)
        #endif
    }
}

/// The small picture of a file, or its symbol until there is one.
struct Picture: View {
    let device: String
    let entry: Entry
    /// Fills what room there is, for the grid. Otherwise as large as a line needs.
    var large = false
    /// In a table.
    var small = false
    var radius = 12.0
    /// On the blue of a chosen line.
    var marked = false
    @Environment(\.model) private var model
    @State private var image: Image?
    @ScaledMetric private var side = 40.0

    var body: some View {
        Group {
            if large {
                Rectangle().fill(.fill.quaternary)
                    .overlay {
                        if let image { image.resizable().scaledToFill() } else {
                            VStack(spacing: 4) {
                                Image(systemName: entry.symbol).font(.system(size: entry.dir ? 56 : 34)).foregroundStyle(tint)
                                if !entry.dir, !entry.ext.isEmpty { Text(entry.ext).font(.caption).foregroundStyle(.secondary) }
                            }
                        }
                    }
                    .clipShape(.rect(cornerRadius: radius))
            } else if let image {
                image.resizable().scaledToFill().frame(width: room, height: room).clipShape(.rect(cornerRadius: small ? 3 : 6))
            } else {
                Image(systemName: entry.symbol).font(small ? .body : entry.dir ? .title : .title2).foregroundStyle(tint).frame(width: room, height: room)
            }
        }
        .accessibilityHidden(true)
        .task(id: "\(device)/\(entry.path)/\(entry.mtime.timeIntervalSince1970)") {
            guard Kinds.small(entry) else { return image = nil }
            image = await Pictures.shared.get(model.calls, device, entry)
        }
    }

    private var room: Double { small ? 18 : side }
    private var tint: AnyShapeStyle { entry.dir ? AnyShapeStyle(Color(.folder)) : marked ? AnyShapeStyle(.white) : AnyShapeStyle(.secondary) }
}

extension Entry {
    var symbol: String {
        if dir { return "folder.fill" }
        return switch kind {
        case "image": "photo"
        case "video": "film"
        case "audio": "music.note"
        case "archive": "zipper.page"
        case "code": "chevron.left.forwardslash.chevron.right"
        case "3d": "cube"
        case "doc": "text.document"
        default: "document"
        }
    }
    /// For what is known only by its path.
    nonisolated static func guess(_ path: String, dir: Bool, size: Int64 = 0, at: Date) -> Entry {
        let t = dir ? nil : UTType(filenameExtension: (path as NSString).pathExtension)
        let k = t.map { $0.conforms(to: .image) ? "image" : $0.conforms(to: .audio) ? "audio" : $0.conforms(to: .audiovisualContent) ? "video" : $0.conforms(to: .archive) ? "archive" : $0.conforms(to: .content) ? "doc" : "other" } ?? ""
        return Entry(path: path, dir: dir, size: size, mtime: at, kind: k)
    }
}

@MainActor final class Pictures {
    static let shared = Pictures()
    private final class Kept { let image: Image?; init(_ i: Image?) { image = i } }
    private let kept = NSCache<NSString, Kept>()

    /// The small picture as it came, from this device where it was seen before.
    func data(_ calls: Netspline, _ device: String, _ e: Entry) async throws -> Data? {
        let key = "\(device)/\(e.path)/\(e.mtime.timeIntervalSince1970)"
        if let d = await Small.get(key) { return d }
        guard let d = try await calls.picture(device, e) else { return nil }
        await Small.put(key, d)
        return d
    }

    func get(_ calls: Netspline, _ device: String, _ e: Entry) async -> Image? {
        let key = "\(device)/\(e.path)/\(e.mtime.timeIntervalSince1970)" as NSString
        if let k = kept.object(forKey: key) { return k.image }
        let got: Data?
        do { got = try await data(calls, device, e) } catch { return nil } // the device is away: it is asked again the next time
        guard let d = got else { return await inside(calls, device, e, key) }
        #if os(iOS)
            let i = await UIImage(data: d)?.byPreparingForDisplay().map { Image(uiImage: $0) }
        #else
            let i = NSImage(data: d).map { Image(nsImage: $0) }
        #endif
        kept.setObject(Kept(i), forKey: key)
        return i
    }

    /// Not every device can make one of what an iPhone takes. The camera puts a small one
    /// into the file, near its start.
    private func inside(_ calls: Netspline, _ device: String, _ e: Entry, _ key: NSString) async -> Image? {
        kept.setObject(Kept(nil), forKey: key) // or it would be asked for again with every line that comes into view
        guard ["heic", "heif", "dng"].contains(e.ext), e.size > 0, let d = try? await calls.part(device, e.path, 0...min(e.size, 256 << 10) - 1).data, let s = CGImageSourceCreateWithData(d as CFData, nil) else { return nil }
        let o = [kCGImageSourceCreateThumbnailFromImageIfAbsent: false, kCGImageSourceCreateThumbnailWithTransform: true, kCGImageSourceThumbnailMaxPixelSize: 480] as CFDictionary
        let i = CGImageSourceCreateThumbnailAtIndex(s, 0, o).map { Image(decorative: $0, scale: 1) }
        kept.setObject(Kept(i), forKey: key)
        return i
    }
}

/// In place of a list that only the devices themselves could give.
struct NoDevice: View {
    var body: some View { ContentUnavailableView("Your devices are offline", systemImage: "wifi.slash") }
}

/// A field with an example in it. In a form on the Mac a field's own title stands beside it
/// like a label, and what is typed has no edge.
struct Blank: View {
    let example: String
    @Binding var text: String
    var axis = Axis.horizontal
    init(_ example: String, text: Binding<String>, axis: Axis = .horizontal) { (self.example, _text, self.axis) = (example, text, axis) }

    var body: some View {
        #if os(iOS)
            TextField(example, text: $text, axis: axis)
        #else
            TextField(example, text: $text, prompt: Text(example), axis: axis).labelsHidden().textFieldStyle(.roundedBorder).multilineTextAlignment(.leading)
        #endif
    }
}

/// Copies, and says so on itself for a moment.
struct CopyButton: View {
    let title: String
    let text: String
    @State private var done = 0

    var body: some View {
        Button(done > 0 ? "Copied" : title, systemImage: done > 0 ? "checkmark" : "document.on.document") {
            #if os(iOS)
                UIPasteboard.general.string = text
            #else
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(text, forType: .string)
            #endif
            done += 1
        }
        .contentTransition(.symbolEffect(.replace))
        .sensoryFeedback(.success, trigger: done) { _, n in n > 0 }
        .task(id: done) {
            guard done > 0 else { return }
            try? await Task.sleep(for: .seconds(2))
            if !Task.isCancelled { done = 0 }
        }
    }
}

/// A picture of a code, on white in the dark too, so that a camera can read it.
struct Code: View {
    let png: Data?
    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: 12).fill(.white)
            if let png, let i = picture(png) { i.interpolation(.none).resizable().scaledToFit().padding(12) }
        }
        .frame(width: 200, height: 200)
        .accessibilityLabel("QR code")
    }

    private func picture(_ d: Data) -> Image? {
        #if os(iOS)
            UIImage(data: d).map { Image(uiImage: $0) }
        #else
            NSImage(data: d).map { Image(nsImage: $0) }
        #endif
    }
}

extension View {
    /// A title over a sheet's form, small on a phone.
    @ViewBuilder func sheetTitle(_ t: String) -> some View {
        #if os(iOS)
            navigationTitle(t).navigationBarTitleDisplayMode(.inline)
        #else
            navigationTitle(t).frame(minWidth: 420, minHeight: 420)
        #endif
    }
}

extension View {
    /// The one main action. White has to stay readable on it, so its blue is as deep in the dark.
    func mainButton() -> some View { buttonStyle(.borderedProminent).tint(Color(.main)) }
}

/// Something that is asked about once more. An iPhone shows it in red. A Mac's buttons would
/// be red all over, so there only the question is.
struct Grave: View {
    let title: String
    /// Whether there is a question before it happens. A Mac says so with three dots.
    var asks = true
    let act: () -> Void
    init(_ title: String, asks: Bool = true, _ act: @escaping () -> Void) { (self.title, self.asks, self.act) = (title, asks, act) }
    var body: some View {
        #if os(iOS)
            Button(title, role: .destructive, action: act).foregroundStyle(.red)
        #else
            Button(asks ? title + "…" : title, action: act)
        #endif
    }
}

extension EnvironmentValues { @Entry var close = Close() }

/// Ends the sheet one is in. On the Mac `dismiss` does nothing in the toolbar of a sheet with a
/// NavigationStack in it, so whoever shows the sheet says how it is taken away.
struct Close {
    var way: (() -> Void)?
}

extension View {
    func closed(_ f: @escaping () -> Void) -> some View { environment(\.close, Close(way: f)) }
}

struct Closing: ToolbarContent {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.close) private var close
    var done = false

    /// With a cross on a phone, where it has no room for the word.
    @ViewBuilder static func cancel(_ f: @escaping () -> Void) -> some View {
        #if os(iOS)
            Button("Cancel", systemImage: "xmark", role: .cancel, action: f)
        #else
            Button("Cancel", role: .cancel, action: f)
        #endif
    }

    private func end() { if let f = close.way { f() } else { dismiss() } }

    var body: some ToolbarContent {
        ToolbarItem(placement: done ? .confirmationAction : .cancellationAction) {
            if !done { Self.cancel(end) } else {
                #if os(iOS)
                    Button("Done", systemImage: "checkmark", role: .confirm, action: end).tint(Color(.main))
                #else
                    Button("Done", role: .confirm, action: end)
                #endif
            }
        }
    }
}
