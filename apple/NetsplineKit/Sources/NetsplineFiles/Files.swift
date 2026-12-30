#if os(macOS)
    import AppKit
    import FileProvider
    import os
    import UniformTypeIdentifiers

    private let log = Logger(subsystem: "com.netspline.files", category: "files")

    /// What the system gives isn't marked as safe to hand to a task, but it is made for that.
    struct Loose<T>: @unchecked Sendable { let v: T }

    /// Answers the system for Netspline under Locations in Finder. It keeps nothing itself: the
    /// program next to the app knows the files, and the system has the copies.
    ///
    /// A file is fetched whole. With NSFileProviderPartialContentFetching a program could read a
    /// part first, a film for example, but macOS 27.0 refused what it was given (EINVAL).
    open class Files: NSObject, NSFileProviderReplicatedExtension, NSFileProviderServicing, NSFileProviderThumbnailing, NSFileProviderCustomAction, @unchecked Sendable {
        public let domain: NSFileProviderDomain
        private let line = Line()
        private let hand = HandSource(app: Bundle.main.bundleIdentifier.map { ($0 as NSString).deletingPathExtension } ?? "")
        private let manager: NSFileProviderManager

        public required init(domain: NSFileProviderDomain) {
            self.domain = domain
            manager = NSFileProviderManager(for: domain)!
            super.init()
            if let t = try? manager.temporaryDirectoryURL() { // left by a run that ended in the middle
                for u in (try? FileManager.default.contentsOfDirectory(at: t, includingPropertiesForKeys: [.creationDateKey])) ?? [] where UUID(uuidString: u.lastPathComponent) != nil {
                    if let d = try? u.resourceValues(forKeys: [.creationDateKey]).creationDate, d < .now - 86400 { try? FileManager.default.removeItem(at: u) }
                }
            }
        }

        public func invalidate() { hand.end() }

        public func supportedServiceSources(for _: NSFileProviderItemIdentifier, completionHandler: @escaping ([any NSFileProviderServiceSource]?, (any Error)?) -> Void) -> Progress {
            completionHandler([hand], nil)
            return Progress()
        }

        /// Runs f until it is done or the system has no use for it any more. f answers the system
        /// itself; failed does it for what it throws.
        private func work(_ size: Int64 = 1, _ name: String = #function, _ f: @escaping @Sendable (Progress) async throws -> Void, _ failed: @escaping (Fault) -> Void) -> Progress {
            let p = Progress(totalUnitCount: max(size, 1)), failed = Loose(v: failed), q = Loose(v: p)
            let t = Task {
                do { try await f(q.v) } catch {
                    let e = Fault.of(error)
                    if !["offline", "away", "canceled", "junk"].contains(e.code) { log.notice("\(name, privacy: .public): \(e.code, privacy: .public)") }
                    failed.v(e)
                }
            }
            p.cancellationHandler = { t.cancel() }
            return p
        }

        /// Asks again once if the app wasn't running and could be started for the person.
        private func waking<T: Sendable>(_ r: NSFileProviderRequest, _ f: @Sendable () async throws -> T) async throws -> T {
            let person = !r.isSystemRequest
            do { return try await f() } catch {
                guard person, Fault.of(error).code == "away", await Starter.only.start() else { throw error }
                return try await f()
            }
        }

        // MARK: looking

        public func item(for id: NSFileProviderItemIdentifier, request _: NSFileProviderRequest, completionHandler: @escaping (NSFileProviderItem?, (any Error)?) -> Void) -> Progress {
            let done = Loose(v: completionHandler), line = line
            if id == .rootContainer {
                completionHandler(FileItem(.top), nil)
                return Progress()
            }
            guard id != .trashContainer, id != .workingSet else {
                completionHandler(nil, NSError(domain: NSCocoaErrorDomain, code: NSFeatureUnsupportedError))
                return Progress()
            }
            return work { _ in done.v(FileItem(try await line.get("item", ["id": FileItem.text(id)])), nil) } _: { done.v(nil, $0.error(item: id)) }
        }

        public func enumerator(for id: NSFileProviderItemIdentifier, request: NSFileProviderRequest) throws -> any NSFileProviderEnumerator {
            if id == .trashContainer { throw NSError(domain: NSCocoaErrorDomain, code: NSFeatureUnsupportedError) }
            return Lister(id, line, person: !request.isSystemRequest && id != .workingSet)
        }

        public func fetchThumbnails(for ids: [NSFileProviderItemIdentifier], requestedSize: CGSize, perThumbnailCompletionHandler: @escaping (NSFileProviderItemIdentifier, Data?, (any Error)?) -> Void, completionHandler: @escaping ((any Error)?) -> Void) -> Progress {
            let each = Loose(v: perThumbnailCompletionHandler), done = Loose(v: completionHandler), line = line, lock = NSLock()
            let size = Int(max(requestedSize.width, requestedSize.height))
            return work(Int64(ids.count)) { p in
                let p = Loose(v: p)
                await withTaskGroup(of: Void.self) { g in
                    for id in ids {
                        g.addTask {
                            // without one the system shows the icon of the kind of file
                            let d = try? await line.data("thumbnail", ["id": FileItem.text(id), "size": "\(size)"])
                            lock.withLock {
                                each.v(id, d, nil)
                                p.v.completedUnitCount += 1
                            }
                        }
                    }
                }
                done.v(nil)
            } _: { done.v($0.error()) }
        }

        // MARK: fetching

        public func fetchContents(for id: NSFileProviderItemIdentifier, version _: NSFileProviderItemVersion?, request: NSFileProviderRequest, completionHandler: @escaping (URL?, NSFileProviderItem?, (any Error)?) -> Void) -> Progress {
            let done = Loose(v: completionHandler), line = line, manager = Loose(v: manager), request = Loose(v: request)
            return work { p in
                let p = Loose(v: p)
                let i: Row = try await self.waking(request.v) { try await line.get("item", ["id": FileItem.text(id)]) }
                p.v.totalUnitCount = max(i.size, 1)
                let folder = try manager.v.temporaryDirectoryURL()
                for _ in 0..<3 {
                    if i.package == true {
                        guard let r = try await line.package(.init(id: i.id)).item else { throw Fault.away }
                        let to = folder.appending(path: UUID().uuidString, directoryHint: .isDirectory)
                        do {
                            try await line.whole(i.id, to, scratch: folder) { p.v.completedUnitCount = min(p.v.completedUnitCount + $0, p.v.totalUnitCount) }
                            if try await line.package(.init(id: i.id)).item?.version == r.version { return done.v(to, FileItem(r), nil) }
                        } catch {
                            try? FileManager.default.removeItem(at: to)
                            throw error
                        }
                        try? FileManager.default.removeItem(at: to)
                        continue
                    }
                    do {
                        let (f, r) = try await line.content(FileItem.text(id), into: folder) { p.v.completedUnitCount = min($0, p.v.totalUnitCount) }
                        return done.v(f, FileItem(r), nil)
                    } catch let f as Fault where f.code == "changed" { continue } // while it was on its way
                }
                throw Fault("The file keeps changing on its device.", "again")
            } _: { done.v(nil, nil, $0.error(item: id)) }
        }

        // MARK: changing

        public func createItem(basedOn t: NSFileProviderItem, fields: NSFileProviderItemFields, contents: URL?, options: NSFileProviderCreateItemOptions, request _: NSFileProviderRequest, completionHandler: @escaping (NSFileProviderItem?, NSFileProviderItemFields, Bool, (any Error)?) -> Void) -> Progress {
            let done = Loose(v: completionHandler), line = line, t = Loose(v: t)
            let parent = t.v.parentItemIdentifier, type = t.v.contentType ?? .data, maybe = options.contains(.mayAlreadyExist)
            // a package can come with the type of the file that has the same ending, as with Pages
            let dir = type.conforms(to: .directory) || contents == nil && !maybe
            return work((t.v.documentSize ?? nil)?.int64Value ?? 1) { p in
                let p = Loose(v: p)
                if type == .symbolicLink || (t.v.symlinkTargetPath ?? nil) != nil { throw Fault.link }
                var extra = Extra()
                extra.take(t.v, fields)
                log.debug("create \(type.identifier, privacy: .public) dir \(dir) maybe \(maybe) content \(contents != nil)")
                var c = Line.Change(parent: FileItem.text(parent), name: t.v.filename, extra: extra.text)
                if dir, let contents {
                    try Line.withoutLinks(contents) // before anything of it is there
                    guard let i = try await line.package(.init(parent: c.parent, name: c.name, begin: true)).item else { throw Fault.away }
                    try await line.mirror(contents, i.id)
                    if !extra.text.isEmpty { _ = try await line.post("extra", Line.Change(id: i.id, extra: extra.text)) }
                    return done.v(try await line.package(.init(id: i.id, end: true)).item.map(FileItem.init), [], false, nil)
                } else if dir { c.dir = true } else if let contents {
                    c.content = try await line.take(contents)
                    c.mtime = t.v.stamp
                } else {
                    // found on this disk without its content: only of use if a device has it
                    do { return done.v(FileItem(try await line.get("find", ["parent": FileItem.text(parent), "name": t.v.filename])), [], false, nil) } catch let f as Fault where f.code == "missing" { return done.v(nil, [], false, nil) }
                }
                let o = try await line.change("create", c) { p.v.completedUnitCount = min($0, p.v.totalUnitCount) }
                done.v(o.item.map(FileItem.init), [], false, nil)
            } _: { done.v(nil, [], false, $0.error(parent: parent)) }
        }

        public func modifyItem(_ t: NSFileProviderItem, baseVersion: NSFileProviderItemVersion, changedFields: NSFileProviderItemFields, contents: URL?, options: NSFileProviderModifyItemOptions, request _: NSFileProviderRequest, completionHandler: @escaping (NSFileProviderItem?, NSFileProviderItemFields, Bool, (any Error)?) -> Void) -> Progress {
            let done = Loose(v: completionHandler), line = line, t = Loose(v: t)
            let id = t.v.itemIdentifier, parent = t.v.parentItemIdentifier, fields = changedFields, strict = options.contains(.failOnConflict)
            let base = String(decoding: baseVersion.contentVersion, as: UTF8.self)
            return work((t.v.documentSize ?? nil)?.int64Value ?? 1) { p in
                let p = Loose(v: p), key = FileItem.text(id)
                let show: @Sendable (Int64) -> Void = { p.v.completedUnitCount = min($0, p.v.totalUnitCount) }
                var now: Row?, fetch = false
                if fields.contains(.contents), let contents, (try? contents.resourceValues(forKeys: [.isDirectoryKey]))?.isDirectory == true {
                    try Line.withoutLinks(contents)
                    let o = try await line.package(.init(id: key, base: base, begin: true))
                    guard let into = o.item else { throw Fault.away }
                    try await line.mirror(contents, into.id)
                    (now, fetch) = (try await line.package(.init(id: into.id, end: true)).item, o.other == true)
                    if fetch { now = try await line.package(.init(id: key)).item } // theirs; ours is next to it
                } else if fields.contains(.contents), let contents {
                    let c = Line.Change(id: key, base: base, strict: strict ? true : nil, content: try await line.take(contents), mtime: t.v.stamp)
                    let o: Line.Outcome
                    do { o = try await line.change("replace", c, show) } catch let f as Fault where strict && f.code == "changed" { throw Fault(f.error, "conflict") }
                    (now, fetch) = (o.item, o.other == true)
                }
                if fields.contains(.filename) || fields.contains(.parentItemIdentifier) {
                    do { now = try await line.change("move", .init(id: key, parent: FileItem.text(parent), name: t.v.filename), show).item } catch {
                        // the content is there, so only this is left to do
                        guard let now else { throw error }
                        return done.v(FileItem(now), fields.intersection([.filename, .parentItemIdentifier]), fetch, nil)
                    }
                }
                if !fields.isDisjoint(with: Extra.fields) || now == nil {
                    var row: Row = try await line.get("item", ["id": key])
                    var extra = Extra(row.extra) ?? Extra()
                    extra.take(t.v, fields)
                    if extra.text != row.extra ?? "" { row = try JSONDecoder().decode(Row.self, from: try await line.post("extra", Line.Change(id: key, extra: extra.text))) }
                    now = row
                }
                done.v(now.map(FileItem.init), [], fetch, nil)
            } _: { done.v(nil, [], false, $0.error(item: $0.code == "noparent" ? parent : id, parent: parent)) }
        }

        public func deleteItem(identifier id: NSFileProviderItemIdentifier, baseVersion: NSFileProviderItemVersion, options: NSFileProviderDeleteItemOptions, request _: NSFileProviderRequest, completionHandler: @escaping ((any Error)?) -> Void) -> Progress {
            let done = Loose(v: completionHandler), line = line, all = options.contains(.recursive)
            let base = String(decoding: baseVersion.contentVersion, as: UTF8.self)
            return work { _ in
                let key = FileItem.text(id)
                do { _ = try await line.post("remove", Line.Change(id: key, base: base, all: all)) } catch let f as Fault where ["changed", "readonly", "refused"].contains(f.code) {
                    let i: Row = try await line.get("item", ["id": key]) // it comes back
                    return done.v(NSError.fileProviderErrorForRejectedDeletion(of: FileItem(i)))
                }
                done.v(nil)
            } _: { done.v($0.error(item: id)) }
        }

        // MARK: Keep Downloaded

        public func performAction(identifier: NSFileProviderExtensionActionIdentifier, onItemsWithIdentifiers ids: [NSFileProviderItemIdentifier], completionHandler: @escaping ((any Error)?) -> Void) -> Progress {
            let done = Loose(v: completionHandler), line = line, manager = Loose(v: manager), keep = identifier.rawValue.hasSuffix(".keep")
            return work(Int64(ids.count)) { p in
                var folders: [Row] = []
                for id in ids {
                    let i: Row = try await line.get("item", ["id": FileItem.text(id)])
                    var e = Extra(i.extra) ?? Extra()
                    e.keep = keep ? true : nil
                    _ = try await line.post("extra", Line.Change(id: i.id, extra: e.text))
                    if keep { await Self.fetch(i, manager) } else { await Self.leave(i, manager) }
                    if keep, i.dir == true, i.package != true { folders.append(i) }
                    p.completedUnitCount += 1
                }
                done.v(nil)
                for i in folders { try? await Self.fetchAll(in: i, of: i.id, line, manager) }
            } _: { done.v($0.error()) }
        }

        /// Has the system fetch it now. What contentPolicy and requestDownloadForItem ask for waits
        /// until the system's scheduler lets a background task run. Mostly that is at once, but it can
        /// take minutes. A download that is asked for by the place of the file doesn't wait for that.
        /// If it can't be fetched now, contentPolicy still has the system do it later.
        private static func fetch(_ i: Row, _ manager: Loose<NSFileProviderManager>) async {
            let id = FileItem.id(i.id)
            do {
                let u = try await manager.v.getUserVisibleURL(for: id), open = u.startAccessingSecurityScopedResource()
                defer { if open { u.stopAccessingSecurityScopedResource() } }
                try FileManager.default.startDownloadingUbiquitousItem(at: u)
            } catch {
                log.notice("download \(i.id, privacy: .public): \(error as NSError, privacy: .public)")
                try? await manager.v.requestDownloadForItem(withIdentifier: id)
            }
        }

        /// A file that didn't come yet, because its device is off for example, needn't come any more.
        /// The system forgets that it was asked for when the download is removed. One that is here stays.
        private static func leave(_ i: Row, _ manager: Loose<NSFileProviderManager>) async {
            guard i.dir != true || i.package == true, let u = try? await manager.v.getUserVisibleURL(for: FileItem.id(i.id)) else { return }
            let open = u.startAccessingSecurityScopedResource()
            defer { if open { u.stopAccessingSecurityScopedResource() } }
            var s = stat()
            guard lstat(u.path(percentEncoded: false), &s) == 0, s.st_flags & UInt32(SF_DATALESS) != 0 else { return }
            do { try await manager.v.evictItem(identifier: FileItem.id(i.id)) } catch { log.notice("leave \(i.id, privacy: .public): \(error as NSError, privacy: .public)") }
        }

        /// Fetches all that is in a folder, as long as the person wants to keep it.
        private static func fetchAll(in f: Row, of kept: String, _ line: Line, _ manager: Loose<NSFileProviderManager>) async throws {
            var after = ""
            repeat {
                let p: Line.Page = try await line.get("children", ["id": f.id].merging(after.isEmpty ? [:] : ["after": after]) { a, _ in a })
                for i in p.items {
                    try Task.checkCancellation()
                    let k: Row = try await line.get("item", ["id": kept])
                    guard Extra(k.extra)?.keep == true else { return }
                    await fetch(i, manager)
                    if i.dir == true, i.package != true { try await fetchAll(in: i, of: kept, line, manager) }
                }
                after = p.next ?? ""
            } while !after.isEmpty
        }
    }

    extension Fault {
        static let link = Fault("Links made on this Mac can’t be stored on another device.", "refused")
    }

    extension Row {
        static let top: Row = {
            var r = Row(id: "root", parent: "root", name: "Netspline")
            (r.dir, r.fixed, r.ro, r.meta) = (true, true, true, "1")
            return r
        }()
    }

    extension NSFileProviderItemProtocol {
        /// When it was changed, in milliseconds since 1970.
        var stamp: Int64 { Int64(((contentModificationDate ?? nil) ?? .now).timeIntervalSince1970 * 1000) }
    }

    /// Starts the app when someone opens a file and it isn't running.
    actor Starter {
        static let only = Starter()
        private var tried = Date.distantPast

        func start() async -> Bool {
            let before = Access.now()
            if tried.timeIntervalSinceNow < -30 {
                tried = .now
                let app = Bundle.main.bundleURL.deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
                let c = NSWorkspace.OpenConfiguration()
                (c.activates, c.addsToRecentItems, c.hides) = (false, false, true)
                // the way the system starts what opens at login: only the menu bar item
                let e = NSAppleEventDescriptor(eventClass: AEEventClass(kCoreEventClass), eventID: AEEventID(kAEOpenApplication), targetDescriptor: nil, returnID: AEReturnID(kAutoGenerateReturnID), transactionID: AETransactionID(kAnyTransactionID))
                e.setParam(NSAppleEventDescriptor(enumCode: OSType(keyAELaunchedAsLogInItem)), forKeyword: AEKeyword(keyAEPropData))
                c.appleEvent = e
                guard (try? await NSWorkspace.shared.openApplication(at: app, configuration: c)) != nil else { return false }
            }
            for _ in 0..<60 {
                try? await Task.sleep(for: .milliseconds(500))
                if Task.isCancelled { return false }
                if let a = Access.now(), a != before { return true }
            }
            return false
        }
    }
#endif
