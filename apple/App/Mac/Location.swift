#if os(macOS)
    import AppKit
    import FileProvider
    import NetsplineFiles
    import NetsplineKit
    import os

    private let log = Logger(subsystem: "com.netspline.files", category: "app")

    /// Netspline under Locations in Finder. The system keeps the files and asks the extension
    /// about them; this adds the location, takes it away, and tells the extension where the
    /// program next to the app answers.
    @MainActor @Observable final class FinderLocation: NetsplineKit.Location {
        /// The person has let Finder show it. The system asks for that once.
        private(set) var enabled = true
        private(set) var on = false
        @ObservationIgnored private var path: URL?
        @ObservationIgnored private var watching: [any NSObjectProtocol] = []
        @ObservationIgnored private var report: (@Sendable (Data) -> Void)?
        @ObservationIgnored private var asking = false
        @ObservationIgnored private var told: LocationAsk?
        @ObservationIgnored private var mended = Date.distantPast
        @ObservationIgnored private var again: Task<Void, Never>?

        private static let id = NSFileProviderDomainIdentifier("main")
        private static let list = "finderList"

        private var domain: NSFileProviderDomain {
            let d = NSFileProviderDomain(identifier: Self.id, displayName: "") // Finder shows the name of the app
            d.supportsSyncingTrash = false // what is deleted goes to the trash of the device it was on
            return d
        }

        private func there() async throws -> NSFileProviderDomain? { try await NSFileProviderManager.domains().first { $0.identifier == Self.id } }

        /// Right after the app was installed the system may not know the extension yet.
        private func known<T: Sendable>(_ f: @MainActor () async throws -> T) async throws -> T {
            for n in 0..<60 {
                do { return try await f() } catch where Self.unknown(error) {
                    if n == 4 { register() }
                    try await Task.sleep(for: .milliseconds(500))
                }
            }
            return try await f()
        }

        private static func unknown(_ e: any Error) -> Bool { (e as? NSFileProviderError).map { [.providerNotFound, .applicationExtensionNotFound].contains($0.code) } ?? false }

        /// The system started the extension of another copy of the app, one that isn't signed as this one.
        private static func other(_ e: any Error) -> Bool { (e as NSError).domain == NSCocoaErrorDomain && (e as NSError).code == NSXPCConnectionCodeSigningRequirementFailure }

        private func register() {
            guard let x = Bundle.main.builtInPlugInsURL?.appending(path: "NetsplineFiles.appex") else { return }
            _ = try? Process.run(URL(filePath: "/usr/bin/pluginkit"), arguments: ["-a", x.path])
        }

        func set(_ on: Bool, _ l: LocationAsk) async throws -> LocationAnswer { on ? try await add(l) : try await remove() }

        /// Tells the extension the way, and brings the location back if the system switched it off.
        private func reach(_ l: LocationAsk, had: Bool) async throws {
            let m = NSFileProviderManager(for: domain)!
            // Until then the extension of one that was disconnected can't be reached.
            if had { try? await m.reconnect() }
            do { try await hand(l, new: !had) } catch where had {
                // The system starts all of its locations anew whenever an app was installed or
                // opened. If the old one took too long to end, it switched this one off, and being
                // told of the extension again makes it start once more.
                log.error("the location is there and doesn't answer, so the system is told of it again: \(error.localizedDescription, privacy: .public)")
                register()
                try await Task.sleep(for: .seconds(3))
                try? await m.reconnect()
                do { try await hand(l, new: false) } catch {
                    log.error("it still doesn't answer, so it is added again: \(error.localizedDescription, privacy: .public)")
                    try await known { try await NSFileProviderManager.add(domain) }
                    try await hand(l, new: false)
                }
            }
            told = l
        }

        /// The system can switch it off while the app runs, too.
        private func mend(_ e: any Error) {
            guard on, let told, mended.timeIntervalSinceNow < -60 else { return }
            mended = .now
            log.error("the system doesn't take what it is told: \(e.localizedDescription, privacy: .public)")
            Task {
                do {
                    try await reach(told, had: true)
                    insist()
                } catch { log.error("it can't be brought back: \(error.localizedDescription, privacy: .public)") }
            }
        }

        /// Says that it can go on. What the system tried a moment before still fails after this, and
        /// what is told while it starts the location anew is lost: the new one can even go by an
        /// older note that it is disconnected. So it hears it a few times.
        private func insist() {
            again?.cancel()
            again = Task {
                for s in [0, 1, 3, 6, 10, 20, 40] {
                    try? await Task.sleep(for: .seconds(s))
                    guard !Task.isCancelled, on else { return }
                    try? await NSFileProviderManager(for: domain)?.reconnect()
                    await heard("again")
                    await heard("changed")
                }
            }
        }

        private func add(_ l: LocationAsk) async throws -> LocationAnswer {
            var had = true, left: String?
            do {
                had = try await known { try await there() != nil }
                if had, UserDefaults.standard.string(forKey: Self.list) != l.list {
                    // what the system knows of the files is of no use without the program's list
                    left = try await remove().path
                    had = false
                }
                // Adding one that is there makes the system open its list again while it still has it
                // open. Now and then it can't, and then it shows nothing until minutes later.
                if !had { try await known { try await NSFileProviderManager.add(domain) } }
                let m = NSFileProviderManager(for: domain)!
                try await reach(l, had: had)
                path = try await m.getUserVisibleURL(for: .rootContainer)
                UserDefaults.standard.set(l.list, forKey: Self.list)
                on = true
                await look()
                watch()
                insist()
                return LocationAnswer(path: path?.path(percentEncoded: false), left: left)
            } catch {
                let why = Self.why(error)
                if had { throw NetsplineError("Finder can’t show Netspline right now. \(why)") } // it stays, with what is in it
                if (try? await there()) != nil { _ = try? await remove() }
                return LocationAnswer(left: left, unable: true, why: why)
            }
        }

        private static func why(_ e: any Error) -> String {
            if other(e) { return "Another copy of Netspline is on this Mac. Remove it, then open this one again." }
            return switch (e as? NSFileProviderError)?.code {
            case .providerTranslocated: "Move Netspline to the Applications folder and open it there."
            case .olderExtensionVersionRunning, .newerExtensionVersionFound: "Another version of Netspline is on this Mac. Remove it, then restart the Mac."
            case .providerNotFound, .applicationExtensionNotFound: "A part of the app is missing. Install it again."
            default: "The Mac says: \(e.localizedDescription)"
            }
        }

        /// The extension may have to be started for this, which takes a moment after it was installed.
        /// The system can also lose sight of a new one for longer, although it took the location. Then
        /// it is told of it again, and a location that has no files yet is made once more.
        private func hand(_ l: LocationAsk, new: Bool) async throws {
            var last: any Error = NetsplineError("The extension didn’t answer")
            for n in 0..<80 {
                do {
                    guard let m = NSFileProviderManager(for: domain), let s = try await m.service(named: handService, for: .rootContainer) else { throw last }
                    let c = try await s.fileProviderConnection()
                    if let r = Team.requirement((Bundle.main.bundleIdentifier ?? "") + ".files") { c.setCodeSigningRequirement(r) }
                    c.remoteObjectInterface = NSXPCInterface(with: Hand.self)
                    c.resume()
                    defer { c.invalidate() }
                    return try await withCheckedThrowingContinuation { k in
                        let once = Once(k)
                        // Both are called on a queue of the connection. Without @Sendable they would
                        // belong to the main thread, and the app would end when they are called.
                        let h = c.remoteObjectProxyWithErrorHandler { @Sendable in once.end($0) } as? any Hand
                        h?.use(l.url ?? "", secret: l.secret ?? "", pin: l.pin ?? "") { @Sendable in once.end(nil) }
                    }
                } catch {
                    last = error
                    let unknown = Self.unknown(error)
                    if n >= 20, !unknown { throw error }
                    if unknown, n == 8 || n == 40 { register() }
                    if unknown, n == 24, new {
                        log.error("the extension isn't known, so the location is made again")
                        _ = try? await NSFileProviderManager.remove(domain, mode: .removeAll)
                        try? await NSFileProviderManager.add(domain)
                    }
                    try await Task.sleep(for: .milliseconds(500))
                }
            }
            throw last
        }

        private nonisolated final class Once: @unchecked Sendable {
            private let lock = NSLock()
            private var k: CheckedContinuation<Void, any Error>?
            init(_ k: CheckedContinuation<Void, any Error>) { self.k = k }
            func end(_ e: (any Error)?) {
                let k = lock.withLock {
                    defer { self.k = nil }
                    return self.k
                }
                if let e { k?.resume(throwing: e) } else { k?.resume() }
            }
        }

        /// Takes it away. If something wasn't sent yet, the system leaves the files in a folder.
        private func remove() async throws -> LocationAnswer {
            on = false
            UserDefaults.standard.removeObject(forKey: Self.list)
            guard let d = try await there() else { return LocationAnswer() }
            let left = try await NSFileProviderManager.remove(d, mode: .preserveDirtyUserData)
            guard let left, FileManager.default.fileExists(atPath: left.path) else { return LocationAnswer() }
            return LocationAnswer(path: left.path(percentEncoded: false).replacing(/\/$/, with: "")) // the program sorts what is in it
        }

        func heard(_ what: String) async {
            guard on, let m = NSFileProviderManager(for: domain) else { return }
            switch what {
            case "changed": do { try await m.signalEnumerator(for: .workingSet) } catch { mend(error) }
            case "back": try? await m.signalErrorResolved(NSFileProviderError(.serverUnreachable))
            case "again": for c in [NSFileProviderError.serverUnreachable, .insufficientQuota, .cannotSynchronize] { try? await m.signalErrorResolved(NSFileProviderError(c)) }
            case "space": try? await m.signalErrorResolved(NSFileProviderError(.insufficientQuota))
            default: break
            }
        }

        /// The app ends, and with it the program that has the files. Finder says so in its window.
        func pause() async {
            again?.cancel()
            guard on, let m = NSFileProviderManager(for: domain) else { return }
            try? await m.disconnect(reason: "Open Netspline to see new files and to get those that aren’t on this Mac.", options: .temporary)
        }

        private func watch() {
            guard watching.isEmpty else { return }
            func on(_ n: Notification.Name, _ f: @escaping @MainActor () async -> Void) {
                watching.append(NotificationCenter.default.addObserver(forName: n, object: nil, queue: .main) { _ in Task { await f() } })
            }
            on(.fileProviderDomainDidChange) { [weak self] in await self?.look() }
            on(.fileProviderPendingSetDidChange) { [weak self] in await self?.count() }
            Task { await count() }
        }

        func waiting(_ f: @escaping @Sendable (Data) -> Void) { report = f }

        /// Tells the program what waits to be sent, and again until nothing does.
        private func count() async {
            guard !asking else { return }
            asking = true
            defer { asking = false }
            var last: Data?
            while on, let all = await Waiting.all(Self.id.rawValue), let d = try? JSONEncoder().encode(all) {
                if d != last { report?(d) }
                last = d
                if all.isEmpty { return }
                try? await Task.sleep(for: .seconds(3))
            }
        }

        private func look() async { if let d = try? await there() { enabled = d.userEnabled } }

        func show() { if let path { NSWorkspace.shared.open(path) } }
    }
#endif
