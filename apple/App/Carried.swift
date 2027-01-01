import NetsplineKit
import SwiftUI
import UniformTypeIdentifiers

extension UTType { nonisolated static let entry = UTType(exportedAs: "com.netspline.entry") }

/// A file or folder of a device on its way with the pointer or a finger, or copied.
nonisolated struct Carried: Codable, Identifiable, Hashable, Sendable {
    var device: String
    var entry: Entry
    /// The file itself, where this Mac has it.
    var here: URL?
    var id: String { entry.id }
}

/// What is let go over a folder: files of another app, or some of another folder here.
nonisolated enum Brought: Hashable, Sendable { case file(URL), entry(Carried) }

extension Spot { func within(_ s: Spot) -> Bool { device == s.device && (path == s.path || path.hasPrefix(s.path + "/")) } }

extension Model {
    /// As Finder does it: within a device things are moved, to another one they are copied.
    func put(_ all: [Brought], into s: Spot, undo: UndoManager?) {
        let urls = all.compactMap { if case .file(let u) = $0 { u } else { nil } }
        let es = all.compactMap { if case .entry(let c) = $0 { c } else { nil } }.filter { $0.device != s.device || Spot(device: $0.device, path: $0.entry.path).above != s && !s.within(Spot(device: $0.device, path: $0.entry.path)) }
        if !urls.isEmpty { Task { await send(urls, to: s) } }
        guard !es.isEmpty else { return }
        act { n in
            var moved: [(String, String)] = []
            defer { // also of those before one that failed
                if !moved.isEmpty {
                    self.changed()
                    let moved = moved
                    undo?.registerUndo(withTarget: self) { m in m.act { n in for (a, b) in moved { try await n.move(s.device, from: b, to: a) } } }
                    undo?.setActionName("Move")
                }
            }
            for c in es {
                let to = s.into(c.entry.name).path
                if c.device == s.device {
                    try await n.move(c.device, from: c.entry.path, to: to)
                    moved.append((c.entry.path, to))
                } else { try await n.copy(from: c.device, c.entry.path, to: s.device, to) }
            }
            if es.contains(where: { $0.device != s.device }) { self.engine.sending(self) }
        }
    }

    /// What was copied is copied, also within a device. A name that is taken gets a number.
    func paste(_ all: [Brought], into s: Spot) {
        let urls = all.compactMap { if case .file(let u) = $0 { u } else { nil } }
        Task {
            for case .entry(let c) in all {
                await run { n in
                    let name = c.entry.name as NSString, ext = c.entry.dir ? "" : name.pathExtension, stem = ext.isEmpty ? c.entry.name : name.deletingPathExtension
                    for i in 1...100 {
                        do {
                            try await n.copy(from: c.device, c.entry.path, to: s.device, s.into(i == 1 ? c.entry.name : "\(stem) \(i)" + (ext.isEmpty ? "" : ".\(ext)")).path)
                            return
                        } catch let e as NetsplineError where e.exists && i < 100 {}
                    }
                }
            }
            changed()
            await send(urls, to: s) // which also stays awake for what is being copied
        }
    }
}
