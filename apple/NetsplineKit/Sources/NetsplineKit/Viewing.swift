import Foundation

/// How large a picture the device that has the file makes of it, as a JPEG.
public enum PictureSize: String, Sendable { case small = "", screen, whole }

/// What kinds of files there are to look at, by their endings.
public enum Kinds {
    static func set(_ s: String) -> Set<String> { Set(s.split(separator: " ").map(String.init)) }

    /// A camera's own files. The system reads those of the cameras it knows.
    public static let raw = set("dng cr2 cr3 crw nef nrw arw srf sr2 orf rw2 raf pef srw 3fr erf kdc mos iiq raw rwl")
    public static let photos = set("jpg jpeg jfif jpe png apng gif webp avif bmp ico tif tiff heic heif hif jxl psd psb").union(raw)
    /// Those that may move, which only the file itself does.
    public static let moving = set("gif apng webp avif")
    public static let films = set("mp4 m4v mov qt 3gp 3g2 mkv webm ts mts m2ts m2t avi divx flv f4v mpg mpeg vob wmv asf ogv")
    public static let sounds = set("mp3 m4a m4b aac wav aif aiff aifc flac ac3 eac3 ec3 ogg oga opus mka wma ape wv amr dts")
    /// What the device can take apart for a player: internal/media.
    public static let reels = set("mp4 m4v mov qt 3gp 3g2 mkv mka webm ts m2ts mts m2t avi divx flv f4v m4a m4b aif aiff aifc ac3 eac3 ec3 wav")
    /// Of which it makes small pictures: internal/picture.
    public static let pictured = photos.union(set("svg mp4 m4v mov qt 3gp 3g2 mkv webm ts m2ts mts m2t avi divx flv f4v mp3 m4a m4b flac aif aiff epub docx pptx xlsx odt ods odp pages numbers key cbz 3mf stl gcode bgcode"))
    public static let archives = set("zip cbz jar apk ipa tar tgz tbz tbz2 bz2 txz xz gz 7z rar")
    public static let books = set("odt ods odp epub")
    /// Text that the system doesn't know as such.
    public static let texts = set("txt md markdown csv tsv log srt vtt ass ssa nfo diff patch env gitignore editorconfig properties cfg conf ini toml yaml yml json xml sh py go rs js mjs ts tsx jsx kt kts java c h cpp hpp cs css scss sql r rb php pl lua swift m mm dart scala clj ex exs erl hs vue svelte astro tf proto graphql gradle rst adoc org ics vcf eml ps1 bat cmd vbs tex")
    /// These do something when they are opened. They are only ever downloaded.
    public static let programs = set("exe msi msix appx bat cmd com scr pif ps1 psm1 vbs vbe wsf wsh hta cpl reg lnk url jse app command tool terminal workflow action scpt scptd applescript pkg mpkg dmg iso img apk xapk ipa jar deb rpm appimage run sh bash zsh fish csh ksh py pyw pyz rb pl desktop webloc inetloc fileloc mobileconfig prefpane kext osax service saver qlgenerator dylib so dll")

    public static func film(_ e: Entry) -> Bool { !e.dir && (e.kind == "video" || films.contains(e.ext) && e.kind != "code" && e.kind != "doc") }
    public static func sound(_ e: Entry) -> Bool { !e.dir && (e.kind == "audio" || sounds.contains(e.ext)) }
    public static func photo(_ e: Entry) -> Bool { !e.dir && photos.contains(e.ext) }
    public static func program(_ e: Entry) -> Bool { programs.contains(e.ext) }
    public static func small(_ e: Entry) -> Bool { !e.dir && pictured.contains(e.ext) && e.kind != "code" }
    static func tar(_ e: Entry) -> Bool { (e.name as NSString).deletingPathExtension.lowercased().hasSuffix(".tar") }
    /// Archives, and one packed file isn't one.
    public static func archive(_ e: Entry) -> Bool { !e.dir && archives.contains(e.ext) && (!["gz", "bz2", "xz"].contains(e.ext) || tar(e)) }
}

