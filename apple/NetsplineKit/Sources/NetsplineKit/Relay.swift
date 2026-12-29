import Foundation
import Network

/// Lets the system's player open a film it has no reader for, such as an MKV. The device that
/// has the film sends the same pictures and sounds in pieces (/api/media), and the player takes
/// them as HLS. It fetches such pieces over HTTP only, so this answers it on this device, at an
/// address that other devices can't reach and that nobody else here can guess, for as long as
/// the film is open.
public final class Relay: @unchecked Sendable {
    private let calls: Netspline
    private let device: String
    private let path: String
    private let master: String
    private let reel: Reel
    private let beside: [[Subtitle]]
    /// What it doesn't play of the sound, such as "DTS", when there is no other.
    public let silent: String?

    private let key = (0..<4).map { _ in String(UInt64.random(in: .min ... .max), radix: 36) }.joined()
    private let line = DispatchQueue(label: "com.netspline.relay")
    private var listener: NWListener? // on line, like the rest
    private var port: NWEndpoint.Port?
    private var open: [ObjectIdentifier: NWConnection] = [:]
    private var ended = false
    private var waiting: CheckedContinuation<URL, any Error>?

    /// Nil when there is nothing in it that `plays` says yes to. range is that of the picture's
    /// brightness, SDR when it is empty.
    public init?(_ calls: Netspline, _ device: String, _ path: String, _ reel: Reel, range: String = "", beside: [(name: String, lines: [Subtitle])] = [], plays: (String) -> Bool) {
        guard let m = reel.master(range: range, beside: beside.map(\.name), plays: plays) else { return nil }
        (self.calls, self.device, self.path, self.reel, self.beside) = (calls, device, path, reel, beside.map(\.lines))
        (master, silent) = (m.text, m.silent)
    }

    deinit { listener?.cancel() }

    /// The address for the player.
    public func start() async throws -> URL {
        try await withCheckedThrowingContinuation { c in
            line.async { [self] in
                waiting = c
                listen()
            }
        }
    }

    public func stop() {
        line.async { [self] in
            ended = true
            listener?.cancel()
            listener = nil
            open.values.forEach { $0.cancel() }
            open = [:]
            waiting?.resume(throwing: CancellationError())
            waiting = nil
        }
    }

    private func listen() {
        guard !ended else { return }
        let p = NWParameters.tcp
        p.requiredLocalEndpoint = .hostPort(host: .ipv4(.loopback), port: port ?? .any)
        p.allowLocalEndpointReuse = true
        do {
            let l = try NWListener(using: p)
            l.stateUpdateHandler = { [weak self, weak l] s in
                guard let self, let l, l === listener else { return }
                switch s {
                case .ready:
                    port = l.port
                    waiting?.resume(returning: URL(string: "http://127.0.0.1:\(l.port!.rawValue)/\(key)/film.m3u8")!)
                    waiting = nil
                case .failed(let e):
                    l.cancel()
                    listener = nil
                    if let w = waiting {
                        waiting = nil
                        return w.resume(throwing: e)
                    }
                    line.asyncAfter(deadline: .now() + 0.3) { [weak self] in self?.listen() } // the system took it while the app was suspended
                default: break
                }
            }
            l.newConnectionHandler = { [weak self] c in self?.take(c) }
            listener = l
            l.start(queue: line)
        } catch {
            waiting?.resume(throwing: error)
            waiting = nil
        }
    }

    private func take(_ c: NWConnection) {
        open[ObjectIdentifier(c)] = c
        c.stateUpdateHandler = { [weak self, weak c] s in
            guard let c else { return }
            switch s {
            case .failed, .cancelled:
                self?.open[ObjectIdentifier(c)] = nil
                c.cancel()
            default: break
            }
        }
        c.start(queue: line)
        read(c, Data())
    }

