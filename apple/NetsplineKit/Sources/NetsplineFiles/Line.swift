#if os(macOS)
    import CryptoKit
    import FileProvider
    import Foundation

    /// A sentence from the program about what went wrong, and what it means for the system.
    public struct Fault: Error, Codable, Equatable, LocalizedError, Sendable {
        public var error: String
        public var code: String
        public init(_ error: String, _ code: String) { (self.error, self.code) = (error, code) }
        public var errorDescription: String? { error }

        /// Nobody answers at the address, or none is known yet.
        static let away = Fault("Netspline isn’t running on this Mac. Open Netspline to get files that aren’t here yet.", "away")

        static func of(_ e: any Error) -> Fault {
            if let f = e as? Fault { return f }
            if (e as? URLError)?.code == .cancelled, !Task.isCancelled { return away } // the certificate is another one
            if e is CancellationError || (e as? URLError)?.code == .cancelled || (e as? CocoaError)?.code == .userCancelled { return Fault("Stopped.", "canceled") }
            if let u = e as? URLError, [.cannotConnectToHost, .networkConnectionLost, .notConnectedToInternet, .timedOut, .serverCertificateUntrusted, .serverCertificateHasUnknownRoot, .serverCertificateHasBadDate, .serverCertificateNotYetValid, .secureConnectionFailed, .userCancelledAuthentication].contains(u.code) { return away }
            let n = e as NSError
            if n.domain == NSCocoaErrorDomain, n.code == NSFileWriteOutOfSpaceError { return Fault("There isn’t enough free space on this Mac.", "herefull") }
            return Fault(e.localizedDescription, "again")
        }

        /// The error the system understands. It retries what isn't one of a few that it waits with.
        public func error(item: NSFileProviderItemIdentifier? = nil, parent: NSFileProviderItemIdentifier? = nil) -> NSError {
            let said: [String: Any] = [NSLocalizedDescriptionKey: error, NSLocalizedFailureReasonErrorKey: error]
            func files(_ c: NSFileProviderError.Code) -> NSError { NSError(domain: NSFileProviderErrorDomain, code: c.rawValue, userInfo: said) }
            func cocoa(_ c: Int) -> NSError { NSError(domain: NSCocoaErrorDomain, code: c, userInfo: said) }
            switch code {
            case "away", "offline": return files(.serverUnreachable)
            case "missing": return item.map { NSError.fileProviderErrorForNonExistentItem(withIdentifier: $0) as NSError } ?? files(.noSuchItem)
            case "noparent": return parent.map { NSError.fileProviderErrorForNonExistentItem(withIdentifier: $0) as NSError } ?? files(.noSuchItem)
            case "denied": return cocoa(NSFileReadNoPermissionError)
            case "readonly", "refused": return files(.cannotSynchronize)
            case "space": return files(.insufficientQuota)
            case "herefull": return cocoa(NSFileWriteOutOfSpaceError)
            case "full": return files(.directoryNotEmpty)
            case "junk": return files(.excludedFromSync)
            case "expired": return files(.syncAnchorExpired)
            case "conflict": return files(.localVersionConflictingWithServer)
            case "canceled": return cocoa(NSUserCancelledError)
            default: return NSError(domain: NSCocoaErrorDomain, code: NSXPCConnectionReplyInvalid, userInfo: said.merging([NSUnderlyingErrorKey: NSError(domain: "com.netspline.files", code: 1, userInfo: said)]) { a, _ in a })
            }
        }
    }

    /// The calls to the program next to the app.
    struct Line: Sendable {
        var access: @Sendable () -> Access?
        init(_ access: @escaping @Sendable () -> Access? = { Access.now() }) { self.access = access }

        private static let web: URLSession = {
            let c = URLSessionConfiguration.ephemeral
            c.connectionProxyDictionary = [:]
            c.timeoutIntervalForRequest = 300
            c.timeoutIntervalForResource = 7 * 24 * 3600
            c.httpMaximumConnectionsPerHost = 64
            return URLSession(configuration: c, delegate: Pinned(), delegateQueue: nil)
        }()

        /// Talks to the program whose certificate the app told of, and to nobody else.
        private final class Pinned: NSObject, URLSessionDelegate, Sendable {
            func urlSession(_: URLSession, didReceive c: URLAuthenticationChallenge, completionHandler done: @escaping @Sendable (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
                guard c.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust, let t = c.protectionSpace.serverTrust, let a = Access.now(), c.protectionSpace.port == a.address.port,
                      let leaf = (SecTrustCopyCertificateChain(t) as? [SecCertificate])?.first, SHA256.hash(data: SecCertificateCopyData(leaf) as Data).map({ String(format: "%02x", $0) }).joined() == a.pin else { return done(.cancelAuthenticationChallenge, nil) }
                done(.useCredential, URLCredential(trust: t))
            }
        }

        struct Page: Decodable { var items: [Row]; var next: String? }
        struct News: Decodable { var items: [Row]; var gone: [String]; var anchor: String; var more: Bool }
        struct Outcome: Decodable, Sendable { var item: Row?; var other: Bool? }
        struct Change: Encodable {
            var id: String?, parent: String?, name: String?, base: String?, extra: String?
            var dir: Bool?, all: Bool?, strict: Bool?, begin: Bool?, end: Bool?
            var content: Int64?, mtime: Int64?
        }

        private func request(_ method: String, _ path: String, _ q: [String: String]) throws -> URLRequest {
            guard let a = access() else { throw Fault.away }
            var u = a.address.appending(path: path)
            if !q.isEmpty { u.append(queryItems: q.sorted { $0.key < $1.key }.map { URLQueryItem(name: $0.key, value: $0.value) }) }
            var r = URLRequest(url: u)
            r.httpMethod = method
            r.setValue("Bearer " + a.secret, forHTTPHeaderField: "Authorization")
            return r
        }

        private func check(_ x: URLResponse, _ d: Data) throws {
            switch (x as? HTTPURLResponse)?.statusCode ?? 0 {
            case 200: return
            case 403: throw Fault.away // someone else has the port now, or the secret is an old one
            default: throw (try? JSONDecoder().decode(Fault.self, from: d)) ?? Fault("Netspline didn’t answer as expected.", "again")
            }
        }

        func get<T: Decodable>(_ path: String, _ q: [String: String] = [:]) async throws -> T {
            let (d, x) = try await Self.web.data(for: request("GET", path, q))
            try check(x, d)
            return try JSONDecoder().decode(T.self, from: d)
        }

        func data(_ path: String, _ q: [String: String]) async throws -> Data {
            let (d, x) = try await Self.web.data(for: request("GET", path, q))
            try check(x, d)
            return d
        }

        func post(_ path: String, _ body: some Encodable) async throws -> Data {
            var r = try request("POST", path, [:])
            r.httpBody = try JSONEncoder().encode(body)
            let (d, x) = try await Self.web.data(for: r)
            try check(x, d)
            return d
        }

        /// Hands the content of a file over and returns its number.
        func take(_ f: URL) async throws -> Int64 {
            struct Taken: Decodable { var content: Int64 }
            let size = try f.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
            var r = try request("POST", "take", [:])
            r.setValue("\(size)", forHTTPHeaderField: "Content-Length")
            let (d, x) = size == 0 ? try await Self.web.upload(for: r, from: Data()) : try await Self.web.upload(for: r, fromFile: f)
            try check(x, d)
            return try JSONDecoder().decode(Taken.self, from: d).content
        }

        /// A change that may take long: it says how far it is, and at the end what came of it.
        func change(_ path: String, _ body: Change, _ progress: @Sendable (Int64) -> Void = { _ in }) async throws -> Outcome {
            struct Said: Decodable { var sent: Int64?; var item: Row?; var other: Bool?; var error: String?; var code: String? }
            var r = try request("POST", path, [:])
            r.httpBody = try JSONEncoder().encode(body)
            let (bytes, x) = try await Self.web.bytes(for: r)
            try check(x, Data())
            for try await l in bytes.lines {
                let s = try JSONDecoder().decode(Said.self, from: Data(l.utf8))
                if let e = s.error { throw Fault(e, s.code ?? "again") }
                if let i = s.item { return Outcome(item: i, other: s.other) }
                if let n = s.sent { progress(n) }
            }
            throw Fault.away // the program ended in the middle
        }

        static func withoutLinks(_ u: URL) throws {
            let all = FileManager.default.enumerator(at: u, includingPropertiesForKeys: [.isSymbolicLinkKey])
            while let x = all?.nextObject() as? URL { if try x.resourceValues(forKeys: [.isSymbolicLinkKey]).isSymbolicLink == true { throw Fault.link } }
        }

        func package(_ c: Change) async throws -> Outcome { try JSONDecoder().decode(Outcome.self, from: try await post("package", c)) }

        /// Fetches a package with all that is in it.
        func whole(_ id: String, _ to: URL, scratch: URL, _ progress: @escaping @Sendable (Int64) -> Void) async throws {
            let m = FileManager.default
            try m.createDirectory(at: to, withIntermediateDirectories: true)
            var after = ""
            repeat {
                let p: Page = try await get("children", ["id": id].merging(after.isEmpty ? [:] : ["after": after]) { a, _ in a })
                for i in p.items {
                    try Task.checkCancellation()
                    let at = to.appending(path: i.name)
                    if i.dir == true {
                        try await whole(i.id, at, scratch: scratch, progress)
                        continue
                    }
                    let (f, r) = try await content(i.id, into: scratch) { _ in }
                    try m.moveItem(at: f, to: at)
                    var a: [FileAttributeKey: Any] = [.modificationDate: Date(timeIntervalSince1970: Double(r.mtime) / 1000)]
                    if FileItem(r).fileSystemFlags.contains(.userExecutable) { a[.posixPermissions] = 0o700 }
                    try? m.setAttributes(a, ofItemAtPath: at.path)
                    progress(r.size)
                }
                after = p.next ?? ""
            } while !after.isEmpty
        }

        /// Makes a folder on another device the same as one here. The system hands over a package,
        /// such as an app or a document of Pages, as a whole.
        func mirror(_ here: URL, _ id: String) async throws {
            var there: [String: Row] = [:], after = ""
            repeat {
                let p: Page = try await get("children", ["id": id].merging(after.isEmpty ? [:] : ["after": after]) { a, _ in a })
                for i in p.items { there[i.name.precomposedStringWithCanonicalMapping] = i }
                after = p.next ?? ""
            } while !after.isEmpty
            let keys: Set<URLResourceKey> = [.isDirectoryKey, .isSymbolicLinkKey, .fileSizeKey, .contentModificationDateKey]
            for u in try FileManager.default.contentsOfDirectory(at: here, includingPropertiesForKeys: Array(keys)) {
                try Task.checkCancellation()
                let v = try u.resourceValues(forKeys: keys), name = u.lastPathComponent, dir = v.isDirectory == true
                var old = there.removeValue(forKey: name.precomposedStringWithCanonicalMapping)
                if v.isSymbolicLink == true { throw Fault.link }
                if let o = old, (o.dir == true) != dir {
                    _ = try await post("remove", Change(id: o.id, all: true))
                    old = nil
                }
                do {
                    if dir {
                        var i = old
                        if i == nil { i = try await change("create", Change(parent: id, name: name, dir: true)).item }
                        if let i { try await mirror(u, i.id) }
                        continue
                    }
                    let stamp = Int64((v.contentModificationDate ?? .now).timeIntervalSince1970 * 1000)
                    if let o = old {
                        if o.size == Int64(v.fileSize ?? 0), o.mtime == stamp { continue }
                        _ = try await change("replace", Change(id: o.id, base: o.version, content: try await take(u), mtime: stamp))
                    } else {
                        var e = Extra() // or an app wouldn't start after it was fetched again
                        if FileManager.default.isExecutableFile(atPath: u.path) { e.flags = NSFileProviderFileSystemFlags([.userReadable, .userWritable, .userExecutable]).rawValue }
                        _ = try await change("create", Change(parent: id, name: name, extra: e.text, content: try await take(u), mtime: stamp))
                    }
                } catch let f as Fault where f.code == "junk" { continue }
            }
            for o in there.values { _ = try await post("remove", Change(id: o.id, all: true)) }
        }

        /// Fetches a file into a new one in folder.
        func content(_ id: String, into folder: URL, _ progress: @escaping @Sendable (Int64) -> Void) async throws -> (URL, Row) {
            let (f, x) = try await Self.web.download(for: request("GET", "content", ["id": id]), delegate: Watch(progress))
            let h = x as? HTTPURLResponse
            guard h?.statusCode == 200 else {
                try check(x, (try? Data(contentsOf: f)) ?? Data())
                throw Fault.away
            }
            let to = folder.appending(path: UUID().uuidString)
            do { try FileManager.default.moveItem(at: f, to: to) } catch {
                try? FileManager.default.removeItem(at: f)
                throw error
            }
            guard let i = h?.value(forHTTPHeaderField: "X-Item").flatMap({ Data(base64Encoded: $0) }), let row = try? JSONDecoder().decode(Row.self, from: i) else { throw Fault("Netspline didn’t answer as expected.", "again") }
            return (to, row)
        }

        private final class Watch: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
            private let progress: @Sendable (Int64) -> Void
            private var watching: NSKeyValueObservation?
            init(_ progress: @escaping @Sendable (Int64) -> Void) { self.progress = progress }
            func urlSession(_: URLSession, didCreateTask t: URLSessionTask) { watching = t.observe(\.countOfBytesReceived) { [progress] t, _ in progress(t.countOfBytesReceived) } }
        }
    }
#endif
