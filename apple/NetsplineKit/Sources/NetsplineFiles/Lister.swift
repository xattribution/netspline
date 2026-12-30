#if os(macOS)
    import FileProvider

    /// What is in a folder, or in the working set: everything the system was ever told of.
    final class Lister: NSObject, NSFileProviderEnumerator, @unchecked Sendable {
        private let id: NSFileProviderItemIdentifier
        private let line: Line
        private let person: Bool
        private let lock = NSLock()
        private var tasks: [UUID: Task<Void, Never>] = [:]

        init(_ id: NSFileProviderItemIdentifier, _ line: Line, person: Bool) {
            (self.id, self.line, self.person) = (id, line, person)
            super.init()
            guard id != .workingSet, id != .rootContainer else { return }
            // the system keeps one of these for each folder that is on the screen: that one is
            // looked at more often than the others
            run {
                while (try? await Task.sleep(for: .seconds(5))) != nil { _ = try? await line.post("look", Line.Change(id: FileItem.text(id))) }
            }
        }

        func invalidate() { lock.withLock { tasks.values.forEach { $0.cancel() } } }

        private func run(_ f: @escaping @Sendable () async -> Void) {
            let n = UUID()
            lock.withLock {
                tasks[n] = Task {
                    await f()
                    _ = self.lock.withLock { self.tasks.removeValue(forKey: n) }
                }
            }
        }

        func enumerateItems(for o: any NSFileProviderEnumerationObserver, startingAt page: NSFileProviderPage) {
            let o = Loose(v: o), first = page.rawValue as NSData
            let start = first.isEqual(NSFileProviderPage.initialPageSortedByName) || first.isEqual(NSFileProviderPage.initialPageSortedByDate)
            let after = start ? "" : String(decoding: page.rawValue, as: UTF8.self)
            let limit = min(max(o.v.suggestedPageSize ?? 0, 500), 2000), id = id, line = line, person = person
            run {
                let ask: @Sendable () async throws -> Line.Page = {
                    var q = ["limit": "\(limit)"]
                    if !after.isEmpty { q["after"] = after }
                    if id == .workingSet { return try await line.get("all", q) }
                    q["id"] = FileItem.text(id)
                    return try await line.get("children", q)
                }
                do {
                    var p: Line.Page
                    do { p = try await ask() } catch {
                        guard person, Fault.of(error).code == "away", await Starter.only.start() else { throw error }
                        p = try await ask()
                    }
                    o.v.didEnumerate(p.items.map(FileItem.init))
                    o.v.finishEnumerating(upTo: p.next.flatMap { $0.isEmpty ? nil : NSFileProviderPage(Data($0.utf8)) })
                } catch { o.v.finishEnumeratingWithError(Fault.of(error).error(item: id)) }
            }
        }

        func enumerateChanges(for o: any NSFileProviderChangeObserver, from anchor: NSFileProviderSyncAnchor) {
            let o = Loose(v: o), id = id, line = line
            let limit = min(max(o.v.suggestedBatchSize ?? 0, 200), 2000)
            run {
                do {
                    let n: Line.News = try await line.get("changes", ["anchor": String(decoding: anchor.rawValue, as: UTF8.self), "limit": "\(limit)"])
                    let mine = id == .workingSet ? n.items : n.items.filter { FileItem.id($0.parent) == id || FileItem.id($0.id) == id }
                    if !mine.isEmpty { o.v.didUpdate(mine.map(FileItem.init)) }
                    if !n.gone.isEmpty { o.v.didDeleteItems(withIdentifiers: n.gone.map(FileItem.id)) }
                    o.v.finishEnumeratingChanges(upTo: NSFileProviderSyncAnchor(Data(n.anchor.utf8)), moreComing: n.more)
                } catch { o.v.finishEnumeratingWithError(Fault.of(error).error(item: id)) }
            }
        }

        func currentSyncAnchor(completionHandler: @escaping (NSFileProviderSyncAnchor?) -> Void) {
            struct A: Decodable { var anchor: String }
            let done = Loose(v: completionHandler), line = line
            run { done.v((try? await line.get("anchor") as A).map { NSFileProviderSyncAnchor(Data($0.anchor.utf8)) }) }
        }
    }

    /// Changes the system made here and that no device has yet.
    public struct Waiting: Codable, Sendable {
        public var id: String
        public var parent: String
        public var name: String
        public var size: Int64
        public var mtime: Int64
        public var error: String

        /// nil when the system doesn't say.
        public static func all(_ location: String) async -> [Waiting]? {
            await withCheckedContinuation { c in
                guard let m = NSFileProviderManager(for: NSFileProviderDomain(identifier: .init(location), displayName: "")) else { return c.resume(returning: nil) }
                let e = m.enumeratorForPendingItems()
                e.enumerateItems(for: Reader(e) { c.resume(returning: $0) }, startingAt: NSFileProviderPage(Data()))
            }
        }

        private final class Reader: NSObject, NSFileProviderEnumerationObserver, @unchecked Sendable {
            private let e: any NSFileProviderPendingSetEnumerator
            private var done: (([Waiting]?) -> Void)?
            private var got: [Waiting] = []
            init(_ e: any NSFileProviderPendingSetEnumerator, _ done: @escaping ([Waiting]?) -> Void) { (self.e, self.done) = (e, done) }

            func didEnumerate(_ is: [any NSFileProviderItemProtocol]) {
                got += `is`.map { i in
                    let w = (i.uploadingError ?? nil)?.localizedDescription ?? ""
                    return Waiting(id: i.itemIdentifier.rawValue, parent: FileItem.text(i.parentItemIdentifier), name: i.filename, size: (i.documentSize ?? nil)?.int64Value ?? 0, mtime: i.stamp, error: w)
                }
            }
            func finishEnumerating(upTo page: NSFileProviderPage?) {
                if let page { return e.enumerateItems(for: self, startingAt: page) }
                end(got)
            }
            func finishEnumeratingWithError(_: any Error) { end(nil) }
            private func end(_ w: [Waiting]?) {
                done?(w)
                done = nil
            }
        }
    }
#endif
