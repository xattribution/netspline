#if DEBUG
    import AVFoundation
    import NetsplineKit
    import SwiftUI

    /// Opens a file of every kind as a person does, and writes down what is on screen then and
    /// how long it took. see.sh runs it with the samples of ci/view and takes the pictures.
    @MainActor enum See {
        /// Taken instead of asking the system to open something in another app.
        static var handed: ((URL?, String) -> Void)?
        static var begun = false
        private static let folder = "Photos/See"

        static func run(_ m: Model, _ desk: Desk, _ out: URL) async {
            let env = ProcessInfo.processInfo.environment
            for _ in 0..<60 where m.state == nil { try? await Task.sleep(for: .milliseconds(500)) }
            if m.state?.phase != .ready, let s = env["SEE_SERVER"], let code = env["SEE_CODE"] {
                do {
                    try await m.calls.useServer(s)
                    try await m.calls.join(code: code)
                } catch { print("SEE", error) }
            }
            for _ in 0..<120 where m.devices.first(where: { $0.name == "Atlas" })?.online != true { try? await Task.sleep(for: .milliseconds(500)) }
            guard let nas = m.devices.first(where: { $0.name == "Atlas" })?.id else { return print("SEE no Atlas") }
            var all: [Entry] = [], among: [String: [Entry]] = [:]
            for d in (try? await m.calls.list(nas, folder).entries) ?? [] where d.dir {
                let es = (try? await m.calls.list(nas, d.path).entries) ?? []
                all += es
                for e in es { among[e.path] = es }
            }
            var gone = ""
            handed = { u, app in gone = "handed over\(u == nil ? "" : " to \(app)")" }
            Opened.clear()
            for (n, e) in all.enumerated() {
                let clock = ContinuousClock(), t = clock.now
                let small = await Pictures.shared.get(m.calls, nas, e) != nil
                let first = clock.now - t
                (gone, m.trouble) = ("", nil)
                let u = clock.now
                desk.open(m, nas, e, among: among[e.path] ?? [])
                var what = "nothing", took = Duration.zero
                for _ in 0..<700 {
                    try? await Task.sleep(for: .milliseconds(20))
                    let s = gone.isEmpty ? m.trouble.map { "says: " + $0 } ?? now(desk) : gone
                    guard let s else { continue }
                    (what, took) = (s, clock.now - u)
                    if !s.hasPrefix("early") { break }
                }
                var jump = ""
                if let p = player(desk), let i = p.currentItem, i.duration.seconds > 4, what.hasPrefix("plays") {
                    let j = clock.now, to = i.duration.seconds * 0.7
                    await p.seek(to: CMTime(seconds: to, preferredTimescale: 600))
                    for _ in 0..<300 where i.currentTime().seconds < to + 0.05 { try? await Task.sleep(for: .milliseconds(10)) }
                    jump = ", jump \(ms(clock.now - j))"
                }
                try? await Task.sleep(for: .milliseconds(what.hasPrefix("quick look") ? 3500 : 700))
                // whoever runs this takes the picture
                let name = String(format: "%03d ", n) + e.path.dropFirst(folder.count + 1).replacing("/", with: "_")
                try? Data().write(to: out.appending(path: name + ".want"))
                for _ in 0..<100 where !FileManager.default.fileExists(atPath: out.appending(path: name + ".png").path) { try? await Task.sleep(for: .milliseconds(100)) }
                print("SEE \(e.path.dropFirst(folder.count + 1)) | small \(small ? "yes" : "no") \(ms(first)) | \(what) | \(ms(took))\(jump)")
                desk.stop()
                await close(desk)
            }
            print("SEE done")
        }

        private static func ms(_ d: Duration) -> String { "\(Int(d / .milliseconds(1))) ms" }

        private static func plays(_ p: AVPlayer?, _ silent: String?) -> String? {
            guard let i = p?.currentItem, i.status == .readyToPlay, i.currentTime().seconds > 0.03 else { return nil }
            let v = i.presentationSize, n = i.tracks.count { $0.assetTrack?.mediaType == .audio || $0.assetTrack == nil && $0.isEnabled }
            return "plays \(v.width > 0 ? "\(Int(v.width))x\(Int(v.height))" : "sound")\(silent.map { ", silent, \($0)" } ?? "")\(n == 0 && silent == nil ? ", no sound" : "")"
        }

        #if os(iOS)
            private static func player(_ d: Desk) -> AVPlayer? { d.show.film?.player }
            private static func now(_ d: Desk) -> String? { d.show.now ?? plays(d.show.film?.player, d.show.film?.silent) }
            private static func close(_ d: Desk) async { await d.show.closeAll() }
        #else
            private static func player(_ d: Desk) -> AVPlayer? { d.look.screen.film?.player }
            private static func now(_ d: Desk) -> String? { plays(d.look.screen.film?.player, d.look.screen.film?.silent) ?? d.look.now }
            private static func close(_ d: Desk) async {
                d.look.screen.close()
                d.look.closePanel()
                try? await Task.sleep(for: .milliseconds(300))
            }
        #endif
    }
#endif
