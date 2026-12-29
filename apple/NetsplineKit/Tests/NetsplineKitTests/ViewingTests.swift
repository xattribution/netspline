import AVFoundation
import Foundation
import NetsplineInside
@testable import NetsplineKit
import Testing

@Suite struct Viewing {
    let reel = try! JSONDecoder().decode(Reel.self, from: Data(#"{"secs":9.5,"tracks":[{"id":1,"kind":"video","codec":"avc1.64001f","name":"H.264","w":160,"h":90,"default":true},{"id":2,"kind":"audio","codec":"","name":"DTS","lang":"de"},{"id":3,"kind":"audio","codec":"ac-3","name":"AC-3","as":"flac","lang":"en","ch":6},{"id":4,"kind":"audio","codec":"mp4a.6B","name":"MP3","as":"flac","lang":"en","title":"With \"notes\""},{"id":5,"kind":"text","codec":"","name":"Subtitles","lang":"fr"}],"pieces":[0,4,8]}"#.utf8))

    @Test func aPlaylistHasWhatCanBePlayed() throws {
        let m = try #require(reel.master(beside: ["Deutsch"]) { $0 != "mp4a.40.34" })
        #expect(m.silent == nil)
        #expect(m.text.contains(#"NAME="English",LANGUAGE="en",DEFAULT=YES,AUTOSELECT=YES,CHANNELS="6",URI="list.m3u8?a=3""#), "the first that can be heard")
        #expect(m.text.contains(#"NAME="English, With 'notes'",LANGUAGE="en",DEFAULT=NO"#) && m.text.contains("a=4&flac=1"))
        #expect(!m.text.contains("a=2"), "DTS isn't offered")
        #expect(m.text.contains(#"TYPE=SUBTITLES,GROUP-ID="s",NAME="French""#) && m.text.contains(#"NAME="Deutsch""#))
        #expect(m.text.contains(#"CODECS="avc1.64001f,ac-3,fLaC",RESOLUTION=160x90,AUDIO="a",SUBTITLES="s""#))
        #expect(reel.master { $0.hasPrefix("avc1") }?.silent == "DTS")
        #expect(reel.master { !$0.hasPrefix("avc1") } == nil, "sound alone isn't the film")
        #expect(reel.master(range: "PQ") { _ in true }?.text.contains("VIDEO-RANGE=PQ") == true)
        let l = reel.list(query: "v=1")
        #expect(l.contains("#EXT-X-TARGETDURATION:4\n") && l.contains("#EXTINF:1.500,\npiece.m4s?v=1&n=2\n#EXT-X-ENDLIST") && l.contains(#"URI="setup.mp4?v=1""#))
    }

    @Test func subtitlesOfEveryKind() {
        let want = [Subtitle(from: 1, secs: 1.5, text: "Hello\nyou"), Subtitle(from: 3661.25, secs: 1, text: "3 < 4")]
        #expect(Subtitle.read(Data("1\r\n00:00:01,000 --> 00:00:02,500\r\n<i>Hello</i>\r\nyou\r\n\r\n2\r\n01:01:01,250 --> 01:01:02,250\r\n3 < 4\r\n".utf8)) == want)
        #expect(Subtitle.read(Data("WEBVTT\n\n00:01.000 --> 00:02.500 align:start\nHello\nyou\n\n01:01:01.250 --> 01:01:02.250\n3 < 4".utf8)) == want)
        #expect(Subtitle.read(Data("[Script Info]\n[Events]\nFormat: Layer, Start, End, Style, Text\nDialogue: 0,0:00:01.00,0:00:02.50,Main,{\\i1}Hello\\Nyou\nDialogue: 0,1:01:01.25,1:01:02.25,Main,3 < 4\n".utf8)) == want)
        let v = Subtitle.vtt(want)
        #expect(v.hasPrefix("WEBVTT\nX-TIMESTAMP-MAP=MPEGTS:0,LOCAL:00:00:00.000\n\n00:00:01.000 --> 00:00:02.500\nHello\nyou\n\n") && v.contains("01:01:01.250 --> 01:01:02.250\n3 &lt; 4"))
    }

    @Test func textIsRead() {
        #expect(Words.read(Data([0xFF, 0xFE, 0x41, 0, 0xE4, 0])) == "Aä" && Words.read(Data([0xFE, 0xFF, 0, 0x41])) == "A" && Words.read(Data([0x41, 0xE4])) == "Aä" && Words.read(Data("Aä".utf8)) == "Aä")
        #expect(Words.look(like: Data("Aä".utf8).dropLast(), cut: true) && !Words.look(like: Data([0x41, 0, 1]), cut: false) && !Words.look(like: Data(), cut: false))
    }

    @Test func kinds() {
        func e(_ n: String, _ k: String = "") -> Entry { Entry(path: n, size: 9, mtime: .now, kind: k) }
        #expect(Kinds.film(e("a.mkv", "video")) && Kinds.film(e("a.ts", "video")) && !Kinds.film(e("a.ts", "code")))
        #expect(Kinds.archive(e("a.tar.gz")) && !Kinds.archive(e("a.gz")) && Kinds.archive(e("a.RAR".lowercased())))
        #expect(Kinds.program(e("a.command")) && Kinds.program(e("a.exe")) && !Kinds.program(e("a.pdf")))
    }

    /// Only the one who has the address gets anything.
    @Test func theRelayAnswersOnlyItsOwn() async throws {
        let r = try #require(Relay(Netspline(Canned([])), "a", "b.mkv", reel) { _ in true })
        let u = try await r.start()
        defer { r.stop() }
        #expect(u.host() == "127.0.0.1")
        #expect(try await String(decoding: URLSession.shared.data(from: u).0, as: UTF8.self).hasPrefix("#EXTM3U"))
        for bad in ["/", "/x/film.m3u8", u.path + "x", u.deletingLastPathComponent().path + "piece.m4s?v=9&n=0", u.deletingLastPathComponent().path + "../film.m3u8"] {
            let a = try await URLSession.shared.data(from: URL(string: bad, relativeTo: u)!).1 as! HTTPURLResponse
            #expect(a.statusCode == 404, "\(bad)")
        }
    }
}

extension Real {
    /// A film the system can't open plays with its picture, both its sounds and its subtitles.
    func tryFilm(_ n: Netspline) async throws {
        let nas = try #require(try await n.state().devices.first { $0.kind == .nas }).id
        let files = URL(filePath: #filePath).appending(path: "../../../../../internal").standardized
        for name in ["media/testdata/film.mkv", "media/testdata/h264-mp3.avi", "media/testdata/camera.mts", "paper/testdata/plan.odt"] {
            let id = try await n.send(files.appending(path: name), to: nas, folder: "Photos")
            _ = try await until(name) { try await n.copies().first { $0.id == id && $0.state == .done } }
        }
        for (name, sounds, texts) in [("film.mkv", 2, 1), ("h264-mp3.avi", 1, 0), ("camera.mts", 1, 0)] {
            let reel = try #require(try await n.reel(nas, "Photos/" + name))
            let r = try #require(Relay(n, nas, "Photos/" + name, reel) { $0 != "mp4a.40.34" }) // it doesn't take MP3 this way, so that comes as FLAC
            let a = AVURLAsset(url: try await r.start()), i = await AVPlayerItem(asset: a), p = await AVPlayer(playerItem: i)
            await p.play()
            _ = try await until("\(name) playing") { await i.status == .failed || i.currentTime().seconds > 1.5 ? true : nil }
            let (bad, size) = await (i.error, i.presentationSize)
            #expect(bad == nil && size.width > 0, "\(name)")
            #expect(try await a.loadMediaSelectionGroup(for: .audible)?.options.count ?? 0 == sounds, "\(name)")
            #expect((try await a.loadMediaSelectionGroup(for: .legible)?.options.count ?? 0) >= texts, "\(name)")
            await MainActor.run { p.seek(to: CMTime(seconds: reel.secs * 0.7, preferredTimescale: 600)) }
            _ = try await until("\(name) after a jump") { await i.currentTime().seconds > reel.secs * 0.7 + 0.5 ? true : nil }
            await p.replaceCurrentItem(with: nil)
            r.stop()
        }
        let page = tmp.appending(path: "page.html")
        #expect(try await n.page(nas, "Photos/plan.odt", to: page))
        #expect(try String(contentsOf: page, encoding: .utf8).contains("Garden plan"))
        #expect(try await !n.page(nas, "Photos/film.mkv", to: page))
    }
}
