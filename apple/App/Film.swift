import AVFoundation
import NetsplineKit
import UniformTypeIdentifiers
import VideoToolbox

/// A film or a sound for the system's player, which gets only the parts it asks for. What it
/// can't open by itself it gets in pieces from the device that has it (Relay).
final class Film: NSObject, AVAssetResourceLoaderDelegate, @unchecked Sendable {
    nonisolated static func plays(_ e: Entry) -> Bool { Kinds.film(e) || Kinds.sound(e) }

    /// Why it isn't shown, for a sentence.
    nonisolated struct No: LocalizedError {
        var errorDescription: String?
        /// No other app could either.
        var final = false
    }

    /// Has the film as soon as `load` is through.
    let player = AVPlayer()
    private let calls: Netspline
    private let device: String
    private let entry: Entry
    private let path: String
    private let size: Int64
    private let type: String?
    private let line = DispatchQueue(label: "com.netspline.film")
    nonisolated(unsafe) private var work: [ObjectIdentifier: Task<Void, Never>] = [:] // on line
    private var relay: Relay?
    /// A kind of sound that nothing here plays, such as DTS.
    private(set) var silent: String?

    /// What the system opens by itself, measured: docs/DESIGN.md section 10. The Mac says yes to
    /// Motion JPEG in AVI too and then stays black, so an AVI comes in pieces there.
    #if os(iOS)
        nonisolated static let own = Set("mp4 m4v mov qt 3gp 3g2 mp3 m4a m4b aac wav aif aiff aifc flac ac3 eac3 ec3 opus ogg oga avi".split(separator: " ").map(String.init))
    #else
        nonisolated static let own = Set("mp4 m4v mov qt 3gp 3g2 mp3 m4a m4b aac wav aif aiff aifc flac ac3 eac3 ec3 opus ogg oga mpg mpeg vob ts mts m2ts m2t".split(separator: " ").map(String.init))
    #endif

    init(_ calls: Netspline, _ device: String, _ e: Entry) {
        (self.calls, self.device, entry, path, size) = (calls, device, e, e.path, e.size)
        type = UTType(filenameExtension: e.ext)?.identifier
        super.init()
        _ = Self.more
    }

