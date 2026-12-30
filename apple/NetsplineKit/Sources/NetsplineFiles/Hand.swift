#if os(macOS)
    import Foundation
    import FileProvider

    /// What the app tells the extension: where the program next to the app answers, the secret it
    /// asks for, and the hash of its certificate, so that the secret and files go to nobody else.
    /// All are new each time the program starts.
    @objc public protocol Hand {
        func use(_ address: String, secret: String, pin: String, done: @escaping @Sendable () -> Void)
    }

    public let handService = NSFileProviderServiceName("com.netspline.files.hand")

    /// The way to the program. It is kept in the extension's own container, because the system
    /// ends and starts the extension as it likes.
    public struct Access: Codable, Equatable, Sendable {
        public var address: URL
        public var secret: String
        public var pin: String

        static let place = URL.applicationSupportDirectory.appending(path: "access.json")

        static func now() -> Access? { (try? Data(contentsOf: place)).flatMap { try? JSONDecoder().decode(Self.self, from: $0) } }

        func keep() {
            let m = FileManager.default
            try? m.createDirectory(at: Self.place.deletingLastPathComponent(), withIntermediateDirectories: true)
            guard let d = try? JSONEncoder().encode(self) else { return }
            try? d.write(to: Self.place, options: .atomic)
            try? m.setAttributes([.posixPermissions: 0o600], ofItemAtPath: Self.place.path)
        }
    }

    /// Who may talk to whom: when this is signed by a team, only that team's app or extension.
    public enum Team {
        public static func requirement(_ identifier: String) -> String? {
            var me: SecCode?, still: SecStaticCode?, info: CFDictionary?
            guard SecCodeCopySelf([], &me) == errSecSuccess, let me, SecCodeCopyStaticCode(me, [], &still) == errSecSuccess, let still,
                  SecCodeCopySigningInformation(still, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess,
                  let team = (info as? [String: Any])?[kSecCodeInfoTeamIdentifier as String] as? String, !team.isEmpty else { return nil }
            return text(team, identifier)
        }

        /// The connection ends the program when it can't read this, so a test does. mac-check.sh in
        /// desktop/package asks the same of a release.
        static func text(_ team: String, _ identifier: String) -> String { "anchor apple generic and certificate leaf[subject.OU] = \"\(team)\" and identifier \"\(identifier)\"" }
    }

    final class HandSource: NSObject, NSFileProviderServiceSource, NSXPCListenerDelegate, Hand, @unchecked Sendable {
        private let listener = NSXPCListener.anonymous()
        private let app: String

        /// app is the bundle identifier of the app this extension is in.
        init(app: String) {
            self.app = app
            super.init()
            listener.delegate = self
            listener.resume()
        }

        var serviceName: NSFileProviderServiceName { handService }
        var isRestricted: Bool { true }
        func makeListenerEndpoint() throws -> NSXPCListenerEndpoint { listener.endpoint }
        func end() { listener.invalidate() }

        func listener(_: NSXPCListener, shouldAcceptNewConnection c: NSXPCConnection) -> Bool {
            if let r = Team.requirement(app) { c.setCodeSigningRequirement(r) }
            c.exportedInterface = NSXPCInterface(with: Hand.self)
            c.exportedObject = self
            c.resume()
            return true
        }

        func use(_ address: String, secret: String, pin: String, done: @escaping @Sendable () -> Void) {
            if let u = URL(string: address), u.host() == "127.0.0.1" { Access(address: u, secret: secret, pin: pin).keep() }
            done()
        }
    }
#endif
