import Foundation

/// A link to a file or folder, or with the mode "receive" one that takes files in.
public struct Share: Codable, Hashable, Identifiable, Sendable {
    public var id: String
    @Or public var path: String
    @Or public var dir: Bool
    /// link, collection, receive or drop
    public var mode: String
    @Or public var label: String
    @Or public var note: String
    public var created: Date
    /// 1970 for a link that doesn't end.
    public var expires: Date
    public var ends: Date? { expires.timeIntervalSince1970 > 0 ? expires : nil }
    public var takes: Bool { mode == "receive" || mode == "drop" }
    public var on: Bool { state == "active" }
    /// Only for these people, or for nobody yet.
    @Or public var limited: Bool
    @Many public var people: [String]
    @Or public var hasPassword: Bool
    @Or public var maxDownloads: Int64
    @Or public var downloads: Int64
    @Or public var revoked: Bool
    /// active, expired, revoked, used-up, missing or unavailable
    @Or public var state: String
    @Or public var url: String
    @Or public var maxBytes: Int64
    @Or public var received: Int
    @Or public var receivedBytes: Int64
    public var lastAccess: Date?
    /// How what arrives is put into folders: "", sender or day.
    @Or public var sort: String
    /// Its files go to a place of the server's own, not into a folder a person sees.
    @Or public var outside: Bool
    @Or public var items: Int
    /// offline or old, when a link that takes files doesn't work right now.
    @Or public var reach: String
    public var device: String?
    public var transfers: [Arrival]?
    /// It opens only in the owner's Tailscale network.
    @Or public var tailnet: Bool
    /// The device that has the file, for a link made on a server for another device. The path is there.
    @Or public var onDevice: String
    /// With a copy on the server, so that it opens while the device is off.
    @Or public var keep: Bool
    /// The device sends that copy itself.
    @Or public var pushed: Bool
    /// copying, waiting or failed, and nothing once it is whole.
    @Or public var copy: String
    @Or public var copyError: String
    /// It opens when the device is back.
    @Or public var waiting: Bool

    /// The device its file is on, of a link that is made on the one given.
    public func place(_ made: String) -> String { onDevice.isEmpty ? made : onDevice }
    public var opens: LinkReach { LinkReach(url, tailnet: tailnet) }
}

/// Where a link opens, as far as its address tells.
public enum LinkReach: Sendable {
    /// Only on the device that made it, in one's own network, in one's Tailscale network, or not known to be limited.
    case device, home, tailnet, anywhere

    public init(_ address: String, tailnet: Bool = false) {
        let h = (URL(string: address)?.host() ?? "").lowercased(), number = h.contains(/^[\d.]+$/)
        let home = number && h.contains(/^(10\.|192\.168\.|169\.254\.|172\.(1[6-9]|2\d|3[01])\.)/) || h.contains(":") && h.contains(/^f[cde]/)
            || !h.isEmpty && !h.contains(":") && !h.contains(".") || h.contains(/\.(local|lan|home|internal|localdomain|home\.arpa)$/) // names only the router at home knows
        self = if h == "localhost" || h == "::1" || number && h.hasPrefix("127.") { .device } else if home { .home } else if tailnet || number && h.contains(/^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./) { .tailnet } else { .anywhere }
    }
}

/// Files that someone sends to a link of the person's.
public struct Arrival: Codable, Hashable, Identifiable, Sendable {
    public var id: String
    @Or public var who: String
    /// looking, sending, waiting, paused, stopped, left or done
    @Or public var state: String
    @Or public var files: Int
    @Or public var filesDone: Int
    @Or public var bytes: Int64
    @Or public var bytesDone: Int64
    @Or public var left: Int64
    @Or public var link: String
    @Or public var speed: Int64
    @Or public var failed: Int
    /// The names the files have here, the first few.
    @Many public var saved: [String]
    public var started: Date?
    public var updated: Date?
    public var running: Bool { ["looking", "sending", "waiting", "paused"].contains(state) }
}

/// What a new link is, or what changes on one. What is nil stays, or is as usual there.
public struct ShareChange: Codable, Sendable {
    public var path: String?
    public var mode: String?
    public var label: String?
    public var note: String?
    public var expiresAt: Date?
    /// -1 for a link that doesn't end.
    public var expiresHours: Double?
    public var password: String?
    /// The email addresses of those who can open it. Without them it is whoever has the link.
    public var people: [String]?
    /// Whoever has the link can open it again.
    public var anyone: Bool?
    /// Sends them the link, where the server has mail.
    public var mailPeople: Bool?
    public var maxDownloads: Int64?
    public var maxBytes: Int64?
    public var sort: String?
    /// The end of the address, when the person chose one.
    public var slug: String?
    /// With another path: what has arrived goes there too.
    public var move: Bool?
    public var revoked: Bool?
    /// On a server that leads to other devices: the one that has what is at path.
    public var device: String?
    /// With a copy on that server.
    public var keep: Bool?
    public init() {}
}