/// What is in a film or a sound, as the device that has it says (internal/media).
public struct Reel: Codable, Sendable {
    public struct Track: Codable, Sendable, Identifiable {
        public var id: Int
        public var kind: String
        @Or public var codec: String
        @Or public var name: String
        @Or public var `as`: String
        @Or public var lang: String
        @Or public var title: String
        @Or public var w: Int
        @Or public var h: Int
        @Or public var ch: Int
        @Or public var `default`: Bool
    }
    @Or public var secs: Double
    @Many public var tracks: [Track]
    @Many public var pieces: [Double]

    func of(_ kind: String) -> [Track] { tracks.filter { $0.kind == kind } }
    public var picture: Track? { of("video").first { $0.default } ?? of("video").first }

    /// What a playlist calls a codec. The system's player knows some only by another name than browsers do.
    static func word(_ codec: String) -> String { ["flac": "fLaC", "opus": "Opus", "mp4a.6B": "mp4a.40.34"][codec] ?? codec }

    /// What each is called: its language, its title, or its number.
    static func names(_ all: [Track]) -> [String] {
        let en = Locale(identifier: "en")
        var out = all.enumerated().map { i, t in
            let l = t.lang.isEmpty || t.lang == "und" ? "" : en.localizedString(forLanguageCode: t.lang) ?? t.lang
            if t.title.isEmpty || t.title.lowercased() == l.lowercased() { return l.isEmpty ? "Track \(i + 1)" : l }
            return l.isEmpty || t.title.contains(l) ? t.title : "\(l), \(t.title)"
        }
        for (i, n) in out.enumerated() where out[..<i].contains(n) { out[i] = "\(n) (\(i + 1))" }
        return out
    }

    /// A sound of it as the player gets it: as it is, or as FLAC, or nil when neither can be played.
    static func way(_ t: Track, _ plays: (String) -> Bool) -> (codec: String, flac: Bool)? {
        if !t.codec.isEmpty, plays(word(t.codec)) { return (word(t.codec), false) }
        return t.as == "flac" && plays("fLaC") ? ("fLaC", true) : nil
    }

    /// The beginning of a film for the system's player (HLS): its picture, the sounds that can
    /// be heard, and its subtitles. Nil when there is nothing it could play. `silent` is the
    /// kind of sound that is missing.
    func master(range: String = "", beside: [String] = [], plays: (String) -> Bool) -> (text: String, silent: String?)? {
        func q(_ s: String) -> String { s.replacing("\"", with: "'").replacing(/[\r\n]/, with: " ") }
        var out = "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n", codecs: [String] = []
        let v = picture, all = of("audio"), heard = all.compactMap { t in Self.way(t, plays).map { (t, $0) } }
        if let v { guard !v.codec.isEmpty, plays(v.codec) else { return nil } } else if heard.isEmpty { return nil }
        let first = heard.first { $0.0.default } ?? heard.first
        let names = Self.names(all)
        func list(_ kind: String, _ id: Int, _ flac: Bool = false) -> String { "list.m3u8?\(kind)=\(id)\(flac ? "&flac=1" : "")" }
        guard let v else {
            let (t, w) = first!
            return (out + "#EXT-X-STREAM-INF:BANDWIDTH=2000000,CODECS=\"\(w.codec)\"\n\(list("a", t.id, w.flac))\n", nil)
        }
        codecs.append(v.codec)
        for (t, w) in heard {
            let main = t.id == first?.0.id
            if !codecs.contains(w.codec) { codecs.append(w.codec) }
            out += "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",NAME=\"\(q(names[all.firstIndex { $0.id == t.id }!]))\",\(t.lang.isEmpty ? "" : "LANGUAGE=\"\(q(t.lang))\",")DEFAULT=\(main ? "YES" : "NO"),AUTOSELECT=YES,CHANNELS=\"\(max(t.ch, 1))\",URI=\"\(list("a", t.id, w.flac))\"\n"
        }
        let texts = of("text")
        for (t, n) in zip(texts, Self.names(texts)) { out += "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"s\",NAME=\"\(q(n))\",\(t.lang.isEmpty ? "" : "LANGUAGE=\"\(q(t.lang))\",")DEFAULT=NO,AUTOSELECT=NO,URI=\"list.m3u8?s=\(t.id)\"\n" }
        for (i, n) in beside.enumerated() { out += "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"s\",NAME=\"\(q(n))\",DEFAULT=NO,AUTOSELECT=NO,URI=\"list.m3u8?b=\(i)\"\n" }
        out += "#EXT-X-STREAM-INF:BANDWIDTH=20000000,CODECS=\"\(codecs.joined(separator: ","))\"\(v.w > 0 ? ",RESOLUTION=\(v.w)x\(v.h)" : "")\(range.isEmpty ? "" : ",VIDEO-RANGE=\(range)")\(heard.isEmpty ? "" : ",AUDIO=\"a\"")\(texts.isEmpty && beside.isEmpty ? "" : ",SUBTITLES=\"s\"")\n\(list("v", v.id))\n"
        return (out, heard.isEmpty && !all.isEmpty ? all[0].name : nil)
    }

    /// The parts of one picture, sound or text in turn.
    func list(query: String, words: Bool = false) -> String {
        func length(_ i: Int) -> Double { max((i + 1 < pieces.count ? pieces[i + 1] : secs) - pieces[i], 0.001) }
        let all = pieces.indices.map(length), d = Locale(identifier: "en_US_POSIX")
        var out = "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:\(Int((all.max() ?? 1).rounded(.up)))\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n"
        if !words { out += "#EXT-X-MAP:URI=\"setup.mp4?\(query)\"\n" }
        for (i, l) in all.enumerated() { out += "#EXTINF:\(String(format: "%.3f", locale: d, l)),\n\(words ? "words.vtt" : "piece.m4s")?\(query)&n=\(i)\n" }
        return out + "#EXT-X-ENDLIST\n"
    }
}

