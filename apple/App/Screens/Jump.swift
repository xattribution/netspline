import NetsplineKit
import SwiftUI

/// What someone comes to a folder for: Show in Folder, a line of the transfers or the activity.
/// The folder takes it from the desk once, so on the way back nothing is pointed at again.
struct Jump: Equatable { var folder: Spot; var paths: [String] }

extension Desk {
    /// Goes to where something is: the folder it is in, pointing at it. Without a way from the
    /// screen one is on it starts anew at Files.
    func show(_ device: String, _ paths: [String], _ go: Go? = nil) {
        guard let p = paths.first else { return }
        let w = Wanted(tab: .files, stop: .folder(Spot(device: device, path: p).above), show: paths)
        guard let go, let s = w.stop else { return self.go(w) }
        aim(w)
        go(s)
    }

    func aim(_ w: Wanted) {
        // of a crowd nobody could tell what was meant
        if case .folder(let s) = w.stop, !w.show.isEmpty, w.show.count < 50 { jump = Jump(folder: s, paths: w.show) } else { jump = nil }
    }
}

/// How a folder gets to what someone came for, which can be there at once from the list of
/// before, or only when a device far away has answered.
@MainActor @Observable final class Landing {
    /// Lights up right now.
    private(set) var lit: Set<String> = []
    @ObservationIgnored private var wanted: Jump?
    @ObservationIgnored private var told = false
    @ObservationIgnored private var answered = false
    @ObservationIgnored private var turn = 0

    /// Whether there is something new to go to.
    func take(_ desk: Desk, _ spot: Spot) -> Bool {
        guard let j = desk.jump, j.folder == spot else { return false }
        (wanted, desk.jump, told, answered) = (j, nil, false, false)
        return true
    }

    /// What of it is in the list, in its order, the first time that there is some.
    func found(_ es: [Entry]) -> [String] {
        guard let w = wanted, !told else { return [] }
        let there = es.map(\.id).filter(w.paths.contains)
        if !there.isEmpty {
            told = true
            if answered { wanted = nil }
        }
        return there
    }

    /// The device has answered. What there is to say when it isn't there, also if the list from before still had it.
    func read(_ es: [Entry]) -> String? {
        guard let w = wanted else { return nil }
        if es.contains(where: { w.paths.contains($0.id) }) {
            answered = true
            if told { wanted = nil }
            return nil
        }
        wanted = nil
        return w.paths.count == 1 ? "\(name(w)) isn’t in this folder any more." : "Those files aren’t in this folder any more."
    }

    /// The device didn't answer, and there is only the list from before.
    func old(_ device: String) -> String? {
        guard let w = wanted, !told else { return nil }
        wanted = nil
        return "\(w.paths.count == 1 ? "\(name(w)) isn’t" : "Those files aren’t") in this list, which may be out of date because \(device) can’t be reached."
    }

    private func name(_ w: Jump) -> String { Spot(device: "", path: w.paths[0]).name }

    func light(_ paths: [String]) {
        turn += 1
        let mine = turn
        lit = Set(paths)
        Task {
            try? await Task.sleep(for: .seconds(Pulse.length))
            if mine == turn { lit = [] }
        }
    }
}

/// Twice, or where one wants no movement once, fading.
enum Pulse {
    static let length = 1.2, strength = 0.34

    static func run(still: Bool, _ set: (Double) -> Void) async {
        if still {
            set(1)
            try? await Task.sleep(for: .seconds(length * 0.4))
            withAnimation(.linear(duration: length * 0.6)) { set(0) }
        } else {
            for g in [1.0, 0, 1, 0] {
                guard !Task.isCancelled else { break }
                withAnimation(.easeInOut(duration: length / 4)) { set(g) }
                try? await Task.sleep(for: .seconds(length / 4))
            }
        }
        if Task.isCancelled { set(0) }
    }
}

/// The picture of a file in the icons: it lights up and swells a little.
struct Lit: ViewModifier {
    let on: Bool
    var radius = 12.0
    @State private var glow = 0.0
    @Environment(\.accessibilityReduceMotion) private var still

    func body(content: Content) -> some View {
        content
            .overlay { if on { RoundedRectangle(cornerRadius: radius).fill(.tint).opacity(glow * Pulse.strength).allowsHitTesting(false) } }
            .scaleEffect(still ? 1 : 1 + 0.05 * glow)
            .task(id: on) { if on { await Pulse.run(still: still) { glow = $0 } } }
    }
}

#if os(iOS)
/// Behind a row that lights up.
struct LitRow: View {
    @State private var glow = 0.0
    @Environment(\.accessibilityReduceMotion) private var still
    var body: some View {
        Rectangle().fill(.tint).opacity(glow * Pulse.strength).task { await Pulse.run(still: still) { glow = $0 } }
    }
}
#endif

extension Model {
    func title(_ s: Spot) -> String { s.path.isEmpty ? name(s.device) : s.name }
}
