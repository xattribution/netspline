#if os(macOS)
    import AppKit
    import SwiftUI

    /// The table of a folder as AppKit has it: SwiftUI can't bring one of thousands of rows to
    /// the middle, nor draw over all of its columns.
    @MainActor final class Rows {
        fileprivate weak var anchor: NSView?
        private var glows: [String: Glow] = [:]

        var table: NSTableView? {
            func look(_ v: NSView) -> NSTableView? {
                if let t = v as? NSTableView, t.numberOfColumns > 2 { return t }
                for s in v.subviews { if let t = look(s) { return t } }
                return nil
            }
            var v = anchor
            while let x = v {
                if let t = look(x) { return t }
                v = x.superview
            }
            return nil
        }

        /// Waits until the table has the rows, which it gets a moment after the list has them.
        func ready(_ count: Int) async -> NSTableView? {
            for _ in 0..<80 {
                if let t = table, t.numberOfRows == count, t.window != nil, t.visibleRect.height > 0 { return t }
                try? await Task.sleep(for: .milliseconds(25))
                if Task.isCancelled { return nil }
            }
            return nil
        }

        func middle(_ row: Int, _ t: NSTableView) {
            guard let s = t.enclosingScrollView, row < t.numberOfRows else { return }
            let c = s.contentView, r = t.rect(ofRow: row), top = s.contentInsets.top, room = c.bounds.height - top - s.contentInsets.bottom
            c.scroll(to: c.constrainBoundsRect(NSRect(x: c.bounds.minX, y: r.midY - top - room / 2, width: c.bounds.width, height: c.bounds.height)).origin)
            s.reflectScrolledClipView(c)
        }

        func light(_ rows: [String: Int], _ t: NSTableView) {
            dark()
            glows = rows.mapValues { row in
                let g = Glow(strong: t.rowView(atRow: row, makeIfNecessary: false)?.isEmphasized == true)
                g.frame = t.rect(ofRow: row).insetBy(dx: 10, dy: 0)
                t.addSubview(g)
                return g
            }
            let mine = glows
            Task {
                try? await Task.sleep(for: .seconds(Pulse.length))
                mine.values.forEach { $0.removeFromSuperview() }
            }
        }

        /// Something else was chosen meanwhile.
        func dark() { glows.values.forEach { $0.removeFromSuperview() } }

        /// The list changed meanwhile.
        func follow(_ row: (String) -> Int?) {
            guard let t = table else { return }
            for (id, g) in glows where g.superview != nil { if let i = row(id), i < t.numberOfRows { g.frame = t.rect(ofRow: i).insetBy(dx: 10, dy: 0) } else { g.removeFromSuperview() } }
        }
    }

    /// Over a row, letting every click through. White on a row that is chosen in the color of
    /// the app, else that color.
    final class Glow: NSView {
        private let strong: Bool
        init(strong: Bool) {
            self.strong = strong
            super.init(frame: .zero)
            wantsLayer = true
            layer?.zPosition = 1
            layer?.cornerRadius = 6
            layer?.opacity = 0
        }
        @available(*, unavailable) required init?(coder _: NSCoder) { nil }
        override func hitTest(_: NSPoint) -> NSView? { nil }

        override func viewDidMoveToWindow() {
            guard window != nil, let l = layer else { return }
            effectiveAppearance.performAsCurrentDrawingAppearance { l.backgroundColor = (strong ? NSColor.white : .controlAccentColor).cgColor }
            let a = CAKeyframeAnimation(keyPath: "opacity"), top = Pulse.strength
            a.duration = Pulse.length
            if NSWorkspace.shared.accessibilityDisplayShouldReduceMotion { (a.values, a.keyTimes) = ([top, top, 0], [0, 0.4, 1]) } else {
                a.values = [0, top, 0, top, 0]
                a.timingFunctions = Array(repeating: CAMediaTimingFunction(name: .easeInEaseOut), count: 4)
            }
            l.add(a, forKey: "pulse")
        }
    }

    /// Where in the window the table is.
    struct RowsAnchor: NSViewRepresentable {
        let rows: Rows
        func makeNSView(context _: Context) -> NSView {
            let v = NSView()
            rows.anchor = v
            return v
        }
        func updateNSView(_ v: NSView, context _: Context) { rows.anchor = v }
    }
#endif