    /// Decoders the system has and doesn't use unless it is asked to.
    nonisolated private static let more: Void = {
        if #available(iOS 26.2, *) {
            VTRegisterSupplementalVideoDecoderIfAvailable(kCMVideoCodecType_VP9)
            VTRegisterSupplementalVideoDecoderIfAvailable(kCMVideoCodecType_AV1)
        }
    }()

    nonisolated static func plays(codec c: String) -> Bool {
        if c.hasPrefix("vp09") { return true } // it says no to those even with its decoder, so it is tried
        return AVURLAsset.isPlayableExtendedMIMEType("video/mp4; codecs=\"\(c)\"")
    }

    /// Finds out how the film can be played, and gives it to the player. Throws `No` when it
    /// can't be shown here. `here` is the file when it is on this device, `from` where to begin.
    func load(here: URL? = nil, beside: [Entry] = [], from: Double? = nil) async throws {
        if size == 0 { throw No(errorDescription: "This file is empty.", final: true) }
        let texts = beside.isEmpty || !Kinds.film(entry) ? [] : await lines(beside)
        if Self.own.contains(entry.ext) || here != nil, texts.isEmpty {
            if try await take(here.map { AVURLAsset(url: $0) } ?? asset(), from) { return }
        }
        var reel: Reel?
        do { reel = Kinds.reels.contains(entry.ext) ? try await calls.reel(device, path) : nil } catch let e as NetsplineError where e.code == "cut" {
            throw No(errorDescription: "This file is incomplete. The end is missing, and with it the part that says how to play it.", final: true)
        }
        guard let reel else { throw No(errorDescription: "This kind of \(Kinds.film(entry) ? "video" : "sound") can’t be played here.") }
        // the player wants to be told how bright a film is, and takes such only for a screen that can show it
        for range in AVPlayer.eligibleForHDRPlayback ? ["", "PQ", "HLG"] : [""] {
            guard let r = Relay(calls, device, path, reel, range: range, beside: texts, plays: Self.plays(codec:)) else { break }
            if try await take(AVURLAsset(url: try await r.start()), from) {
                (relay, silent) = (r, r.silent)
                return
            }
            r.stop()
            if reel.picture == nil { break }
        }
        if Self.own.contains(entry.ext), !texts.isEmpty { return try await load(here: here, from: from) } // then without the subtitles beside it
        if let v = reel.picture, !v.name.isEmpty { throw No(errorDescription: "This video is in \(v.name), which can’t be shown here.") }
        throw No(errorDescription: reel.tracks.first.map { "This sound is in \($0.name), which can’t be played here." } ?? "This can’t be played here.")
    }

    /// Whether the player takes it: with a picture where there should be one, and something to
    /// play at all. A playlist looks fine until its first piece was tried.
    private func take(_ a: AVURLAsset, _ from: Double?) async throws -> Bool {
        do {
            guard try await a.load(.isPlayable) else { return false }
            for t in try await a.loadTracks(withMediaType: .video) where try await !t.load(.isDecodable) { return false }
        } catch {
            try Task.checkCancellation()
            if (error as? NetsplineError)?.away == true { throw error }
            return false
        }
        let i = AVPlayerItem(asset: a)
        #if os(iOS)
            let title = AVMutableMetadataItem()
            (title.identifier, title.value, title.extendedLanguageTag) = (.commonIdentifierTitle, entry.name as NSString, "und")
            i.externalMetadata = [title]
        #endif
        player.replaceCurrentItem(with: i)
        for _ in 0..<1500 where i.status == .unknown { // whoever has the film may be slow
            try await Task.sleep(for: .milliseconds(20))
        }
        guard i.status == .readyToPlay else {
            player.replaceCurrentItem(with: nil)
            return false
        }
        if let from { await player.seek(to: CMTime(seconds: from, preferredTimescale: 600), toleranceBefore: .positiveInfinity, toleranceAfter: .zero) }
        return true
    }

    /// Subtitles in files that lie next to the film and have its name.
    private func lines(_ all: [Entry]) async -> [(name: String, lines: [Subtitle])] {
        let base = (entry.name as NSString).deletingPathExtension
        var out: [(String, [Subtitle])] = []
        for e in all where !e.dir && ["srt", "vtt", "ass", "ssa"].contains(e.ext) && e.name.hasPrefix(base + ".") && e.size < 5 << 20 && out.count < 8 {
            guard let d = try? await calls.part(device, e.path, 0...max(e.size - 1, 0)).data, case let l = Subtitle.read(d), !l.isEmpty else { continue }
            let mark = (String(e.name.dropFirst(base.count + 1)) as NSString).deletingPathExtension
            out.append((mark.count < 2 || mark == e.ext ? "Subtitles" : Locale(identifier: "en").localizedString(forIdentifier: mark) ?? mark, l))
        }
        return out
    }

    /// Ends it, and keeps where one was.
    func stop() {
        if let i = player.currentItem { Stopped.keep(device, entry, i.currentTime().seconds, of: i.duration.seconds) }
        player.pause()
        player.replaceCurrentItem(with: nil)
        relay?.stop()
        relay = nil
    }

    deinit { relay?.stop() }

    private func asset() -> AVURLAsset {
        let a = AVURLAsset(url: URL(string: "netspline-file:///file." + entry.ext)!)
        a.resourceLoader.setDelegate(self, queue: line)
        return a
    }

    nonisolated func resourceLoader(_: AVAssetResourceLoader, shouldWaitForLoadingOfRequestedResource r: AVAssetResourceLoadingRequest) -> Bool {
        if let i = r.contentInformationRequest { (i.contentType, i.contentLength, i.isByteRangeAccessSupported) = (type, size, true) }
        guard let d = r.dataRequest else {
            r.finishLoading()
            return true
        }
        work[ObjectIdentifier(r)] = Task.detached { [calls, device, path, size, line] in
            let end = d.requestsAllDataToEndOfResource ? size : min(size, d.requestedOffset + Int64(d.requestedLength))
            var at = d.currentOffset, step: Int64 = 256 << 10 // the first bytes soon, then more at a time
            do {
                while at < end, !Task.isCancelled {
                    let part = try await calls.part(device, path, at...(min(end, at + step) - 1)).data
                    if part.isEmpty { break }
                    at += Int64(part.count)
                    step = min(step * 2, 4 << 20)
                    line.sync { if !r.isCancelled { d.respond(with: part) } }
                }
                line.sync { if !r.isCancelled { r.finishLoading() } }
            } catch { line.sync { if !r.isCancelled { r.finishLoading(with: error) } } }
        }
        return true
    }

    nonisolated func resourceLoader(_: AVAssetResourceLoader, didCancel r: AVAssetResourceLoadingRequest) { work.removeValue(forKey: ObjectIdentifier(r))?.cancel() }
}