/// One of the texts under a film.
public struct Subtitle: Codable, Equatable, Sendable {
    public var from: Double, secs: Double, text: String
    enum CodingKeys: String, CodingKey { case from = "t", secs = "d", text = "x" }
    public init(from: Double, secs: Double, text: String) { (self.from, self.secs, self.text) = (from, secs, text) }

    static func clock(_ t: Double) -> String {
        let ms = Int((t * 1000).rounded())
        return String(format: "%02d:%02d:%02d.%03d", ms / 3_600_000, ms / 60000 % 60, ms / 1000 % 60, ms % 1000)
    }
    static func vtt(_ all: [Subtitle]) -> String {
        "WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000\n\n" + all.map { l in
            let t = l.text.replacing("&", with: "&amp;").replacing("<", with: "&lt;").replacing(/\n\s*\n+/, with: "\n").replacing("-->", with: "→")
            return "\(clock(l.from)) --> \(clock(l.from + max(l.secs, 0.1)))\n\(t)\n\n"
        }.joined()
    }

    private static func seconds(_ s: some StringProtocol) -> Double? {
        guard let m = String(s).firstMatch(of: /(?:(\d+):)?(\d+):(\d+)[.,](\d+)/), let c = Double("0." + m.4) else { return nil }
        return (Double(m.1 ?? "0") ?? 0) * 3600 + (Double(m.2) ?? 0) * 60 + (Double(m.3) ?? 0) + c
    }
    private static func bare(_ s: some StringProtocol) -> String { String(s).replacing(/\{[^}]*\}/, with: "").replacing(/<\/?[A-Za-z][^>]*>/, with: "").trimmingCharacters(in: .whitespacesAndNewlines) }

    /// Reads a file that lies beside a film: .srt, .vtt or .ass.
    public static func read(_ data: Data) -> [Subtitle] {
        let s = Words.read(data).replacing("\r\n", with: "\n").replacing("\r", with: "\n")
        if s.contains("[Script Info]") {
            var at: [String] = [], out: [Subtitle] = []
            for l in s.split(separator: "\n") {
                if l.hasPrefix("Format:") { at = l.dropFirst(7).split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) } } else if l.hasPrefix("Dialogue:"), !at.isEmpty {
                    let p = l.dropFirst(9).split(separator: ",", maxSplits: at.count - 1, omittingEmptySubsequences: false)
                    guard p.count == at.count, let a = at.firstIndex(of: "Start"), let b = at.firstIndex(of: "End"), let f = seconds(p[a]), let e = seconds(p[b]), e > f else { continue }
                    let t = bare(p[p.count - 1]).replacing("\\N", with: "\n").replacing("\\n", with: "\n")
                    if !t.isEmpty { out.append(Subtitle(from: f, secs: e - f, text: t)) }
                }
            }
            return out
        }
        return s.replacing(/\n\n+/, with: "\u{0}").split(separator: "\u{0}").compactMap { b in
            let ls = b.split(separator: "\n", omittingEmptySubsequences: false)
            guard let i = ls.firstIndex(where: { $0.contains("-->") }) else { return nil }
            let two = ls[i].split(separator: "-->"), t = bare(ls[(i + 1)...].joined(separator: "\n"))
            guard two.count >= 2, let f = seconds(two[0]), let e = seconds(two[1]), e > f, !t.isEmpty else { return nil }
            return Subtitle(from: f, secs: e - f, text: t)
        }
    }
}