/// What links made on a device can do, as it says before one is made.
public struct LinkPowers: Codable, Equatable, Sendable {
    @Many public var providers: [LinkPeople.Provider]
    @Or public var mail: Bool
    /// They can lead to the other devices of the account.
    @Or public var devices: Bool
    /// What they begin with. An older version doesn't say it.
    @Or public var address: String
    @Or public var tailnet: Bool
    public init() {
        providers = []
        mail = false
        devices = false
        address = ""
        tailnet = false
    }

    /// Nil where links are for whoever has them.
    public var people: LinkPeople? { providers.isEmpty ? nil : LinkPeople(providers: providers, mail: mail) }
    public var opens: LinkReach { LinkReach(address, tailnet: tailnet) }
}

/// What a device can do about links for certain people.
public struct LinkPeople: Codable, Equatable, Sendable {
    public struct Provider: Codable, Equatable, Sendable { public var id: String }
    /// google, apple: what people prove their address with. None, and links can't be limited.
    @Many public var providers: [Provider]
    @Or public var mail: Bool
    public init(providers: [Provider], mail: Bool) {
        self.providers = providers
        self.mail = mail
    }

    /// The list with what was typed or pasted: one address or several.
    public static func adding(_ typed: String, to list: [String]) throws(NetsplineError) -> [String] {
        var out = list
        for a in typed.split(whereSeparator: { $0.isWhitespace || ",;<>".contains($0) }) {
            guard a.wholeMatch(of: /[^@"()]+@[^@"()]+\.[^@"()]+/) != nil else { throw NetsplineError("“\(a)” isn’t an email address") }
            if !out.contains(a.lowercased()) { out.append(a.lowercased()) }
        }
        return out
    }
}

public struct Receives: Codable, Sendable {
    @Many public var receives: [Share]
    @Many public var missing: [String]
}

public struct LinkEvent: Codable, Hashable, Sendable {
    public var ts: Date
    /// view, download, zip, upload, incomplete, password-fail, refused, mailed, mail-failed
    public var kind: String
    /// The address someone proved.
    @Or public var who: String
    @Or public var ip: String
    @Or public var detail: String
}

extension Netspline {
    /// The links made on a device, or those that work for one path there or on another device.
    public func shares(_ device: String, of path: String? = nil, on other: String? = nil) async throws -> [Share] {
        try await call("GET", on(device, "shares"), query: [("path", path), ("active", path == nil ? nil : "1"), ("device", other == device ? nil : other)], as: [Share]?.self) ?? []
    }
    /// Makes a link on a device to what is there, or on the server to what is on another device.
    public func makeLink(_ device: String, _ path: String, on other: String? = nil, _ how: ShareChange = ShareChange()) async throws -> Share {
        var x = how
        (x.path, x.mode, x.device) = (path, "link", other == device ? nil : other)
        if x.device == nil { x.keep = nil }
        return try await call("POST", on(device, "shares"), body: x)
    }
    /// A link through which others send files into the folder at path.
    public func receive(_ device: String, into path: String, _ how: ShareChange) async throws -> Share {
        var x = how
        (x.path, x.mode) = (path, x.password == nil && x.people == nil ? "receive" : "drop")
        return try await call("POST", on(device, "shares"), body: x)
    }
    /// Nil where links are for whoever has them: no Google or Apple sign-in there, or an older version.
    public func linkPeople(_ device: String) async -> LinkPeople? {
        try? await linkPowers(device).people
    }
    /// Throws where the device doesn't answer. An older version answers that it doesn't know.
    public func linkPowers(_ device: String) async throws -> LinkPowers {
        do { return try await call("GET", on(device, "shares/people")) } catch let e as NetsplineError where !e.away && e.status > 0 { return LinkPowers() }
    }
    public func change(_ device: String, _ share: String, _ how: ShareChange) async throws -> Share { try await call("PATCH", on(device, "shares/\(share)"), body: how) }
    /// uploads: also what was sent to it, where that has a folder of its own.
    public func deleteLink(_ device: String, _ share: String, uploads: Bool = false) async throws { try await act("DELETE", on(device, "shares/\(share)"), query: [("purge", uploads ? "1" : nil)]) }
    /// The links that take files on one device. They have a list of their own.
    public func receives(_ device: String) async throws -> [Share] {
        struct Said: Codable { @Many var receives: [Share] }
        return try await call("GET", on(device, "receives"), query: [("drops", "1")], as: Said.self).receives
    }
    public func events(_ device: String, _ share: String, limit: Int = 200) async throws -> [LinkEvent] {
        try await call("GET", on(device, "shares/\(share)/events"), query: [("limit", String(limit))], as: [LinkEvent]?.self) ?? []
    }
    public func qrCode(_ device: String, _ share: String, size: Int = 480) async throws -> Data {
        let a = try await wire.send(Request("GET", on(device, "shares/\(share)/qr.png"), query: [("size", String(size))]))
        let d = try await a.data()
        guard a.status == 200 else { throw Self.error(a.status, d) }
        return d
    }
    /// The links that take files, on all devices.
    public func receives() async throws -> Receives { try await call("GET", "/api/app/receives") }
    /// pause, resume or stop
    public func setArrival(_ device: String, _ share: String, _ transfer: String, _ action: String) async throws {
        try await act("POST", on(device, "receives/\(share)/transfers/\(transfer)"), body: ["action": action])
    }
}