    private func read(_ c: NWConnection, _ had: Data) {
        c.receive(minimumIncompleteLength: 1, maximumLength: 16 << 10) { [weak self] d, _, done, e in
            guard let self else { return c.cancel() }
            let all = had + (d ?? Data())
            if let end = all.firstRange(of: Data("\r\n\r\n".utf8)) {
                let head = String(decoding: all[..<end.lowerBound], as: UTF8.self), rest = Data(all[end.upperBound...])
                let work = Task { [weak self] in
                    guard let self else { return c.cancel() }
                    let out = await answer(head)
                    c.send(content: out, completion: .contentProcessed { [weak self] e in
                        guard e == nil, let self else { return c.cancel() }
                        read(c, rest)
                    })
                }
                _ = work
            } else if done || e != nil || all.count > 32 << 10 { c.cancel() } else { read(c, all) }
        }
    }

    /// Everything the player may ask for.
    func answer(_ head: String) async -> Data {
        let first = (head.split(whereSeparator: \.isNewline).first ?? "").split(separator: " ")
        func say(_ code: String, _ type: String = "text/plain", _ d: Data = Data()) -> Data {
            Data("HTTP/1.1 \(code)\r\nContent-Type: \(type)\r\nContent-Length: \(d.count)\r\nCache-Control: no-store\r\n\r\n".utf8) + (first.first == "HEAD" ? Data() : d)
        }
        guard first.count == 3, first[0] == "GET" || first[0] == "HEAD", let u = URLComponents(string: String(first[1])), u.path.hasPrefix("/\(key)/") else { return say("404 Not Found") }
        let q = Dictionary((u.queryItems ?? []).map { ($0.name, $0.value ?? "") }) { a, _ in a }
        let list = "application/vnd.apple.mpegurl", known = Set(reel.tracks.map { String($0.id) })
        let kept = ["v", "a", "flac"].compactMap { k in q[k].map { (k, Optional($0)) } }
        guard kept.allSatisfy({ $0.0 == "flac" || known.contains($0.1!) }) else { return say("404 Not Found") }
        do {
            switch u.path.dropFirst(key.count + 2) {
            case "film.m3u8": return say("200 OK", list, Data(master.utf8))
            case "list.m3u8":
                if let b = q["b"].flatMap({ Int($0) }), beside.indices.contains(b) {
                    return say("200 OK", list, Data("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:\(Int(max(reel.secs, 1).rounded(.up)))\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:\(max(Int(reel.secs), 1)),\nwords.vtt?b=\(b)\n#EXT-X-ENDLIST\n".utf8))
                }
                if let s = q["s"], known.contains(s) { return say("200 OK", list, Data(reel.list(query: "s=\(s)", words: true).utf8)) }
                return say("200 OK", list, Data(reel.list(query: kept.map { "\($0.0)=\($0.1!)" }.joined(separator: "&")).utf8))
            case "setup.mp4", "piece.m4s":
                let n = q["n"].flatMap { Int($0) }
                guard let d = try await calls.piece(device, path, [("what", n == nil ? "setup" : "piece"), ("n", n.map(String.init))] + kept) else { return say("404 Not Found") }
                return say("200 OK", "video/mp4", d)
            case "words.vtt":
                if let b = q["b"].flatMap({ Int($0) }), beside.indices.contains(b) { return say("200 OK", "text/vtt", Data(Subtitle.vtt(beside[b]).utf8)) }
                guard let s = q["s"], known.contains(s), let n = q["n"].flatMap({ Int($0) }) else { return say("404 Not Found") }
                let d = try await calls.piece(device, path, [("what", "lines"), ("s", s), ("n", String(n))])
                let all = try d.map { try JSONDecoder().decode([Subtitle].self, from: $0) } ?? []
                return say("200 OK", "text/vtt", Data(Subtitle.vtt(all).utf8))
            default: return say("404 Not Found")
            }
        } catch { return say("503 Service Unavailable") }
    }
}