/// Text in whatever way it was written down.
public enum Words {
    public static func read(_ d: Data) -> String {
        let b = [UInt8](d.prefix(3))
        if b.starts(with: [0xFF, 0xFE]) { return String(data: d.dropFirst(2), encoding: .utf16LittleEndian) ?? "" }
        if b.starts(with: [0xFE, 0xFF]) { return String(data: d.dropFirst(2), encoding: .utf16BigEndian) ?? "" }
        return String(data: b == [0xEF, 0xBB, 0xBF] ? d.dropFirst(3) : d, encoding: .utf8) ?? String(data: d, encoding: .windowsCP1252) ?? String(decoding: d, as: UTF8.self)
    }

    /// Whether these first bytes of a file look like text. cut: the file goes on.
    public static func look(like d: Data, cut: Bool) -> Bool {
        guard !d.isEmpty else { return false }
        if d.starts(with: [0xFF, 0xFE]) || d.starts(with: [0xFE, 0xFF]) { return true }
        if d.contains(where: { $0 < 32 && ![9, 10, 12, 13, 27].contains($0) }) { return false }
        for n in 0..<(cut ? min(4, d.count) : 1) where String(data: d.dropLast(n), encoding: .utf8) != nil { return true } // the last letter may be cut in two
        return false
    }
}

extension Netspline {
    /// A picture of a file, made where the file is. Nil if there is none. An older device knows
    /// only the small one and sends that.
    public func picture(_ device: String, _ entry: Entry, _ size: PictureSize = .small) async throws -> Data? {
        let a = try await wire.send(Request("GET", on(device, "thumb"), query: [("path", entry.path), ("v", String(Int64(entry.mtime.timeIntervalSince1970))), ("size", size == .small ? nil : size.rawValue)]))
        let d = try await a.data()
        if a.status == 502 || a.status == 503 || a.status == 504 { throw Self.error(a.status, d) }
        return a.status == 200 && !d.isEmpty ? d : nil
    }

    /// Nil when the device can't say what is in it: it is older, or the file isn't what its name says.
    /// Throws with the code "cut" when the end of the file is missing.
    public func reel(_ device: String, _ path: String) async throws -> Reel? {
        do {
            let r = try await call("GET", on(device, "media"), query: [("path", path), ("what", "info")], as: Reel.self)
            return r.tracks.isEmpty || r.pieces.isEmpty ? nil : r
        } catch let e as NetsplineError where e.status == 404 || e.status == 415 && e.code != "cut" { return nil } catch is DecodingError { return nil }
    }

    /// A part of a film, or nil past the end of what is there.
    func piece(_ device: String, _ path: String, _ query: [(String, String?)]) async throws -> Data? {
        let a = try await wire.send(Request("GET", on(device, "media"), query: [("path", path)] + query))
        let d = try await a.data()
        if a.status == 204 { return nil }
        guard a.status == 200 else { throw Self.error(a.status, d) }
        return d
    }

    /// What stands in a document or an archive as a page of its own, written to `to`. False when
    /// the device can't make one.
    public func page(_ device: String, _ path: String, to: URL) async throws -> Bool {
        let a = try await wire.send(Request("GET", on(device, "paper"), query: [("path", path), ("as", "page")]))
        let d = try await a.data()
        if a.status == 404 || a.status == 415 { return false }
        guard a.status == 200 else { throw Self.error(a.status, d) }
        guard d.starts(with: Data("<!doctype html>".utf8)) else { return false } // an older device sends something else
        try d.write(to: to, options: .atomic)
        return true
    }
}
