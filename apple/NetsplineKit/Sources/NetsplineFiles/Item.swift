#if os(macOS)
    import FileProvider
    import UniformTypeIdentifiers

    /// A file or folder as the program next to the app tells of it (internal/drive/replica).
    public struct Row: Codable, Equatable, Sendable {
        public var id = ""
        public var parent = ""
        public var name = ""
        public var dir: Bool?
        public var size: Int64 = 0
        public var mtime: Int64 = 0
        public var version = ""
        public var meta = ""
        public var ro: Bool?
        public var fixed: Bool?
        public var device: Bool?
        public var package: Bool?
        public var extra: String?

        public init(id: String = "", parent: String = "", name: String = "") { (self.id, self.parent, self.name) = (id, parent, name) }
    }

    /// What the system keeps with a file that other devices have no place for. The program
    /// holds on to it, so that tags and the like stay as they are on this Mac.
    public struct Extra: Codable, Equatable, Sendable {
        public var created: Double?
        public var used: Double?
        public var tags: Data?
        public var flags: UInt?
        public var attributes: [String: Data]?
        public var kind: [UInt32]?
        /// The person wants it on this Mac always.
        public var keep: Bool?
        /// How often the system had to be told of that again. It makes this another version of the file.
        public var told: Int?

        public init() {}
        public init?(_ text: String?) {
            guard let text, !text.isEmpty, let e = try? JSONDecoder().decode(Self.self, from: Data(text.utf8)) else { return nil }
            self = e
        }

        public var text: String {
            let e = JSONEncoder()
            e.outputFormatting = .sortedKeys
            return self == Extra() ? "" : String(decoding: (try? e.encode(self)) ?? Data(), as: UTF8.self)
        }

        static let fields: NSFileProviderItemFields = [.creationDate, .lastUsedDate, .tagData, .fileSystemFlags, .extendedAttributes, .typeAndCreator]

        /// Takes over what the system changed.
        mutating func take(_ i: any NSFileProviderItem, _ f: NSFileProviderItemFields) {
            if f.contains(.creationDate) { created = (i.creationDate ?? nil)?.timeIntervalSinceReferenceDate }
            if f.contains(.lastUsedDate) { used = (i.lastUsedDate ?? nil)?.timeIntervalSinceReferenceDate }
            if f.contains(.tagData) { tags = i.tagData ?? nil }
            if f.contains(.fileSystemFlags) { flags = i.fileSystemFlags?.rawValue }
            if f.contains(.extendedAttributes) { attributes = (i.extendedAttributes ?? [:]).isEmpty ? nil : i.extendedAttributes }
            if f.contains(.typeAndCreator) { kind = i.typeAndCreator.flatMap { $0.type == 0 && $0.creator == 0 ? nil : [$0.type, $0.creator] } }
        }
    }

    extension NSFileProviderItemCapabilities {
        /// allowsEvicting. Apple's headers say that it is no longer needed, but Finder has no
        /// "Remove Download" without it (macOS 27.0).
        static let removable = Self(rawValue: 1 << 6)
    }

    public final class FileItem: NSObject, NSFileProviderItem, @unchecked Sendable {
        public let row: Row
        public let extra: Extra
        public init(_ row: Row) { (self.row, extra) = (row, Extra(row.extra) ?? Extra()) }

        static func id(_ s: String) -> NSFileProviderItemIdentifier { s == "root" ? .rootContainer : NSFileProviderItemIdentifier(s) }
        static func text(_ i: NSFileProviderItemIdentifier) -> String { i == .rootContainer ? "root" : i.rawValue }

        var dir: Bool { row.dir == true }
        var top: Bool { row.id == "root" }

        public var itemIdentifier: NSFileProviderItemIdentifier { Self.id(row.id) }
        public var parentItemIdentifier: NSFileProviderItemIdentifier { Self.id(row.parent) }
        public var filename: String { top ? "Netspline" : row.name }

        public var contentType: UTType {
            let ext = (row.name as NSString).pathExtension
            // A package that was made here the system wants back as one. Any other folder is a folder,
            // whatever its name: Finder shows it as a package all the same.
            if row.package == true { return UTType(filenameExtension: ext, conformingTo: .package) ?? .package }
            if dir { return .folder }
            return ext.isEmpty ? .data : UTType(filenameExtension: ext, conformingTo: .data) ?? .data
        }

        public var capabilities: NSFileProviderItemCapabilities {
            if row.fixed == true || top { return row.ro == true ? [.allowsReading, .removable] : [.allowsReading, .allowsAddingSubItems, .removable] }
            return row.ro == true ? [.allowsReading, .removable] : [.allowsReading, .allowsWriting, .allowsRenaming, .allowsReparenting, .allowsTrashing, .allowsDeleting, .removable]
        }

        public var contentPolicy: NSFileProviderContentPolicy { extra.keep == true ? .downloadEagerlyAndKeepDownloaded : top ? .downloadLazily : .inherited }
        /// Decides which of the commands in Info/Files.plist Finder offers.
        public var userInfo: [AnyHashable: Any]? { ["kept": extra.keep == true ? 1 : 0] }

        public var fileSystemFlags: NSFileProviderFileSystemFlags {
            var f = NSFileProviderFileSystemFlags(rawValue: extra.flags ?? (dir ? [.userReadable, .userWritable, .userExecutable] : [.userReadable, .userWritable] as NSFileProviderFileSystemFlags).rawValue)
            // a device's folder can't be changed either, but Finder needn't put a lock on it
            if row.ro == true, row.device != true, !top { f.remove(.userWritable) } else { f.insert(.userWritable) }
            return f
        }

        public var documentSize: NSNumber? { dir && row.package != true ? nil : NSNumber(value: row.size) }
        public var contentModificationDate: Date? { row.mtime > 0 ? Date(timeIntervalSince1970: Double(row.mtime) / 1000) : nil }
        public var creationDate: Date? { extra.created.map { Date(timeIntervalSinceReferenceDate: $0) } ?? contentModificationDate }
        public var lastUsedDate: Date? { extra.used.map { Date(timeIntervalSinceReferenceDate: $0) } }
        public var tagData: Data? { extra.tags }
        public var extendedAttributes: [String: Data] { extra.attributes ?? [:] }
        public var typeAndCreator: NSFileProviderTypeAndCreator { extra.kind.flatMap { $0.count == 2 ? NSFileProviderTypeAndCreator(type: $0[0], creator: $0[1]) : nil } ?? NSFileProviderTypeAndCreator(type: 0, creator: 0) }

        public var itemVersion: NSFileProviderItemVersion {
            // a version is at most 128 bytes, and this one has the name in it
            var h: UInt64 = 0xCBF2_9CE4_8422_2325
            for b in (row.meta + (row.extra ?? "")).utf8 { h = (h ^ UInt64(b)) &* 0x100_0000_01B3 }
            return NSFileProviderItemVersion(contentVersion: Data((row.version.isEmpty ? "folder" : row.version).utf8), metadataVersion: Data(String(h, radix: 36).utf8))
        }

        public override func isEqual(_ o: Any?) -> Bool { (o as? FileItem)?.row == row }
        public override var hash: Int { row.id.hashValue }
    }
#endif
